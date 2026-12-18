package scoring

import (
	"errors"
	"testing"
	"time"
)

func at(loc *time.Location, d, h, m int) time.Time {
	return time.Date(2026, time.December, d, h, m, 0, 0, loc)
}

func mustTimed(t *testing.T, lang string, start, end time.Time) ActualStudySession {
	t.Helper()
	s, err := TimedStudySession(lang, start, end)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func mustLogged(t *testing.T, lang string, d Date, minutes int) ActualStudySession {
	t.Helper()
	s, err := LoggedStudySession(lang, d, minutes)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestDayProgress(t *testing.T) {
	for _, tc := range []struct {
		name     string
		sessions []ActualStudySession
		target   int
		want     DayProgress
	}{
		{"nothing logged", nil, 30, DayProgress{Remaining: 30}},
		{"one of two sessions", []ActualStudySession{mustLogged(t, "ja", day(15), 20)}, 30, DayProgress{Actual: 20, Remaining: 10}},
		{"two sessions meet the target", []ActualStudySession{mustLogged(t, "ja", day(15), 20), mustLogged(t, "ja", day(15), 10)}, 30, DayProgress{Actual: 30, Met: true}},
		{"one long session carries bonus", []ActualStudySession{mustLogged(t, "ja", day(15), 70)}, 30, DayProgress{Actual: 70, Bonus: 40, Met: true}},
		{"no target requires nothing", []ActualStudySession{mustLogged(t, "ja", day(15), 25)}, 0, DayProgress{Actual: 25}},
		{"other date does not count", []ActualStudySession{mustLogged(t, "ja", day(14), 90)}, 30, DayProgress{Remaining: 30}},
		{"other language does not count", []ActualStudySession{mustLogged(t, "nl", day(15), 90)}, 30, DayProgress{Remaining: 30}},
		{"timed session counts on its date", []ActualStudySession{mustTimed(t, "ja", at(time.UTC, 15, 9, 0), at(time.UTC, 15, 9, 45))}, 30, DayProgress{Actual: 45, Bonus: 15, Met: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := mustLedger(t, time.UTC, tc.sessions).Day("ja", day(15), tc.target)
			if got != tc.want {
				t.Fatalf("progress = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestTimedSessionSplitsAtLocalMidnight(t *testing.T) {
	jakarta, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	// 23:45 to 00:15 in Jakarta is 16:45 to 17:15 UTC, a single UTC date.
	l := mustLedger(t, jakarta, []ActualStudySession{mustTimed(t, "ja", at(jakarta, 15, 23, 45), at(jakarta, 16, 0, 15))})
	for _, d := range []Date{day(15), day(16)} {
		if got := l.Day("ja", d, 15); got != (DayProgress{Actual: 15, Met: true}) {
			t.Fatalf("%s progress = %+v, want 15 actual minutes and met", d, got)
		}
	}
}

func TestTimedSessionSpanningDays(t *testing.T) {
	l := mustLedger(t, time.UTC, []ActualStudySession{mustTimed(t, "ja", at(time.UTC, 15, 22, 0), at(time.UTC, 17, 1, 0))})
	for d, want := range map[int]float64{15: 120, 16: 1440, 17: 60} {
		if got := l.Day("ja", day(d), 0).Actual; got != want {
			t.Fatalf("day %d actual = %v, want %v", d, got, want)
		}
	}
}

func TestSessionsAreAttributedInLedgerLocation(t *testing.T) {
	jakarta, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	// 20:00 UTC on the 15th is 03:00 on the 16th in Jakarta.
	s := mustTimed(t, "ja", at(time.UTC, 15, 20, 0), at(time.UTC, 15, 20, 30))
	if got := mustLedger(t, jakarta, []ActualStudySession{s}).Day("ja", day(16), 0).Actual; got != 30 {
		t.Fatalf("Jakarta date 16 actual = %v, want 30", got)
	}
}

func TestInvalidSessions(t *testing.T) {
	if _, err := TimedStudySession("ja", at(time.UTC, 15, 10, 0), at(time.UTC, 15, 9, 0)); !errors.Is(err, ErrInvalidSnapshot) {
		t.Fatalf("end before start: error = %v", err)
	}
	if _, err := TimedStudySession("", at(time.UTC, 15, 9, 0), at(time.UTC, 15, 10, 0)); !errors.Is(err, ErrInvalidSnapshot) {
		t.Fatalf("empty language: error = %v", err)
	}
	if _, err := LoggedStudySession("ja", day(15), -1); !errors.Is(err, ErrInvalidSnapshot) {
		t.Fatalf("negative minutes: error = %v", err)
	}
	if _, err := LoggedStudySession("ja", Date{}, 10); !errors.Is(err, ErrInvalidSnapshot) {
		t.Fatalf("zero date: error = %v", err)
	}
}

func mustLedger(t *testing.T, loc *time.Location, sessions []ActualStudySession) Ledger {
	t.Helper()
	l, err := NewLedger(loc, sessions)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestTimedStudySessionAcrossClockChanges(t *testing.T) {
	santiago, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Fatal(err)
	}
	newYork, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		loc   *time.Location
		start time.Time
		end   time.Time
		want  map[Date]float64
	}{
		{
			"midnight skipped by spring forward", santiago,
			time.Date(2026, time.September, 5, 22, 0, 0, 0, santiago), time.Date(2026, time.September, 5, 22, 0, 0, 0, santiago).Add(5 * time.Hour),
			map[Date]float64{NewDate(2026, time.September, 5): 120, NewDate(2026, time.September, 6): 180},
		},
		{
			"day lengthened by fall back", newYork,
			time.Date(2026, time.November, 1, 0, 0, 0, 0, newYork), time.Date(2026, time.November, 2, 0, 0, 0, 0, newYork),
			map[Date]float64{NewDate(2026, time.November, 1): 1500},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := mustLedger(t, tc.loc, []ActualStudySession{mustTimed(t, "ja", tc.start, tc.end)})
			for d, want := range tc.want {
				if got := l.Day("ja", d, 0).Actual; got != want {
					t.Fatalf("%s actual = %v, want %v", d, got, want)
				}
			}
		})
	}
}

func TestInvalidTimedSessionBounds(t *testing.T) {
	if _, err := TimedStudySession("ja", time.Time{}, at(time.UTC, 15, 9, 0)); !errors.Is(err, ErrInvalidSnapshot) {
		t.Fatalf("zero start: error = %v", err)
	}
	if _, err := TimedStudySession("ja", at(time.UTC, 15, 9, 0), time.Time{}); !errors.Is(err, ErrInvalidSnapshot) {
		t.Fatalf("zero end: error = %v", err)
	}
	if _, err := NewLedger(nil, nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("nil location: error = %v", err)
	}
}

func TestLedgerRefusesUnbuiltSession(t *testing.T) {
	if _, err := NewLedger(time.UTC, []ActualStudySession{{}}); !errors.Is(err, ErrInvalidSnapshot) {
		t.Fatalf("error = %v, want ErrInvalidSnapshot", err)
	}
}

func TestOneOfTwoDailyTargetsMet(t *testing.T) {
	l := mustLedger(t, time.UTC, []ActualStudySession{mustLogged(t, "ja", day(8), 180), mustLogged(t, "ja", day(9), 20)})
	first, second := l.Day("ja", day(8), 90), l.Day("ja", day(9), 90)
	if first.Actual+second.Actual != 200 || !first.Met || second.Met || second.Remaining != 70 {
		t.Fatalf("first = %+v, second = %+v; want 200 minutes recorded and only the first target met", first, second)
	}
}
