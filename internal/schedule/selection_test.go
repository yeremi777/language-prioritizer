package schedule

import (
	"slices"
	"testing"
	"time"

	"github.com/yeremi777/language-prioritizer/internal/scoring"
)

func TestSessionsPointAtTheFirstOpenActivity(t *testing.T) {
	act := func(id string, optional, completed bool) Activity {
		return Activity{ID: id, PathID: "ja-JP-path", Optional: optional, Completed: completed}
	}
	for _, tc := range []struct {
		name string
		list []Activity
		want string
	}{
		{"first required", []Activity{act("lesson", false, false), act("revision", false, false)}, "lesson"},
		{"completed repeatable revision first", []Activity{act("revision", false, true), act("lesson", false, false)}, "lesson"},
		{"optional exercise first", []Activity{act("exercise", true, false), act("lesson", false, false)}, "lesson"},
		{"required all completed", []Activity{act("lesson", false, true), act("exercise", true, false), act("extra", true, false)}, "exercise"},
		{"all completed", []Activity{act("lesson", false, true), act("exercise", true, true)}, "lesson"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := build(lang("ja-JP", 60).with(tc.list...))
			in.Availability = []Window{win(0, "09:00", "10:00")}
			before := slices.Clone(tc.list)
			res := plan(t, in)
			if len(res.PlannedSessions) == 0 {
				t.Fatal("no sessions")
			}
			for _, s := range res.PlannedSessions {
				if s.ActivityID != tc.want {
					t.Errorf("session points at %q, want %q", s.ActivityID, tc.want)
				}
			}
			if !slices.Equal(in.Eligible["ja-JP"], before) {
				t.Errorf("planning changed the eligible list")
			}
		})
	}
}

func TestDaylightSaving(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	clock := func(offsetHours, y, m, d, h, min int) time.Time {
		return time.Date(y, time.Month(m), d, h, min, 0, 0, time.FixedZone("", offsetHours*3600))
	}
	for _, tc := range []struct {
		name  string
		start scoring.Date
		win   Window
	}{
		{"spring forward", scoring.NewDate(2026, time.March, 2), Window{Start: clock(-5, 2026, 3, 8, 1, 30), End: clock(-4, 2026, 3, 8, 3, 30)}},
		{"fall back", scoring.NewDate(2026, time.October, 26), Window{Start: clock(-4, 2026, 11, 1, 1, 30), End: clock(-5, 2026, 11, 1, 1, 30)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := build(lang("ja-JP", 60))
			in.TimeZone, in.WeekStart, in.Allocation.WeekStart = "America/New_York", tc.start, tc.start
			in.EvaluatedAt = tc.start.In(ny).Add(-time.Hour)
			in.Preferences.PreferredSessionMinutes = 60
			in.Availability = []Window{tc.win}
			res := plan(t, in)
			if len(res.PlannedSessions) != 1 || res.PlannedSessions[0].Minutes != 60 {
				t.Fatalf("sessions = %+v, want one of 60 minutes", res.PlannedSessions)
			}
			if !res.PlannedSessions[0].Start.Equal(tc.win.Start) || !res.PlannedSessions[0].End.Equal(tc.win.End) {
				t.Errorf("session = %v–%v, want %v–%v", res.PlannedSessions[0].Start, res.PlannedSessions[0].End, tc.win.Start, tc.win.End)
			}
			if got := res.PlannedSessions[0].Start.Location().String(); got != "America/New_York" {
				t.Errorf("session location = %s", got)
			}
		})
	}

	for _, tc := range []struct {
		name    string
		start   scoring.Date
		day     int
		minutes int
	}{
		{"a 23-hour day", scoring.NewDate(2026, time.March, 2), 6, 23 * 60},
		{"a 25-hour day", scoring.NewDate(2026, time.October, 26), 6, 25 * 60},
	} {
		t.Run(tc.name+" counts elapsed minutes", func(t *testing.T) {
			in := build(lang("ja-JP", tc.minutes))
			in.TimeZone, in.WeekStart, in.Allocation.WeekStart = "America/New_York", tc.start, tc.start
			in.EvaluatedAt = tc.start.In(ny).Add(-time.Hour)
			in.Preferences.PreferredSessionMinutes = tc.minutes
			in.Availability = []Window{{Start: tc.start.AddDays(tc.day).In(ny), End: tc.start.AddDays(tc.day + 1).In(ny)}}
			res := plan(t, in)
			if len(res.PlannedSessions) != 1 || res.PlannedSessions[0].Minutes != tc.minutes || res.PlannedSessions[0].Date.DaysUntil(tc.start.AddDays(tc.day)) != 0 {
				t.Fatalf("sessions = %+v, want one of %d minutes on %v", res.PlannedSessions, tc.minutes, tc.start.AddDays(tc.day))
			}
		})
	}

	t.Run("an offset that disagrees with the zone is rejected", func(t *testing.T) {
		in := build(lang("ja-JP", 60))
		start := scoring.NewDate(2026, time.March, 2)
		in.TimeZone, in.WeekStart, in.Allocation.WeekStart = "America/New_York", start, start
		in.EvaluatedAt = start.In(ny).Add(-time.Hour)
		in.Availability = []Window{{Start: clock(-5, 2026, 3, 8, 2, 30), End: clock(-4, 2026, 3, 8, 3, 30)}}
		wantInvalid(t, in, "availability")
	})
}

