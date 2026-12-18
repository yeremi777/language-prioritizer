package schedule

import (
	"math"
	"testing"
	"time"
)

func TestSnapshotRejections(t *testing.T) {
	two := func() Input {
		in := build(lang("ja-JP", 30).scored(0.9), lang("nl-NL", 30))
		in.Availability = []Window{win(0, "09:00", "10:00")}
		return in
	}
	for _, tc := range []struct {
		name   string
		mutate func(*Input)
		field  string
	}{
		{"learner mismatch", func(in *Input) { in.LearnerID = "other" }, "learner_id"},
		{"week mismatch", func(in *Input) { in.WeekStart = week.AddDays(7) }, "week_start"},
		{"week start not monday", func(in *Input) {
			in.WeekStart, in.Allocation.WeekStart = week.AddDays(1), week.AddDays(1)
		}, "week_start"},
		{"duplicate language rows", func(in *Input) {
			in.Allocation.Allocations[1].LanguageCode = "ja-JP"
		}, "allocations"},
		{"duplicate saved rank", func(in *Input) { in.Allocation.Allocations[1].Rank = 1 }, "allocations"},
		{"nonfinite score", func(in *Input) { in.Allocation.Allocations[0].Score = math.NaN() }, "allocations"},
		{"negative allocated minutes", func(in *Input) { in.Allocation.Allocations[0].Minutes = -1 }, "allocations"},
		{"eligible list without a row", func(in *Input) {
			in.Eligible["de-DE"] = []Activity{lesson("de-DE", "d1")}
			in.SelectedPaths["de-DE"] = "de-DE-path"
		}, "eligible"},
		{"duplicate activity identity", func(in *Input) {
			in.Eligible["nl-NL"] = []Activity{{ID: "ja-JP-lesson", PathID: "nl-NL-path"}}
		}, "eligible"},
		{"activity path differs", func(in *Input) {
			in.Eligible["ja-JP"] = []Activity{{ID: "x", PathID: "elsewhere"}}
		}, "eligible"},
		{"activities without a selected path", func(in *Input) { delete(in.SelectedPaths, "ja-JP") }, "eligible"},
		{"activity without a path ID", func(in *Input) {
			delete(in.SelectedPaths, "ja-JP")
			in.Eligible["ja-JP"] = []Activity{{ID: "x"}}
		}, "eligible"},
		{"zero minimum session", func(in *Input) { in.Preferences.MinSessionMinutes = 0 }, "minimum_session_minutes"},
		{"preferred below minimum", func(in *Input) { in.Preferences.PreferredSessionMinutes = 5 }, "preferred_session_minutes"},
		{"negative daily cap", func(in *Input) { in.Preferences.MaxSessionsPerDate = p(-1) }, "max_sessions_per_date"},
		{"negative gap", func(in *Input) { in.Preferences.GapMinutes = -1 }, "gap_minutes"},
		{"gap beyond the week", func(in *Input) { in.Preferences.GapMinutes = 7*24*60 + 1 }, "gap_minutes"},
		{"rest weekday out of range", func(in *Input) { in.Preferences.RestWeekdays = []time.Weekday{7} }, "rest_weekdays"},
		{"study weekday out of range", func(in *Input) {
			in.Preferences.StudyWeekdays["ja-JP"] = []time.Weekday{-1}
		}, "study_weekdays"},
		{"empty zone", func(in *Input) { in.TimeZone = "" }, "time_zone"},
		{"local zone", func(in *Input) { in.TimeZone = "Local" }, "time_zone"},
		{"unknown zone", func(in *Input) { in.TimeZone = "Mars/Olympus" }, "time_zone"},
		{"missing rules version", func(in *Input) { in.TimeZoneRulesVersion = "" }, "time_zone_rules_version"},
		{"missing policy version", func(in *Input) { in.Policy.Version = "" }, "policy.version"},
		{"missing evaluation instant", func(in *Input) { in.EvaluatedAt = time.Time{} }, "evaluated_at"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := two()
			tc.mutate(&in)
			wantInvalid(t, in, tc.field)
		})
	}
}

func TestMissingAndEmptyEligibleAreValid(t *testing.T) {
	in := build(lang("ja-JP", 30).with(), lang("nl-NL", 30))
	delete(in.Eligible, "nl-NL")
	delete(in.SelectedPaths, "nl-NL")
	in.Availability = []Window{win(0, "09:00", "10:00")}
	res := plan(t, in)
	if len(res.PlannedSessions) != 0 {
		t.Fatalf("sessions = %v, want none", res.PlannedSessions)
	}
	checkOutcome(t, res, outcome{
		unscheduled: map[string]int{"ja-JP": 30, "nl-NL": 30},
		reasons:     map[string][]Reason{"ja-JP": limit(ReasonNoEligibleActivity, 30), "nl-NL": limit(ReasonNoEligibleActivity, 30)},
	})
}

func TestScoreAboveOneByRoundingIsAccepted(t *testing.T) {
	in := build(lang("ja-JP", 30).scored(math.Nextafter(1, 2)))
	in.Availability = []Window{win(0, "09:00", "10:00")}
	plan(t, in)
}

func TestAvailabilityRejections(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	base := func() Input {
		in := build(lang("ja-JP", 30))
		in.Availability = []Window{win(0, "09:00", "10:00")}
		return in
	}
	for _, tc := range []struct {
		name string
		set  func(*Input)
	}{
		{"missing list", func(in *Input) { in.Availability = nil }},
		{"end equals start", func(in *Input) { in.Availability = []Window{win(0, "09:00", "09:00")} }},
		{"end before start", func(in *Input) { in.Availability = []Window{win(0, "10:00", "09:00")} }},
		{"overlap", func(in *Input) {
			in.Availability = []Window{win(1, "09:00", "10:00"), win(0, "09:00", "10:00"), win(1, "09:30", "11:00")}
		}},
		{"overlap by one minute", func(in *Input) {
			in.Availability = []Window{win(0, "09:00", "10:00"), win(0, "09:59", "11:00")}
		}},
		{"starts before the week", func(in *Input) { in.Availability = []Window{win(-1, "23:00", "23:30")} }},
		{"extends past the week", func(in *Input) {
			in.Availability = []Window{{Start: at(utc(), 6, "23:30"), End: at(utc(), 7, "00:01")}}
		}},
		{"offset disagrees with the zone", func(in *Input) {
			// December in New York is −05:00; this window claims −04:00.
			in.TimeZone = "America/New_York"
			in.EvaluatedAt = at(ny, -1, "00:00")
			edt := time.FixedZone("", -4*3600)
			in.Availability = []Window{{Start: at(edt, 0, "09:00"), End: at(edt, 0, "10:00")}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := base()
			tc.set(&in)
			wantInvalid(t, in, "availability")
		})
	}
}

func TestAvailabilityAcceptsWeekEndBoundaryAndTouchingWindows(t *testing.T) {
	in := build(lang("ja-JP", 30))
	in.Availability = []Window{
		{Start: at(utc(), 6, "23:00"), End: at(utc(), 7, "00:00")},
		win(0, "09:00", "09:30"), win(0, "09:30", "10:00"),
	}
	plan(t, in)
}
