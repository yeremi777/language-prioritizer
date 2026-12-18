package schedule

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/yeremi777/language-prioritizer/internal/allocation"
	"github.com/yeremi777/language-prioritizer/internal/scoring"
)

var week = scoring.NewDate(2026, time.December, 14)

func p(v int) *int { return &v }

type row struct {
	code    string
	score   float64
	minutes int
	// activities replaces the default single lesson when set; an empty non-nil slice means no eligible activity.
	activities []Activity
}

func lang(code string, minutes int) row { return row{code: code, score: 0.5, minutes: minutes} }

func (r row) scored(s float64) row { r.score = s; return r }

func (r row) with(a ...Activity) row {
	r.activities = append([]Activity{}, a...)
	return r
}

func lesson(code, id string) Activity { return Activity{ID: id, PathID: code + "-path"} }

func utc() *time.Location { return time.UTC }

// at is the instant of "HH:MM" on the day-th local date of the test week, counted from Monday.
func at(loc *time.Location, day int, clock string) time.Time {
	var h, m int
	if _, err := fmt.Sscanf(clock, "%d:%d", &h, &m); err != nil {
		panic(err)
	}
	return time.Date(2026, time.December, 14+day, h, m, 0, 0, loc)
}

func win(day int, from, to string) Window {
	return Window{Start: at(utc(), day, from), End: at(utc(), day, to)}
}

// build is a valid snapshot in UTC whose rows take saved ranks in argument order.
func build(rows ...row) Input {
	in := Input{
		LearnerID:            "learner-1",
		WeekStart:            week,
		TimeZone:             "UTC",
		TimeZoneRulesVersion: "2026a",
		EvaluatedAt:          at(utc(), -1, "00:00"),
		Allocation:           allocation.Result{LearnerID: "learner-1", WeekStart: week},
		SelectedPaths:        map[string]string{},
		Eligible:             map[string][]Activity{},
		Availability:         []Window{},
		Preferences:          Preferences{MinSessionMinutes: 10, PreferredSessionMinutes: 45, StudyWeekdays: map[string][]time.Weekday{}},
		Policy:               DefaultPolicy(),
	}
	for i, r := range rows {
		in.Allocation.Allocations = append(in.Allocation.Allocations, allocation.Allocation{
			LanguageCode: r.code, Rank: i + 1, Score: r.score, Minutes: r.minutes,
		})
		in.Allocation.AllocatedMinutes += r.minutes
		in.SelectedPaths[r.code] = r.code + "-path"
		if r.activities == nil {
			r.activities = []Activity{lesson(r.code, r.code+"-lesson")}
		}
		in.Eligible[r.code] = r.activities
	}
	return in
}

func plan(t *testing.T, in Input) Result {
	t.Helper()
	res, err := Plan(in)
	if err != nil {
		t.Fatalf("Plan() error = %v", err)
	}
	return res
}

func wantInvalid(t *testing.T, in Input, field string) {
	t.Helper()
	_, err := Plan(in)
	var ie *InputError
	if !errors.As(err, &ie) || !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Plan() error = %v, want an InputError", err)
	}
	if ie.Field != field {
		t.Fatalf("Plan() error field = %q, want %q (%v)", ie.Field, field, err)
	}
}
