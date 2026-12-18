package scoring

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestExplanation(t *testing.T) {
	rs, err := Score(input(1, 2))
	if err != nil {
		t.Fatal(err)
	}
	want := "Rank 2 of 2, score 0.350 (algorithm 1, policy default-1). " +
		"Strategic priority 0.00 at weight 0.30: rank 2 of 2. " +
		"Target deficit unknown, 0.5 used at weight 0.25: no usable week from 2026-11-16 to 2026-12-13; skipped 4 weeks without full history coverage. " +
		"Milestone urgency unknown, 0.5 used at weight 0.15: milestone data unavailable. " +
		"Skill gap unknown, 0.5 used at weight 0.20: no targeted skills. " +
		"Neglect unknown, 0.5 used at weight 0.10: no known practice date."
	if rs[1].Explanation != want {
		t.Fatalf("explanation =\n%s\nwant\n%s", rs[1].Explanation, want)
	}
}

func TestExplanationReportsUsedHistory(t *testing.T) {
	in := jaInput([]ActualStudySession{mustLogged(t, "ja", day(8), 20)}, weeklyWeek(lastWeek, 100))
	rs, err := Score(in)
	if err != nil {
		t.Fatal(err)
	}
	const part = "Target deficit 0.80 at weight 0.25: 1 of 4 weeks from 2026-11-16 to 2026-12-13 used, based on weekly targets; skipped 3 weeks without full history coverage."
	if !strings.Contains(rs[0].Explanation, part) {
		t.Fatalf("explanation = %s\nwant it to contain %q", rs[0].Explanation, part)
	}
}

func richInput(t *testing.T) Input {
	t.Helper()
	in := input(1, 2, 3)
	in.Snapshot = Snapshot{
		StudySessions: []ActualStudySession{
			mustLogged(t, "ja", day(8), 20), mustLogged(t, "ja", day(9), 35), mustLogged(t, "nl", day(10), 15),
			mustTimed(t, "zh", at(time.UTC, 11, 23, 50), at(time.UTC, 12, 0, 20)), mustTimed(t, "ja", time.Date(2026, time.December, 8, 9, 0, 7, 0, time.UTC), time.Date(2026, time.December, 8, 9, 20, 13, 0, time.UTC)), mustTimed(t, "ja", time.Date(2026, time.December, 10, 18, 3, 41, 0, time.UTC), time.Date(2026, time.December, 10, 18, 31, 2, 0, time.UTC)), mustLogged(t, "nl", day(2), 7),
		},
		Languages: map[string]LanguageHistory{
			"ja": {
				Weeks:       []Week{dailyWeek(lastWeek, DailyTarget{day(8), 30}, DailyTarget{day(9), 60}, DailyTarget{day(10), 45}, DailyTarget{day(11), 20}), weeklyWeek(weekBack, 90)},
				LastStudied: new(day(9)), MilestonesKnown: true,
				Milestones: []Milestone{{Open: true, Due: new(day(30))}, {Open: true, ExplicitUrgency: new(0.3)}},
				Skills:     []SkillTarget{{Skill: "speaking", Target: 0.7, Observed: new(0.2)}, {Skill: "reading", Target: 0.9, Observed: new(0.4)}, {Skill: "writing", Target: 0.5, Observed: new(0.1)}},
			},
			"nl": {Weeks: []Week{weeklyWeek(lastWeek, 70), weeklyWeek(weekBack, 33)}, LastStudied: new(day(10))},
			"zh": {Weeks: []Week{weeklyWeek(lastWeek, 41)}, MilestonesKnown: true},
		},
	}
	return in
}

func TestInputRowOrderDoesNotChangeResults(t *testing.T) {
	in := richInput(t)
	want, err := Score(in)
	if err != nil {
		t.Fatal(err)
	}
	shuffled := richInput(t)
	slices.Reverse(shuffled.Participations)
	slices.Reverse(shuffled.Snapshot.StudySessions)
	for code, h := range shuffled.Snapshot.Languages {
		slices.Reverse(h.Weeks)
		for i := range h.Weeks {
			h.Weeks[i].DailyTargets = slices.Clone(h.Weeks[i].DailyTargets)
			slices.Reverse(h.Weeks[i].DailyTargets)
		}
		slices.Reverse(h.Milestones)
		slices.Reverse(h.Skills)
		shuffled.Snapshot.Languages[code] = h
	}
	got, err := Score(shuffled)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results differ after reordering rows:\n got %+v\nwant %+v", got, want)
	}
}

func TestInvalidFrame(t *testing.T) {
	for name, mutate := range map[string]func(*Input){
		"no location":      func(in *Input) { in.Location = nil },
		"no planning date": func(in *Input) { in.PlanningDate = Date{} },
		"no week start":    func(in *Input) { in.WeekStart = Date{} },
	} {
		t.Run(name, func(t *testing.T) {
			in := input(1)
			mutate(&in)
			if _, err := Score(in); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("error = %v, want ErrInvalidInput", err)
			}
		})
	}
	in := input(1)
	in.Snapshot.StudySessions = []ActualStudySession{{}}
	if _, err := Score(in); !errors.Is(err, ErrInvalidSnapshot) {
		t.Fatalf("zero-value study session: error = %v, want ErrInvalidSnapshot", err)
	}
}

func TestExplanationNamesSkippedWeeksAndLimits(t *testing.T) {
	in := jaInput(nil, weeklyWeek(lastWeek, 0), Week{Start: weekBack, Covered: true, ScheduleRecorded: true})
	in.Snapshot.Languages["ja"] = LanguageHistory{
		Weeks: in.Snapshot.Languages["ja"].Weeks, MilestonesKnown: true,
		Milestones: []Milestone{{Open: true, Due: new(day(30))}}, LastStudied: new(day(15)),
		Skills: []SkillTarget{{Skill: "speaking", Target: 0.5}},
	}
	rs, err := Score(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{
		"no usable week from 2026-11-16 to 2026-12-13; skipped 2 weeks without full history coverage and 2 weeks with a missing or zero target.",
		"1 open milestone considered, horizon 28 days.",
		"no comparable observation among 1 targeted skill.",
		"last studied 1 day ago, cap 28 days.",
	} {
		if !strings.Contains(rs[0].Explanation, part) {
			t.Fatalf("explanation = %s\nwant it to contain %q", rs[0].Explanation, part)
		}
	}
}

func TestExplanationOmitsEmptyClauses(t *testing.T) {
	in := withHistory(LanguageHistory{Skills: []SkillTarget{{Skill: "speaking", Target: 0.8, Observed: new(0.4)}}})
	rs, err := Score(in)
	if err != nil {
		t.Fatal(err)
	}
	if want := "Skill gap 0.40 at weight 0.20: 1 skill compared."; !strings.Contains(rs[0].Explanation, want) {
		t.Fatalf("explanation = %s\nwant it to contain %q", rs[0].Explanation, want)
	}
}
