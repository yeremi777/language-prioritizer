package scoring

import (
	"errors"
	"testing"
	"time"
)

var (
	thisWeek = day(14)
	lastWeek = day(7)
	weekBack = day(7).AddDays(-7)
)

func jaInput(sessions []ActualStudySession, weeks ...Week) Input {
	in := input(1)
	in.Snapshot = Snapshot{StudySessions: sessions, Languages: map[string]LanguageHistory{"ja": {Weeks: weeks}}}
	return in
}

func deficit(t *testing.T, in Input) SignalResult {
	t.Helper()
	rs, err := Score(in)
	if err != nil {
		t.Fatalf("Score() error = %v", err)
	}
	return rs[0].Signals[1]
}

func dailyWeek(start Date, targets ...DailyTarget) Week {
	return Week{Start: start, Covered: true, ScheduleRecorded: true, DailyTargets: targets}
}

func weeklyWeek(start Date, target int) Week {
	return Week{Start: start, Covered: true, WeeklyTargetMinutes: target}
}

func TestTargetDeficit(t *testing.T) {
	for _, tc := range []struct {
		name     string
		sessions []ActualStudySession
		weeks    []Week
		want     *float64
		reason   Reason
	}{
		{
			"two target dates, one badly missed",
			[]ActualStudySession{mustLogged(t, "ja", day(8), 180), mustLogged(t, "ja", day(9), 20)},
			[]Week{dailyWeek(lastWeek, DailyTarget{day(8), 90}, DailyTarget{day(9), 90})},
			new(70.0 / 180), ReasonDeficitDailyTargets,
		},
		{
			"surplus on one date never offsets another",
			[]ActualStudySession{mustLogged(t, "ja", day(8), 500)},
			[]Week{dailyWeek(lastWeek, DailyTarget{day(8), 30}, DailyTarget{day(9), 30})},
			new(0.5), ReasonDeficitDailyTargets,
		},
		{
			"weekly targets only, surplus week and empty week",
			[]ActualStudySession{mustLogged(t, "ja", day(8), 180)},
			[]Week{weeklyWeek(lastWeek, 90), weeklyWeek(weekBack, 90)},
			new(0.5), ReasonDeficitWeeklyFallback,
		},
		{
			"one covered week with 20 of 100 weekly minutes",
			[]ActualStudySession{mustLogged(t, "ja", day(8), 20)},
			[]Week{weeklyWeek(lastWeek, 100)},
			new(0.8), ReasonDeficitWeeklyFallback,
		},
		{
			"second covered week with no study",
			[]ActualStudySession{mustLogged(t, "ja", day(8), 20)},
			[]Week{weeklyWeek(lastWeek, 100), weeklyWeek(weekBack, 100)},
			new(0.9), ReasonDeficitWeeklyFallback,
		},
		{
			"daily and weekly weeks are averaged together",
			nil,
			[]Week{dailyWeek(lastWeek, DailyTarget{day(8), 30}), weeklyWeek(weekBack, 100)},
			new(1.0), ReasonDeficitMixedTargets,
		},
		{
			"moved session leaves one target date",
			[]ActualStudySession{mustLogged(t, "ja", day(9), 30)},
			[]Week{dailyWeek(lastWeek, DailyTarget{day(9), 30})},
			new(0.0), ReasonDeficitDailyTargets,
		},
		{
			"zero weekly target and no daily targets",
			nil,
			[]Week{weeklyWeek(lastWeek, 0)},
			nil, ReasonDeficitNoUsableWeeks,
		},
		{
			"known schedule without targets",
			nil,
			[]Week{dailyWeek(lastWeek)},
			nil, ReasonDeficitNoUsableWeeks,
		},
		{
			"only zero daily targets",
			nil,
			[]Week{dailyWeek(lastWeek, DailyTarget{day(8), 0})},
			nil, ReasonDeficitNoUsableWeeks,
		},
		{
			"week without full history coverage",
			nil,
			[]Week{{Start: lastWeek, ScheduleRecorded: true, DailyTargets: []DailyTarget{{day(8), 30}}}},
			nil, ReasonDeficitNoUsableWeeks,
		},
		{
			"week outside the lookback",
			nil,
			[]Week{weeklyWeek(day(14).AddDays(-7*5), 100)},
			nil, ReasonDeficitNoUsableWeeks,
		},
		{
			"planning week is not completed",
			nil,
			[]Week{weeklyWeek(thisWeek, 100)},
			nil, ReasonDeficitNoUsableWeeks,
		},
		{
			"no history at all",
			nil, nil,
			nil, ReasonDeficitNoUsableWeeks,
		},
		{
			"study on the day before the week belongs to the earlier week",
			[]ActualStudySession{mustLogged(t, "ja", day(6), 100)},
			[]Week{weeklyWeek(lastWeek, 100)},
			new(1.0), ReasonDeficitWeeklyFallback,
		},
		{
			"study on the last day of the week counts",
			[]ActualStudySession{mustLogged(t, "ja", day(13), 100)},
			[]Week{weeklyWeek(lastWeek, 100)},
			new(0.0), ReasonDeficitWeeklyFallback,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := deficit(t, jaInput(tc.sessions, tc.weeks...))
			if got.Reason != tc.reason || (got.Observed == nil) != (tc.want == nil) || (tc.want != nil && !near(*got.Observed, *tc.want)) {
				t.Fatalf("deficit = %+v (observed %v), want %v with reason %s", got, deref(got.Observed), deref(tc.want), tc.reason)
			}
		})
	}
}

