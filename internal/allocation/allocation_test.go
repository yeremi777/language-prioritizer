package allocation

import (
	"errors"
	"math"
	"math/big"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yeremi777/language-prioritizer/internal/scoring"
)

func p(v int) *int { return &v }

type row struct {
	code   string
	min    int
	target *int
	max    *int
	score  float64
	mod    *float64
}

func lang(code string, min int, target, max *int) row {
	return row{code: code, min: min, target: target, max: max, score: 0.5}
}

func (r row) scored(s float64) row { r.score = s; return r }

func (r row) modded(m float64) row { r.mod = &m; return r }

func build(budget, unit int, rows ...row) Input {
	in := Input{
		LearnerID:     "learner-1",
		WeekStart:     scoring.NewDate(2026, time.December, 14),
		BudgetMinutes: budget,
		UnitMinutes:   unit,
		Policy:        DefaultPolicy(),
	}
	for i, r := range rows {
		in.Participations = append(in.Participations, Participation{
			LanguageCode: r.code, Active: true, Rank: i + 1, MinMinutes: r.min,
			TargetMinutes: r.target, MaxMinutes: r.max, PriorityModifier: r.mod,
		})
		in.Scores = append(in.Scores, scoring.Result{LanguageCode: r.code, Rank: i + 1, Score: r.score})
	}
	return in
}

func allocate(t *testing.T, in Input) Result {
	t.Helper()
	res, err := Allocate(in)
	if err != nil {
		t.Fatalf("Allocate() error = %v", err)
	}
	return res
}

func minutes(res Result) []int {
	out := make([]int, 0, len(res.Allocations))
	for _, l := range res.Allocations {
		out = append(out, l.Minutes)
	}
	return out
}

func codes(res Result) []string {
	out := make([]string, 0, len(res.Allocations))
	for _, l := range res.Allocations {
		out = append(out, l.LanguageCode)
	}
	return out
}

func TestAcceptanceExamples(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   Input
		want []int
	}{
		{"targets are proportional", build(270, 15, lang("ja-JP", 0, p(90), nil), lang("nl-NL", 0, p(90), nil), lang("yue-HK", 0, p(45), nil), lang("zh-CN", 0, p(45), nil)), []int{90, 90, 45, 45}},
		{"blank target falls back to the minimum", build(180, 15, lang("nl-NL", 30, nil, nil), lang("ja-JP", 0, p(90), nil)), []int{45, 135}},
		{"explicit zero target is preserved", build(180, 15, lang("nl-NL", 0, p(0), nil), lang("ja-JP", 0, p(90), nil)), []int{0, 180}},
		{"scores shift equal targets", build(120, 15, lang("ja-JP", 0, p(60), nil).scored(1), lang("nl-NL", 0, p(60), nil).scored(0)), []int{75, 45}},
		{"zero modifier disables scores", build(120, 15, lang("ja-JP", 0, p(60), nil).scored(1).modded(0), lang("nl-NL", 0, p(60), nil).scored(0).modded(0)), []int{60, 60}},
		{"minimum baseline with a cap", build(90, 15, lang("ja-JP", 45, nil, nil), lang("nl-NL", 0, p(15), p(15)), lang("zh-CN", 0, p(15), nil)), []int{60, 15, 15}},
		{"minimum and cap bind with equal weights", build(90, 15,
			lang("ja-JP", 45, p(45), nil).scored(0).modded(2), lang("nl-NL", 0, p(15), p(15)).scored(1).modded(2), lang("zh-CN", 0, p(45), nil).scored(0).modded(2)), []int{45, 15, 30}},
		{"tied unit goes to the smaller code", build(15, 15, lang("nl-NL", 0, p(30), nil), lang("ja-JP", 0, p(30), nil)), []int{0, 15}},
		{"zero targets use equal weights", build(75, 15, lang("ja-JP", 0, p(0), p(15)), lang("nl-NL", 0, p(0), nil), lang("zh-CN", 0, p(0), nil)), []int{15, 30, 30}},
		{"equal weights absorb what positive weights cannot", build(90, 15, lang("ja-JP", 0, p(0), nil), lang("nl-NL", 0, p(30), p(30))), []int{60, 30}},
		{"capacity and sub-unit minutes stay unallocated", build(67, 15, lang("ja-JP", 0, p(20), p(20)), lang("nl-NL", 0, p(20), p(20))), []int{15, 15}},
		{"budget below one unit allocates nothing", build(10, 15, lang("ja-JP", 0, p(30), nil), lang("nl-NL", 0, p(30), nil)), []int{0, 0}},
		{"zero budget allocates nothing", build(0, 15, lang("ja-JP", 0, p(30), nil)), []int{0}},
		{"a single language receives the whole budget", build(90, 15, lang("ja-JP", 0, p(90), nil)), []int{90}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := allocate(t, tc.in)
			if got := minutes(res); !slices.Equal(got, tc.want) {
				t.Fatalf("minutes = %v, want %v", got, tc.want)
			}
			if res.AllocatedMinutes+res.UnallocatedMinutes != tc.in.BudgetMinutes {
				t.Fatalf("allocated %d + unallocated %d != budget %d", res.AllocatedMinutes, res.UnallocatedMinutes, tc.in.BudgetMinutes)
			}
		})
	}
}