func TestManyWindowsArePlaced(t *testing.T) {
	const windows = 4000
	in := build(lang("ja-JP", windows))
	in.Preferences.MinSessionMinutes, in.Preferences.PreferredSessionMinutes = 1, 1
	for i := range windows {
		start := minuteInstant(2 * i)
		in.Availability = append(in.Availability, Window{Start: start, End: start.Add(time.Minute)})
	}
	if got := plan(t, in).Languages[0].ScheduledMinutes; got != windows {
		t.Fatalf("scheduled %d minutes, want %d", got, windows)
	}
}

func TestResultCarriesVersionsAndOrdersByRank(t *testing.T) {
	in := build(lang("nl-NL", 30), lang("ja-JP", 30).scored(0.9), lang("de-DE", 0), lang("fr-FR", 20))
	in.Availability = []Window{win(0, "09:00", "10:00"), win(2, "09:00", "09:30")}
	res := plan(t, in)
	if res.LearnerID != "learner-1" || res.TimeZone != "UTC" || res.TimeZoneRulesVersion != "2026a" ||
		res.AlgorithmVersion != AlgorithmVersion || res.PolicyVersion != "default-1" || !res.EvaluatedAt.Equal(in.EvaluatedAt) ||
		res.WeekStart.DaysUntil(week) != 0 {
		t.Errorf("header = %+v", res)
	}
	var languages []string
	for _, l := range res.Languages {
		languages = append(languages, l.LanguageCode)
	}
	if want := []string{"nl-NL", "ja-JP", "de-DE", "fr-FR"}; !slices.Equal(languages, want) {
		t.Errorf("languages = %v, want saved rank order %v", languages, want)
	}
	if got := res.Languages[2]; got.AllocatedMinutes != 0 || got.ScheduledMinutes != 0 || got.UnscheduledMinutes != 0 {
		t.Errorf("zero row = %+v", got)
	}
	var targets []string
	for _, d := range res.DailyTargets {
		targets = append(targets, d.LanguageCode+" "+d.Date.String())
	}
	if want := []string{"nl-NL 2026-12-14", "nl-NL 2026-12-16", "ja-JP 2026-12-14", "fr-FR 2026-12-14"}; !slices.Equal(targets, want) {
		t.Errorf("targets = %v, want %v", targets, want)
	}
	checkInvariants(t, res)
}