func deref(f *float64) any {
	if f == nil {
		return "unknown"
	}
	return *f
}

func TestTargetDeficitMovesScore(t *testing.T) {
	in := jaInput([]ActualStudySession{mustLogged(t, "ja", day(8), 20)}, weeklyWeek(lastWeek, 100))
	if got := scores(t, in)[0]; !near(got, 0.725) {
		t.Fatalf("score = %v, want 0.725", got)
	}
	in = jaInput([]ActualStudySession{mustLogged(t, "ja", day(8), 20)}, weeklyWeek(lastWeek, 100), weeklyWeek(weekBack, 100))
	if got := scores(t, in)[0]; !near(got, 0.75) {
		t.Fatalf("score = %v, want 0.75", got)
	}
	in = jaInput(nil, weeklyWeek(lastWeek, 0))
	if got := scores(t, in)[0]; !near(got, 0.65) {
		t.Fatalf("score = %v, want 0.65", got)
	}
}

func TestLookbackIsConfigurable(t *testing.T) {
	in := jaInput(nil, weeklyWeek(lastWeek, 100), weeklyWeek(weekBack, 100))
	in.Policy.LookbackWeeks = 1
	in.Snapshot.StudySessions = []ActualStudySession{mustLogged(t, "ja", day(8), 100)}
	if got := deficit(t, in); got.Observed == nil || *got.Observed != 0 {
		t.Fatalf("deficit = %+v, want 0 from the single most recent week", got)
	}
}

func TestInvalidWeeks(t *testing.T) {
	for _, tc := range []struct {
		name  string
		weeks []Week
	}{
		{"duplicate week", []Week{weeklyWeek(lastWeek, 100), weeklyWeek(lastWeek, 50)}},
		{"target date outside the week", []Week{dailyWeek(lastWeek, DailyTarget{day(14), 30})}},
		{"duplicate target date", []Week{dailyWeek(lastWeek, DailyTarget{day(8), 30}, DailyTarget{day(8), 10})}},
		{"negative daily target", []Week{dailyWeek(lastWeek, DailyTarget{day(8), -1})}},
		{"negative weekly target", []Week{weeklyWeek(lastWeek, -5)}},
		{"daily targets without a recorded schedule", []Week{{Start: lastWeek, Covered: true, DailyTargets: []DailyTarget{{day(8), 30}}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Score(jaInput(nil, tc.weeks...)); !errors.Is(err, ErrInvalidSnapshot) {
				t.Fatalf("error = %v, want ErrInvalidSnapshot", err)
			}
		})
	}
}

func TestWeekBoundaryUsesLearnerLocation(t *testing.T) {
	jakarta, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	// 20:00 UTC on Dec 13 is 03:00 on Dec 14 in Jakarta: the planning week, not last week.
	s := mustTimed(t, "ja", at(time.UTC, 13, 20, 0), at(time.UTC, 13, 21, 40))
	in := jaInput([]ActualStudySession{s}, weeklyWeek(lastWeek, 100))
	in.Location = jakarta
	if got := deficit(t, in); got.Observed == nil || *got.Observed != 1 {
		t.Fatalf("deficit = %+v, want 1 because the session falls in the planning week", got)
	}
}

func TestDailyTargetOrderDoesNotChangeShortfall(t *testing.T) {
	targets := []DailyTarget{{day(8), 21}, {day(9), 47}, {day(10), 105}, {day(11), 38}}
	var sessions []ActualStudySession
	for i, seconds := range []int{965, 866, 2466, 898} {
		start := time.Date(2026, time.December, 8+i, 9, 0, 0, 0, time.UTC)
		sessions = append(sessions, mustTimed(t, "ja", start, start.Add(time.Duration(seconds)*time.Second)))
	}
	reversed := []DailyTarget{targets[3], targets[2], targets[1], targets[0]}
	a := deficit(t, jaInput(sessions, dailyWeek(lastWeek, targets...)))
	b := deficit(t, jaInput(sessions, dailyWeek(lastWeek, reversed...)))
	if a.Observed == nil || b.Observed == nil || *a.Observed != *b.Observed {
		t.Fatalf("deficit differs with target order: %v and %v", deref(a.Observed), deref(b.Observed))
	}
}

func TestWeekStartMustAlignWithPlanningWeek(t *testing.T) {
	if _, err := Score(jaInput(nil, weeklyWeek(day(8), 100))); !errors.Is(err, ErrInvalidSnapshot) {
		t.Fatalf("error = %v, want ErrInvalidSnapshot for a week that starts mid planning week", err)
	}
}