func TestReturnsRowsInRankOrder(t *testing.T) {
	res := allocate(t, build(15, 15, lang("nl-NL", 0, p(30), nil), lang("ja-JP", 0, p(30), nil)))
	if got, want := codes(res), []string{"nl-NL", "ja-JP"}; !slices.Equal(got, want) {
		t.Fatalf("codes = %v, want %v", got, want)
	}
}

func TestUnallocatedBreakdown(t *testing.T) {
	res := allocate(t, build(67, 15, lang("ja-JP", 0, p(20), p(20)), lang("nl-NL", 0, p(20), p(20))))
	want := Unallocated{SubUnitMinutes: 7, CapacityMinutes: 30}
	if res.Unallocated != want || res.AllocatedMinutes != 30 || res.UnallocatedMinutes != 37 {
		t.Fatalf("allocated %d unallocated %d breakdown %+v, want 30, 37, %+v", res.AllocatedMinutes, res.UnallocatedMinutes, res.Unallocated, want)
	}
}

func TestEmptyActiveSet(t *testing.T) {
	in := build(90, 15)
	in.Participations = []Participation{{LanguageCode: "ja-JP", Active: false, Rank: 0, MinMinutes: 30}}
	res := allocate(t, in)
	if len(res.Allocations) != 0 || res.AllocatedMinutes != 0 || res.UnallocatedMinutes != 90 || res.Unallocated != (Unallocated{NoActiveLanguagesMinutes: 90}) {
		t.Fatalf("result = %+v, want the whole budget attributed to no active languages", res)
	}
}

func TestNoParticipationsAllocatesNothing(t *testing.T) {
	for _, budget := range []int{0, 90} {
		res := allocate(t, build(budget, 15))
		if len(res.Allocations) != 0 || res.AllocatedMinutes != 0 || res.Unallocated != (Unallocated{NoActiveLanguagesMinutes: budget}) {
			t.Fatalf("budget %d result = %+v", budget, res)
		}
	}
}

func TestInactiveParticipationsAreIgnored(t *testing.T) {
	in := build(60, 15, lang("ja-JP", 0, p(30), nil))
	in.Participations = append(in.Participations, Participation{LanguageCode: "nl-NL", Active: false, MinMinutes: 600})
	res := allocate(t, in)
	if got := minutes(res); !slices.Equal(got, []int{60}) {
		t.Fatalf("minutes = %v, want [60]", got)
	}
}

func TestResultCarriesVersionsAndIdentity(t *testing.T) {
	in := build(60, 15, lang("ja-JP", 0, p(30), nil))
	res := allocate(t, in)
	if res.LearnerID != "learner-1" || res.WeekStart != in.WeekStart || res.AlgorithmVersion != AlgorithmVersion || res.PolicyVersion != "default-1" || res.BudgetMinutes != 60 || res.UnitMinutes != 15 {
		t.Fatalf("identity fields = %+v", res)
	}
}

