package scoring

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func withHistory(h LanguageHistory) Input {
	in := input(1)
	in.Snapshot = Snapshot{Languages: map[string]LanguageHistory{"ja": h}}
	return in
}

func signal(t *testing.T, in Input, s Signal) SignalResult {
	t.Helper()
	rs, err := Score(in)
	if err != nil {
		t.Fatalf("Score() error = %v", err)
	}
	for _, got := range rs[0].Signals {
		if got.Signal == s {
			return got
		}
	}
	t.Fatalf("signal %s missing", s)
	return SignalResult{}
}

func checkSignal(t *testing.T, got SignalResult, want *float64, reason Reason) {
	t.Helper()
	if got.Reason != reason || (got.Observed == nil) != (want == nil) || (want != nil && !near(*got.Observed, *want)) {
		t.Fatalf("signal = %+v (observed %v), want %v with reason %s", got, deref(got.Observed), deref(want), reason)
	}
}

func TestMilestoneUrgency(t *testing.T) {
	due := func(d int) *Date { return new(day(16).AddDays(d)) }
	for _, tc := range []struct {
		name       string
		known      bool
		milestones []Milestone
		want       *float64
		reason     Reason
	}{
		{"unavailable data", false, nil, nil, ReasonUrgencyUnavailable},
		{"known empty set", true, nil, new(0.0), ReasonUrgencyNoOpenMilestone},
		{"half the horizon away", true, []Milestone{{Open: true, Due: due(14)}}, new(0.5), ReasonUrgencyOpenMilestone},
		{"due today", true, []Milestone{{Open: true, Due: due(0)}}, new(1.0), ReasonUrgencyOpenMilestone},
		{"overdue", true, []Milestone{{Open: true, Due: due(-9)}}, new(1.0), ReasonUrgencyOpenMilestone},
		{"beyond the horizon", true, []Milestone{{Open: true, Due: due(60)}}, new(0.0), ReasonUrgencyOpenMilestone},
		{"most urgent of several", true, []Milestone{{Open: true, Due: due(21)}, {Open: true, Due: due(7)}}, new(0.75), ReasonUrgencyOpenMilestone},
		{"explicit urgency without a date", true, []Milestone{{Open: true, ExplicitUrgency: new(0.8)}, {Open: false, Due: due(-30)}}, new(0.8), ReasonUrgencyOpenMilestone},
		{"larger of explicit and date urgency", true, []Milestone{{Open: true, Due: due(14), ExplicitUrgency: new(0.2)}}, new(0.5), ReasonUrgencyOpenMilestone},
		{"explicit urgency above date urgency", true, []Milestone{{Open: true, Due: due(14), ExplicitUrgency: new(0.9)}}, new(0.9), ReasonUrgencyOpenMilestone},
		{"closed milestones never count", true, []Milestone{{Open: false, Due: due(-30), ExplicitUrgency: new(1.0)}}, new(0.0), ReasonUrgencyNoOpenMilestone},
		{"open without date or urgency does not qualify", true, []Milestone{{Open: true}}, new(0.0), ReasonUrgencyNoOpenMilestone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := signal(t, withHistory(LanguageHistory{MilestonesKnown: tc.known, Milestones: tc.milestones}), MilestoneUrgency)
			checkSignal(t, got, tc.want, tc.reason)
		})
	}
}

func TestMilestoneUrgencyIgnoresUnknownLanguageHistory(t *testing.T) {
	in := input(1)
	checkSignal(t, signal(t, in, MilestoneUrgency), nil, ReasonUrgencyUnavailable)
}

func TestInvalidMilestoneUrgency(t *testing.T) {
	for _, u := range []float64{-0.1, 1.1, math.NaN(), math.Inf(1)} {
		in := withHistory(LanguageHistory{MilestonesKnown: true, Milestones: []Milestone{{Open: false, ExplicitUrgency: &u}}})
		if _, err := Score(in); !errors.Is(err, ErrInvalidSnapshot) {
			t.Fatalf("urgency %v: error = %v, want ErrInvalidSnapshot", u, err)
		}
	}
}

func TestSkillGap(t *testing.T) {
	for _, tc := range []struct {
		name   string
		skills []SkillTarget
		want   *float64
		reason Reason
	}{
		{"no targeted skills", nil, nil, ReasonSkillGapNoComparable},
		{"nothing comparable", []SkillTarget{{Skill: "speaking", Target: 0.8}}, nil, ReasonSkillGapNoComparable},
		{"average gap", []SkillTarget{{Skill: "speaking", Target: 0.8, Observed: new(0.4)}, {Skill: "reading", Target: 0.6, Observed: new(0.5)}}, new(0.25), ReasonSkillGapCompared},
		{"exceeded target is no gap", []SkillTarget{{Skill: "speaking", Target: 0.5, Observed: new(0.9)}, {Skill: "reading", Target: 0.5, Observed: new(0.3)}}, new(0.1), ReasonSkillGapCompared},
		{"missing pairs are left out", []SkillTarget{{Skill: "speaking", Target: 0.8, Observed: new(0.4)}, {Skill: "writing", Target: 1}}, new(0.4), ReasonSkillGapCompared},
		{"observation is clamped", []SkillTarget{{Skill: "speaking", Target: 1, Observed: new(-0.5)}}, new(1.0), ReasonSkillGapCompared},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkSignal(t, signal(t, withHistory(LanguageHistory{Skills: tc.skills}), SkillGap), tc.want, tc.reason)
		})
	}
}

