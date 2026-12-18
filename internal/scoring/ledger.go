package scoring

import (
	"fmt"
	"time"
)

// ActualStudySession is one record of study, timed or logged by duration only.
type ActualStudySession struct {
	language string
	timed    bool
	start    time.Time
	end      time.Time
	date     Date
	duration time.Duration
}

func TimedStudySession(language string, start, end time.Time) (ActualStudySession, error) {
	if language == "" || start.IsZero() || end.IsZero() || end.Before(start) {
		return ActualStudySession{}, fmt.Errorf("%w: timed study session needs a language, a start and an end after it", ErrInvalidSnapshot)
	}
	return ActualStudySession{language: language, timed: true, start: start, end: end}, nil
}

func LoggedStudySession(language string, date Date, minutes int) (ActualStudySession, error) {
	if language == "" || date.IsZero() || minutes < 0 {
		return ActualStudySession{}, fmt.Errorf("%w: logged study session needs a language, a date and nonnegative minutes", ErrInvalidSnapshot)
	}
	return ActualStudySession{language: language, date: date, duration: time.Duration(minutes) * time.Minute}, nil
}

type dayKey struct {
	language string
	date     Date
}

// Ledger is actual study time bucketed by language and learner-local date.
type Ledger struct {
	byDay map[dayKey]time.Duration
}

// DayProgress is actual minutes measured against one daily target.
type DayProgress struct {
	Actual    float64
	Remaining float64
	Bonus     float64
	Met       bool
}

func NewLedger(loc *time.Location, sessions []ActualStudySession) (Ledger, error) {
	if loc == nil {
		return Ledger{}, fmt.Errorf("%w: ledger needs the learner location", ErrInvalidInput)
	}
	l := Ledger{byDay: make(map[dayKey]time.Duration)}
	for _, s := range sessions {
		if s.language == "" {
			return Ledger{}, fmt.Errorf("%w: study session was not built by TimedStudySession or LoggedStudySession", ErrInvalidSnapshot)
		}
		if !s.timed {
			l.byDay[dayKey{s.language, s.date}] += s.duration
			continue
		}
		cursor, end := s.start.In(loc), s.end.In(loc)
		for cursor.Before(end) {
			y, m, d := cursor.Date()
			next := nextLocalDay(cursor)
			if end.Before(next) {
				next = end
			}
			l.byDay[dayKey{s.language, NewDate(y, m, d)}] += next.Sub(cursor)
			cursor = next
		}
	}
	return l, nil
}

// nextLocalDay is the first instant after t on a later local date, which a skipped or repeated midnight can move off 00:00.
func nextLocalDay(t time.Time) time.Time {
	y, m, d := t.Date()
	next := time.Date(y, m, d+1, 0, 0, 0, 0, t.Location())
	for ny, nm, nd := next.Date(); !next.After(t) || (ny == y && nm == m && nd == d); ny, nm, nd = next.Date() {
		next = next.Add(15 * time.Minute)
	}
	return next
}

func (l Ledger) actual(language string, date Date) time.Duration {
	return l.byDay[dayKey{language, date}]
}

func (l Ledger) Day(language string, date Date, targetMinutes int) DayProgress {
	actual := l.actual(language, date).Minutes()
	target := float64(targetMinutes)
	p := DayProgress{Actual: actual}
	if targetMinutes > 0 {
		p.Remaining = max(0, target-actual)
		p.Bonus = max(0, actual-target)
		p.Met = actual >= target
	}
	return p
}

func (l Ledger) week(language string, start Date) time.Duration {
	var total time.Duration
	for i := range 7 {
		total += l.actual(language, start.AddDays(i))
	}
	return total
}