func TestConflicts(t *testing.T) {
	t.Run("bounds", func(t *testing.T) {
		_, err := Allocate(build(180, 15, lang("ja-JP", 16, nil, p(29))))
		var c *BoundsConflict
		if !errors.Is(err, ErrBoundsConflict) || !errors.As(err, &c) || len(c.Rows) != 1 {
			t.Fatalf("error = %v, want one bounds conflict", err)
		}
		r := c.Rows[0]
		if r.LanguageCode != "ja-JP" || r.MinMinutes != 16 || r.MaxMinutes != 29 || r.UnitMinutes != 15 || r.RoundedMinMinutes.Int64() != 30 || r.RoundedMaxMinutes != 15 {
			t.Fatalf("conflict row = %+v", r)
		}
	})
	t.Run("bounds rows come back in language code order", func(t *testing.T) {
		_, err := Allocate(build(180, 15, lang("nl-NL", 16, nil, p(29)), lang("ja-JP", 16, nil, p(29))))
		var c *BoundsConflict
		if !errors.As(err, &c) || len(c.Rows) != 2 || c.Rows[0].LanguageCode != "ja-JP" || c.Rows[1].LanguageCode != "nl-NL" {
			t.Fatalf("error = %v, want conflict rows ja-JP then nl-NL", err)
		}
	})
	t.Run("budget", func(t *testing.T) {
		_, err := Allocate(build(45, 15, lang("ja-JP", 16, nil, nil), lang("nl-NL", 16, nil, nil)))
		var c *BudgetConflict
		if !errors.Is(err, ErrBudgetConflict) || !errors.As(err, &c) {
			t.Fatalf("error = %v, want a budget conflict", err)
		}
		if c.AvailableMinutes != 45 || c.RequiredMinutes.Int64() != 60 || c.ShortfallMinutes.Int64() != 15 {
			t.Fatalf("conflict = %+v", c)
		}
	})
	t.Run("bounds conflict wins over budget conflict", func(t *testing.T) {
		_, err := Allocate(build(15, 15, lang("ja-JP", 16, nil, p(29)), lang("nl-NL", 60, nil, nil)))
		if !errors.Is(err, ErrBoundsConflict) {
			t.Fatalf("error = %v, want a bounds conflict", err)
		}
	})
}

