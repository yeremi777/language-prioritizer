package scoring

import "time"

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