func TestInvalidSkills(t *testing.T) {
	for name, skills := range map[string][]SkillTarget{
		"duplicate skill": {{Skill: "speaking", Target: 1}, {Skill: "speaking", Target: 1}},
		"empty skill":     {{Skill: "", Target: 1}},
		"NaN target":      {{Skill: "speaking", Target: math.NaN()}},
		"infinite value":  {{Skill: "speaking", Target: 1, Observed: new(math.Inf(1))}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Score(withHistory(LanguageHistory{Skills: skills})); !errors.Is(err, ErrInvalidSnapshot) {
				t.Fatalf("error = %v, want ErrInvalidSnapshot", err)
			}
		})
	}
}

func TestNeglect(t *testing.T) {
	for _, tc := range []struct {
		name string
		last *Date
		want *float64
	}{
		{"never studied or unknown", nil, nil},
		{"studied today", new(day(16)), new(0.0)},
		{"half the cap ago", new(day(2)), new(0.5)},
		{"cap or older", new(day(16).AddDays(-90)), new(1.0)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := signal(t, withHistory(LanguageHistory{LastStudied: tc.last}), Neglect)
			reason := ReasonNeglectDaysSinceStudy
			if tc.want == nil {
				reason = ReasonNeglectNoKnownPractice
			}
			checkSignal(t, got, tc.want, reason)
		})
	}
}

func TestAllSignalsAtTheirExtremes(t *testing.T) {
	in := input(1, 2)
	in.Snapshot = Snapshot{
		StudySessions: []ActualStudySession{mustLogged(t, "ja", day(8), 100)},
		Languages: map[string]LanguageHistory{
			"ja": {
				Weeks: []Week{weeklyWeek(lastWeek, 100)}, MilestonesKnown: true,
				Skills: []SkillTarget{{Skill: "speaking", Target: 0.5, Observed: new(0.5)}}, LastStudied: new(day(16)),
			},
			"nl": {
				Weeks: []Week{weeklyWeek(lastWeek, 100)}, MilestonesKnown: true,
				Milestones: []Milestone{{Open: true, Due: new(day(16))}},
				Skills:     []SkillTarget{{Skill: "speaking", Target: 1, Observed: new(0.0)}}, LastStudied: new(day(16).AddDays(-28)),
			},
		},
	}
	got := scores(t, in)
	if !near(got[0], 0.30) || !near(got[1], 0.70) {
		t.Fatalf("scores = %v, want [0.30 0.70] in saved rank order", got)
	}
}

func TestInvalidHistoryValues(t *testing.T) {
	for name, h := range map[string]LanguageHistory{
		"milestone due on no date":    {MilestonesKnown: true, Milestones: []Milestone{{Open: true, Due: &Date{}}}},
		"skill target above one":      {Skills: []SkillTarget{{Skill: "speaking", Target: 5, Observed: new(0.2)}}},
		"skill target below zero":     {Skills: []SkillTarget{{Skill: "speaking", Target: -0.1}}},
		"last studied after planning": {LastStudied: new(day(17))},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Score(withHistory(h)); !errors.Is(err, ErrInvalidSnapshot) {
				t.Fatalf("error = %v, want ErrInvalidSnapshot", err)
			}
		})
	}
}

func TestHistoryOfInactiveLanguagesIsIgnored(t *testing.T) {
	in := input(1)
	in.Snapshot = Snapshot{Languages: map[string]LanguageHistory{"es": {LastStudied: new(day(30))}}}
	if _, err := Score(in); err != nil {
		t.Fatalf("error = %v, want history of a language that is not active to be ignored", err)
	}
}

func TestReasonCodesAreUniqueAndPrefixedBySignal(t *testing.T) {
	bySignal := map[Signal][]Reason{
		StrategicPriority: {ReasonStrategicRanked, ReasonStrategicSingleActive},
		TargetDeficit:     {ReasonDeficitDailyTargets, ReasonDeficitWeeklyFallback, ReasonDeficitMixedTargets, ReasonDeficitNoUsableWeeks},
		MilestoneUrgency:  {ReasonUrgencyOpenMilestone, ReasonUrgencyNoOpenMilestone, ReasonUrgencyUnavailable},
		SkillGap:          {ReasonSkillGapCompared, ReasonSkillGapNoComparable},
		Neglect:           {ReasonNeglectDaysSinceStudy, ReasonNeglectNoKnownPractice},
	}
	seen := make(map[Reason]bool)
	for signal, reasons := range bySignal {
		for _, r := range reasons {
			if seen[r] || !strings.HasPrefix(string(r), string(signal)+".") {
				t.Fatalf("reason %q is repeated or lacks the %q prefix", r, signal)
			}
			seen[r] = true
		}
	}
}

func TestSkillGapDoesNotDependOnSkillOrder(t *testing.T) {
	skills := []SkillTarget{
		{Skill: "a", Target: 0.72, Observed: new(0.33)},
		{Skill: "b", Target: 0.23, Observed: new(0.14)},
		{Skill: "c", Target: 0.72, Observed: new(0.1)},
	}
	reversed := []SkillTarget{skills[2], skills[1], skills[0]}
	a := signal(t, withHistory(LanguageHistory{Skills: skills}), SkillGap)
	b := signal(t, withHistory(LanguageHistory{Skills: reversed}), SkillGap)
	if a.Observed == nil || b.Observed == nil || *a.Observed != *b.Observed {
		t.Fatalf("skill gap differs with row order: %v and %v", deref(a.Observed), deref(b.Observed))
	}
}