func TestInvalidInput(t *testing.T) {
	nan, inf := math.NaN(), math.Inf(1)
	for _, tc := range []struct {
		name   string
		mutate func(*Input)
		field  string
		code   string
	}{
		{"negative budget", func(in *Input) { in.BudgetMinutes = -1 }, "weekly_budget_minutes", ""},
		{"empty learner", func(in *Input) { in.LearnerID = "" }, "learner_id", ""},
		{"zero week start", func(in *Input) { in.WeekStart = scoring.Date{} }, "week_start", ""},
		{"zero unit", func(in *Input) { in.UnitMinutes = 0 }, "allocation_unit_minutes", ""},
		{"negative unit", func(in *Input) { in.UnitMinutes = -15 }, "allocation_unit_minutes", ""},
		{"empty policy version", func(in *Input) { in.Policy.Version = "" }, "policy.version", ""},
		{"negative minimum", func(in *Input) { in.Participations[0].MinMinutes = -1 }, "min_weekly_minutes", "ja-JP"},
		{"negative target", func(in *Input) { in.Participations[0].TargetMinutes = p(-1) }, "target_weekly_minutes", "ja-JP"},
		{"negative maximum", func(in *Input) { in.Participations[0].MaxMinutes = p(-1) }, "max_weekly_minutes", "ja-JP"},
		{"minimum above maximum", func(in *Input) { in.Participations[0].MinMinutes = 60; in.Participations[0].MaxMinutes = p(30) }, "max_weekly_minutes", "ja-JP"},
		{"target below minimum", func(in *Input) { in.Participations[0].MinMinutes = 60; in.Participations[0].TargetMinutes = p(30) }, "target_weekly_minutes", "ja-JP"},
		{"target above maximum", func(in *Input) { in.Participations[0].MaxMinutes = p(30); in.Participations[0].TargetMinutes = p(60) }, "target_weekly_minutes", "ja-JP"},
		{"nan modifier", func(in *Input) { in.Participations[0].PriorityModifier = &nan }, "priority_modifier", "ja-JP"},
		{"infinite modifier", func(in *Input) { in.Participations[0].PriorityModifier = &inf }, "priority_modifier", "ja-JP"},
		{"negative modifier", func(in *Input) { m := -0.5; in.Participations[0].PriorityModifier = &m }, "priority_modifier", "ja-JP"},
		{"nan score", func(in *Input) { in.Scores[0].Score = nan }, "score", "ja-JP"},
		{"score above one", func(in *Input) { in.Scores[0].Score = 1.0000001 }, "score", "ja-JP"},
		{"negative score", func(in *Input) { in.Scores[0].Score = -0.0000001 }, "score", "ja-JP"},
		{"missing score", func(in *Input) { in.Scores = in.Scores[:1] }, "scores", "nl-NL"},
		{"duplicate score", func(in *Input) { in.Scores = append(in.Scores, in.Scores[0]) }, "scores", "ja-JP"},
		{"score for an inactive language", func(in *Input) {
			in.Scores = append(in.Scores, scoring.Result{LanguageCode: "zh-CN", Rank: 3, Score: 0.5})
		}, "scores", "zh-CN"},
		{"score rank mismatch", func(in *Input) { in.Scores[0].Rank = 2 }, "scores", "ja-JP"},
		{"duplicate active code", func(in *Input) { in.Participations[1].LanguageCode = "ja-JP" }, "participations", "ja-JP"},
		{"empty active code", func(in *Input) { in.Participations[1].LanguageCode = "" }, "participations", ""},
		{"rank outside the permutation", func(in *Input) { in.Participations[1].Rank = 3 }, "rank", "nl-NL"},
		{"repeated rank", func(in *Input) { in.Participations[1].Rank = 1 }, "rank", "nl-NL"},
		{"zero rank", func(in *Input) { in.Participations[1].Rank = 0 }, "rank", "nl-NL"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := build(180, 15, lang("ja-JP", 0, p(90), nil), lang("nl-NL", 0, p(90), nil))
			tc.mutate(&in)
			_, err := Allocate(in)
			var ie *InputError
			if !errors.Is(err, ErrInvalidInput) || !errors.As(err, &ie) {
				t.Fatalf("error = %v, want an input error", err)
			}
			if ie.Field != tc.field || ie.LanguageCode != tc.code {
				t.Fatalf("error names field %q language %q, want %q %q", ie.Field, ie.LanguageCode, tc.field, tc.code)
			}
		})
	}
}

func TestInvalidInputIsCheckedBeforeFeasibility(t *testing.T) {
	in := build(15, 15, lang("ja-JP", 16, nil, p(29)))
	in.Participations[0].TargetMinutes = p(-1)
	if _, err := Allocate(in); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("error = %v, want an input error before any conflict", err)
	}
}

