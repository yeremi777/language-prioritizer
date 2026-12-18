package scoring

import (
	"errors"
	"math"
	"slices"
	"testing"
	"time"
)

func day(d int) Date { return NewDate(2026, time.December, d) }

func input(ranks ...int) Input {
	var ps []Participation
	codes := []string{"ja", "nl", "zh", "es", "fr"}
	for i, r := range ranks {
		ps = append(ps, Participation{LanguageCode: codes[i], Rank: r})
	}
	return Input{Participations: ps, PlanningDate: day(16), WeekStart: day(14), Location: time.UTC, Policy: DefaultPolicy()}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func scores(t *testing.T, in Input) []float64 {
	t.Helper()
	rs, err := Score(in)
	if err != nil {
		t.Fatalf("Score() error = %v", err)
	}
	var out []float64
	for _, r := range rs {
		out = append(out, r.Score)
	}
	return out
}

func TestRankOnlyScores(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   Input
		want []float64
	}{
		{"one language", input(1), []float64{0.65}},
		{"two languages", input(1, 2), []float64{0.65, 0.35}},
		{"three languages", input(1, 2, 3), []float64{0.65, 0.50, 0.35}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := scores(t, tc.in)
			if len(got) != len(tc.want) {
				t.Fatalf("scores = %v, want %v", got, tc.want)
			}
			for i := range got {
				if !near(got[i], tc.want[i]) {
					t.Fatalf("scores = %v, want %v", got, tc.want)
				}
			}
		})
	}
}

func TestResultsFollowSavedRankOrder(t *testing.T) {
	in := input(3, 1, 2)
	rs, err := Score(in)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range rs {
		got = append(got, r.LanguageCode)
	}
	if want := []string{"nl", "zh", "ja"}; !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	if rs[0].Rank != 1 || rs[2].Rank != 3 {
		t.Fatalf("ranks = %d..%d, want 1..3", rs[0].Rank, rs[2].Rank)
	}
}

func TestNoActiveLanguages(t *testing.T) {
	rs, err := Score(input())
	if err != nil || len(rs) != 0 {
		t.Fatalf("results = %v, error = %v", rs, err)
	}
}

func TestInvalidRanks(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   Input
	}{
		{"duplicate rank", input(1, 1)},
		{"gap", input(1, 3)},
		{"starts at two", input(2, 3)},
		{"zero", input(0, 1)},
		{"duplicate language", func() Input {
			in := input(1, 2)
			in.Participations[1].LanguageCode = "ja"
			return in
		}()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Score(tc.in); !errors.Is(err, ErrInvalidRanks) {
				t.Fatalf("error = %v, want ErrInvalidRanks", err)
			}
		})
	}
}

func TestInvalidPolicy(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Policy)
	}{
		{"empty version", func(p *Policy) { p.Version = "" }},
		{"negative weight", func(p *Policy) { p.Weights.Neglect = -1 }},
		{"NaN weight", func(p *Policy) { p.Weights.SkillGap = math.NaN() }},
		{"infinite weight", func(p *Policy) { p.Weights.TargetDeficit = math.Inf(1) }},
		{"zero rank weight", func(p *Policy) { p.Weights.StrategicPriority = 0 }},
		{"zero lookback", func(p *Policy) { p.LookbackWeeks = 0 }},
		{"zero horizon", func(p *Policy) { p.HorizonDays = 0 }},
		{"negative cap", func(p *Policy) { p.NeglectCapDays = -1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := input(1)
			tc.mutate(&in.Policy)
			if _, err := Score(in); !errors.Is(err, ErrInvalidPolicy) {
				t.Fatalf("error = %v, want ErrInvalidPolicy", err)
			}
		})
	}
}

func TestWeightsAreNormalizedBySum(t *testing.T) {
	in := input(1, 2)
	in.Policy.Weights = Weights{StrategicPriority: 1, TargetDeficit: 1}
	got := scores(t, in)
	// rank signal 1 and 0; deficit unknown 0.5; each weight is 1/2
	if !near(got[0], 0.75) || !near(got[1], 0.25) {
		t.Fatalf("scores = %v, want [0.75 0.25]", got)
	}
}

func TestResultCarriesVersionsAndSignals(t *testing.T) {
	rs, err := Score(input(1, 2))
	if err != nil {
		t.Fatal(err)
	}
	r := rs[1]
	if r.AlgorithmVersion != AlgorithmVersion || r.PolicyVersion != "default-1" || len(r.Signals) != 5 {
		t.Fatalf("result = %+v", r)
	}
	s := r.Signals[0]
	if s.Signal != StrategicPriority || s.Observed == nil || *s.Observed != 0 || !near(s.EffectiveWeight, 0.30) || s.Contribution != 0 || s.Reason == "" {
		t.Fatalf("strategic signal = %+v", s)
	}
	d := r.Signals[1]
	if d.Signal != TargetDeficit || d.Observed != nil || !near(d.EffectiveWeight, 0.25) || !near(d.Contribution, 0.125) || d.Reason == "" {
		t.Fatalf("deficit signal = %+v", d)
	}
}

func TestEmptyLanguageCodeIsRefused(t *testing.T) {
	in := input(1)
	in.Participations[0].LanguageCode = ""
	if _, err := Score(in); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("error = %v, want ErrInvalidInput", err)
	}
}

func TestWeightSumMustBeFinite(t *testing.T) {
	in := input(1)
	in.Policy.Weights = Weights{StrategicPriority: math.MaxFloat64, TargetDeficit: math.MaxFloat64}
	if _, err := Score(in); !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("error = %v, want ErrInvalidPolicy", err)
	}
}

func TestPolicyErrorNamesTheSameWeightEveryTime(t *testing.T) {
	in := input(1)
	in.Policy.Weights = Weights{StrategicPriority: 1, TargetDeficit: -1, MilestoneUrgency: -1, SkillGap: -1, Neglect: -1}
	_, first := Score(in)
	for range 50 {
		if _, err := Score(in); err == nil || err.Error() != first.Error() {
			t.Fatalf("error = %v, want %v", err, first)
		}
	}
}
