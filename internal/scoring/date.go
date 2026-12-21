package scoring

import (
	"encoding/json"
	"time"
)

// Date is a learner-local calendar date.
type Date struct{ day time.Time }

func NewDate(year int, month time.Month, day int) Date {
	return Date{time.Date(year, month, day, 0, 0, 0, 0, time.UTC)}
}

func (d Date) AddDays(n int) Date { return Date{d.day.AddDate(0, 0, n)} }

// DaysUntil is the whole days from d to other, negative when other is earlier.
func (d Date) DaysUntil(other Date) int { return int(other.day.Sub(d.day).Hours() / 24) }

func (d Date) IsZero() bool { return d.day.IsZero() }

func (d Date) String() string { return d.day.Format(time.DateOnly) }

func (d Date) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

func (d *Date) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return err
	}
	day, err := time.Parse(time.DateOnly, text)
	if err != nil {
		return err
	}
	*d = NewDate(day.Year(), day.Month(), day.Day())
	return nil
}

func (d Date) Weekday() time.Weekday { return d.day.Weekday() }

// In is local midnight of d in loc, or the first later instant when a clock change skips it.
func (d Date) In(loc *time.Location) time.Time {
	t := time.Date(d.day.Year(), d.day.Month(), d.day.Day(), 0, 0, 0, 0, loc)
	for time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC).Before(d.day) {
		t = t.Add(time.Minute)
	}
	return t
}