func TestLargeMinuteValues(t *testing.T) {
	const huge = math.MaxInt
	t.Run("budget and unit at the integer limit", func(t *testing.T) {
		res := allocate(t, build(huge, 1, lang("ja-JP", 0, p(huge), nil), lang("nl-NL", 0, p(huge), nil)))
		if res.AllocatedMinutes != huge || res.UnallocatedMinutes != 0 {
			t.Fatalf("allocated %d unallocated %d", res.AllocatedMinutes, res.UnallocatedMinutes)
		}
		if a, b := res.Allocations[0].Minutes, res.Allocations[1].Minutes; a+b != huge || a < b || a-b > 1 {
			t.Fatalf("minutes = %d and %d, want an even split of %d", a, b, huge)
		}
	})
	t.Run("minimum near the limit rounds without overflow", func(t *testing.T) {
		_, err := Allocate(build(huge-1, 1000, lang("ja-JP", huge, nil, nil), lang("nl-NL", huge, nil, nil)))
		var c *BudgetConflict
		if !errors.As(err, &c) || c.AvailableMinutes != 9223372036854775000 || c.RequiredMinutes.String() != "18446744073709552000" || c.ShortfallMinutes.String() != "9223372036854777000" {
			t.Fatalf("error = %v, want available 9223372036854775000, required 18446744073709552000 and shortfall 9223372036854777000", err)
		}
	})
	t.Run("many maxima do not overflow the unit sum", func(t *testing.T) {
		res := allocate(t, build(huge, 1, lang("ja-JP", 0, p(huge), p(huge)), lang("nl-NL", 0, p(huge), p(huge)), lang("zh-CN", 0, p(huge), p(huge))))
		if res.AllocatedMinutes != huge {
			t.Fatalf("allocated = %d, want %d", res.AllocatedMinutes, huge)
		}
	})
}

func TestInputOrderDoesNotChangeTheResult(t *testing.T) {
	in := build(100, 15,
		lang("ja-JP", 15, p(60), nil).scored(0.3), lang("nl-NL", 0, p(40), p(45)).scored(0.31),
		lang("zh-CN", 0, p(30), nil).scored(0.3), lang("yue-HK", 0, p(0), nil).scored(0.9))
	want := allocate(t, in)
	reversed := in
	reversed.Participations = slices.Clone(in.Participations)
	reversed.Scores = slices.Clone(in.Scores)
	slices.Reverse(reversed.Participations)
	slices.Reverse(reversed.Scores)
	got := allocate(t, reversed)
	for i := range want.Allocations {
		w, g := want.Allocations[i], got.Allocations[i]
		if w.LanguageCode != g.LanguageCode || w.Minutes != g.Minutes || w.Explanation != g.Explanation || w.ContinuousShare.Cmp(g.ContinuousShare) != 0 {
			t.Fatalf("row %d differs after reordering input:\nwant %+v\n got %+v", i, w, g)
		}
	}
}

func TestWeightsUseTheExactFloatValue(t *testing.T) {
	res := allocate(t, build(150, 15, lang("ja-JP", 0, p(60), nil).scored(0.1)))
	exact := new(big.Rat).SetFloat64(0.1)
	exact.Add(exact, big.NewRat(1, 1)).Mul(exact, big.NewRat(60, 1))
	if got := res.Allocations[0].Weight; got.Cmp(exact) != 0 || got.Cmp(big.NewRat(66, 1)) == 0 {
		t.Fatalf("weight = %v, want the exact value of 60 × (1 + 0.1) with 0.1 as a float64", got)
	}
	a := allocate(t, build(150, 15, lang("ja-JP", 0, p(60), nil).scored(0.5000001), lang("nl-NL", 0, p(60), nil).scored(0.5000002)))
	if a.Allocations[0].Weight.Cmp(a.Allocations[1].Weight) >= 0 {
		t.Fatalf("weights %v and %v should keep the score difference that display rounding hides", a.Allocations[0].Weight, a.Allocations[1].Weight)
	}
}

func TestFormatRat(t *testing.T) {
	for _, tc := range []struct {
		in   *big.Rat
		want string
	}{
		{big.NewRat(45, 1), "45"}, {big.NewRat(5, 2), "2.5"}, {big.NewRat(1, 3), "0.333"},
		{big.NewRat(1, 10000), "0"}, {big.NewRat(29996, 10000), "3"}, {big.NewRat(10001, 1000), "10.001"},
	} {
		if got := formatRat(tc.in); got != tc.want {
			t.Errorf("formatRat(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestTiedRemainderGoesToTheSmallerCode(t *testing.T) {
	res := allocate(t, build(15, 15, lang("nl-NL", 0, p(30), nil), lang("ja-JP", 0, p(30), nil), lang("zh-CN", 0, p(30), nil)))
	if got, want := minutes(res), []int{0, 15, 0}; !slices.Equal(got, want) {
		t.Fatalf("minutes = %v, want %v", got, want)
	}
	for i, wantAward := range []bool{false, true, false} {
		if got := slices.Contains(res.Allocations[i].Reasons, ReasonRemainderAward); got != wantAward {
			t.Fatalf("%s remainder award = %t, want %t", res.Allocations[i].LanguageCode, got, wantAward)
		}
	}
}

func TestReasonSentences(t *testing.T) {
	res := allocate(t, build(90, 15, lang("ja-JP", 45, p(45), nil).scored(0).modded(2), lang("nl-NL", 0, p(15), p(15)).scored(1).modded(2), lang("zh-CN", 0, p(45), nil).scored(0).modded(2)))
	for i, want := range []string{" The protected minimum of 45 min was applied.", " The cap of 15 min was applied."} {
		if got := res.Allocations[i].Explanation; !strings.HasSuffix(got, want) {
			t.Fatalf("explanation %d = %q, want suffix %q", i, got, want)
		}
	}
	fallback := allocate(t, build(75, 15, lang("ja-JP", 0, p(0), nil)))
	if got, want := fallback.Allocations[0].Explanation, " Equal weights were used because no positive weight remained."; !strings.HasSuffix(got, want) {
		t.Fatalf("explanation = %q, want suffix %q", got, want)
	}
	award := allocate(t, build(15, 15, lang("ja-JP", 0, p(30), nil), lang("nl-NL", 0, p(30), nil)))
	if got, want := award.Allocations[0].Explanation, " One unit was awarded by largest remainder."; !strings.HasSuffix(got, want) {
		t.Fatalf("explanation = %q, want suffix %q", got, want)
	}
}

func TestResultDoesNotAliasInput(t *testing.T) {
	in := build(90, 15, lang("ja-JP", 0, p(90), p(90)))
	res := allocate(t, in)
	*res.Allocations[0].TargetMinutes, *res.Allocations[0].MaxMinutes = 1, 1
	if *in.Participations[0].TargetMinutes != 90 || *in.Participations[0].MaxMinutes != 90 {
		t.Fatalf("input changed through the result: target %d max %d", *in.Participations[0].TargetMinutes, *in.Participations[0].MaxMinutes)
	}
}

func TestConflictMessages(t *testing.T) {
	_, bounds := Allocate(build(180, 15, lang("ja-JP", 16, nil, p(29))))
	_, budget := Allocate(build(45, 15, lang("ja-JP", 16, nil, nil), lang("nl-NL", 16, nil, nil)))
	_, input := Allocate(build(-1, 15))
	for got, want := range map[error]string{
		bounds: "weekly bounds conflict: 1 language(s) have a rounded maximum below the rounded minimum",
		budget: "weekly budget conflict: 60 minutes required, 45 available",
		input:  "invalid allocation input: weekly_budget_minutes: must be nonnegative",
	} {
		if got == nil || got.Error() != want {
			t.Fatalf("error = %v, want %q", got, want)
		}
	}
}

func TestReasonsAndExplanations(t *testing.T) {
	t.Run("protected minimum and cap", func(t *testing.T) {
		res := allocate(t, build(90, 15, lang("ja-JP", 45, p(45), nil).scored(0).modded(2), lang("nl-NL", 0, p(15), p(15)).scored(1).modded(2), lang("zh-CN", 0, p(45), nil).scored(0).modded(2)))
		if !slices.Contains(res.Allocations[0].Reasons, ReasonProtectedMinimum) {
			t.Fatalf("ja-JP reasons = %v, want %s", res.Allocations[0].Reasons, ReasonProtectedMinimum)
		}
		if !slices.Contains(res.Allocations[1].Reasons, ReasonAllocationCapped) {
			t.Fatalf("nl-NL reasons = %v, want %s", res.Allocations[1].Reasons, ReasonAllocationCapped)
		}
		if len(res.Allocations[2].Reasons) != 0 {
			t.Fatalf("zh-CN reasons = %v, want none", res.Allocations[2].Reasons)
		}
	})
	t.Run("a minimum that does not bind is not reported", func(t *testing.T) {
		res := allocate(t, build(90, 15, lang("ja-JP", 45, nil, nil), lang("nl-NL", 0, p(15), p(15)), lang("zh-CN", 0, p(15), nil)))
		if slices.Contains(res.Allocations[0].Reasons, ReasonProtectedMinimum) {
			t.Fatalf("ja-JP reasons = %v, want no protected minimum", res.Allocations[0].Reasons)
		}
	})
	t.Run("a cap reached before equal weights take over is reported", func(t *testing.T) {
		res := allocate(t, build(90, 15, lang("ja-JP", 0, p(30), p(30)), lang("nl-NL", 0, p(0), nil), lang("zh-CN", 0, p(10), p(15))))
		if got, want := minutes(res), []int{30, 45, 15}; !slices.Equal(got, want) {
			t.Fatalf("minutes = %v, want %v", got, want)
		}
		for _, i := range []int{0, 2} {
			if !slices.Contains(res.Allocations[i].Reasons, ReasonAllocationCapped) {
				t.Fatalf("%s reasons = %v, want %s", res.Allocations[i].LanguageCode, res.Allocations[i].Reasons, ReasonAllocationCapped)
			}
		}
		if slices.Contains(res.Allocations[1].Reasons, ReasonAllocationCapped) || !slices.Contains(res.Allocations[1].Reasons, ReasonEqualWeightFallback) {
			t.Fatalf("nl-NL reasons = %v, want only %s", res.Allocations[1].Reasons, ReasonEqualWeightFallback)
		}
	})
	t.Run("caps that leave capacity unspent are reported", func(t *testing.T) {
		res := allocate(t, build(67, 15, lang("ja-JP", 0, p(20), p(20)), lang("nl-NL", 0, p(20), p(20))))
		for _, l := range res.Allocations {
			if !slices.Contains(l.Reasons, ReasonAllocationCapped) {
				t.Fatalf("%s reasons = %v, want %s", l.LanguageCode, l.Reasons, ReasonAllocationCapped)
			}
		}
	})
	t.Run("equal weight fallback and baseline source", func(t *testing.T) {
		res := allocate(t, build(75, 15, lang("ja-JP", 0, p(0), p(15)), lang("nl-NL", 0, nil, nil), lang("zh-CN", 0, p(0), nil)))
		for _, l := range res.Allocations {
			if !slices.Contains(l.Reasons, ReasonEqualWeightFallback) {
				t.Fatalf("%s reasons = %v, want %s", l.LanguageCode, l.Reasons, ReasonEqualWeightFallback)
			}
		}
		if res.Allocations[0].BaselineSource != BaselineTarget || res.Allocations[1].BaselineSource != BaselineMinimum {
			t.Fatalf("baseline sources = %s and %s", res.Allocations[0].BaselineSource, res.Allocations[1].BaselineSource)
		}
	})
	t.Run("a target explanation names the target, score and modifier", func(t *testing.T) {
		res := allocate(t, build(180, 15, lang("nl-NL", 30, nil, nil), lang("ja-JP", 0, p(90), nil).scored(0.25).modded(2)))
		want := "135 min were allocated from a share of 9 of 12 spent units of 15 min. The weight of 135 came from the target of 90 min, score 0.25 and modifier 2."
		if got := res.Allocations[1].Explanation; got != want {
			t.Fatalf("explanation = %q, want %q", got, want)
		}
	})
	t.Run("explanation is grounded in the row values", func(t *testing.T) {
		res := allocate(t, build(180, 15, lang("nl-NL", 30, nil, nil), lang("ja-JP", 0, p(90), nil)))
		want := "45 min were allocated from a share of 3 of 12 spent units of 15 min. The weight of 45 came from the minimum of 30 min because no target is set, score 0.5 and modifier 1."
		if got := res.Allocations[0].Explanation; got != want {
			t.Fatalf("explanation = %q, want %q", got, want)
		}
	})
}
