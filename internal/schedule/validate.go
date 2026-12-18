package schedule

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/yeremi777/language-prioritizer/internal/allocation"
)

const (
	daysInWeek    = 7
	maxGapMinutes = daysInWeek * 24 * 60
)

// piece is free time within one local date, in whole minutes since the Unix epoch.
type piece struct {
	day        int
	start, end int64
}

// snapshot is a validated input in the form the placement works on.
type snapshot struct {
	loc    *time.Location
	rows   []allocation.Allocation
	pieces []piece
	// activities is each language's target activity ID, absent when its eligible list is empty.
	activities map[string]string
	rest       map[time.Weekday]bool
	study      map[string]map[time.Weekday]bool
}

func invalid(field, code, message string) error {
	return &InputError{Field: field, LanguageCode: code, Message: message}
}

// validate is the check of the raw snapshot, returning it with normalized availability.
func (in Input) validate() (snapshot, error) {
	var s snapshot
	if in.LearnerID == "" || in.LearnerID != in.Allocation.LearnerID {
		return s, invalid("learner_id", "", "must match the allocation learner")
	}
	if in.WeekStart.IsZero() || in.WeekStart.DaysUntil(in.Allocation.WeekStart) != 0 {
		return s, invalid("week_start", "", "must match the allocation week")
	}
	if in.WeekStart.Weekday() != time.Monday {
		return s, invalid("week_start", "", "must be a Monday")
	}
	if in.Policy.Version == "" {
		return s, invalid("policy.version", "", "is required")
	}
	if in.TimeZoneRulesVersion == "" {
		return s, invalid("time_zone_rules_version", "", "is required")
	}
	if in.EvaluatedAt.IsZero() {
		return s, invalid("evaluated_at", "", "is required")
	}
	loc, err := loadZone(in.TimeZone)
	if err != nil {
		return s, err
	}
	s.loc = loc
	if s.rows, err = in.validateRows(); err != nil {
		return s, err
	}
	if s.activities, err = in.validateEligible(s.rows); err != nil {
		return s, err
	}
	if s.rest, s.study, err = in.Preferences.validate(); err != nil {
		return s, err
	}
	if s.pieces, err = in.normalizeAvailability(loc); err != nil {
		return s, err
	}
	return s, nil
}

func loadZone(name string) (*time.Location, error) {
	if name != "" && name != "Local" {
		if loc, err := time.LoadLocation(name); err == nil {
			return loc, nil
		}
	}
	return nil, invalid("time_zone", "", "must be an IANA time zone name")
}

// validateRows is the check of the allocation rows, returning them in saved rank order.
func (in Input) validateRows() ([]allocation.Allocation, error) {
	rows := slices.Clone(in.Allocation.Allocations)
	seen := make(map[string]bool, len(rows))
	ranks := make(map[int]bool, len(rows))
	for _, r := range rows {
		switch {
		case r.LanguageCode == "":
			return nil, invalid("allocations", "", "language code is empty")
		case seen[r.LanguageCode]:
			return nil, invalid("allocations", r.LanguageCode, "language appears twice")
		case r.Rank < 1 || ranks[r.Rank]:
			return nil, invalid("allocations", r.LanguageCode, "saved ranks must be positive without repeats")
		case math.IsNaN(r.Score) || math.IsInf(r.Score, 0):
			return nil, invalid("allocations", r.LanguageCode, "score must be finite")
		case r.Minutes < 0:
			return nil, invalid("allocations", r.LanguageCode, "minutes must be nonnegative")
		}
		seen[r.LanguageCode], ranks[r.Rank] = true, true
	}
	slices.SortFunc(rows, func(a, b allocation.Allocation) int { return cmp.Compare(a.Rank, b.Rank) })
	return rows, nil
}

// validateEligible is the check of each eligible list against its row and selected path, returning the activity each language works on.
func (in Input) validateEligible(rows []allocation.Allocation) (map[string]string, error) {
	hasRow := make(map[string]bool, len(rows))
	for _, r := range rows {
		hasRow[r.LanguageCode] = true
	}
	ids := make(map[string]bool)
	targets := make(map[string]string, len(rows))
	for _, code := range slices.Sorted(maps.Keys(in.Eligible)) {
		if !hasRow[code] {
			return nil, invalid("eligible", code, "has no allocation row")
		}
		list := in.Eligible[code]
		path, selected := in.SelectedPaths[code]
		if len(list) > 0 && !selected {
			return nil, invalid("eligible", code, "has activities but no selected path")
		}
		for _, a := range list {
			switch {
			case a.ID == "":
				return nil, invalid("eligible", code, "activity ID is empty")
			case ids[a.ID]:
				return nil, invalid("eligible", code, "activity "+a.ID+" appears twice")
			case a.PathID != path:
				return nil, invalid("eligible", code, "activity "+a.ID+" is not on the selected path")
			}
			ids[a.ID] = true
		}
		if id, ok := nextActivity(list); ok {
			targets[code] = id
		}
	}
	return targets, nil
}

func (p Preferences) validate() (rest map[time.Weekday]bool, study map[string]map[time.Weekday]bool, err error) {
	switch {
	case p.MinSessionMinutes < 1:
		return nil, nil, invalid("minimum_session_minutes", "", "must be a positive whole number")
	case p.PreferredSessionMinutes < p.MinSessionMinutes:
		return nil, nil, invalid("preferred_session_minutes", "", "must not be below minimum_session_minutes")
	case p.MaxSessionsPerDate != nil && *p.MaxSessionsPerDate < 0:
		return nil, nil, invalid("max_sessions_per_date", "", "must be nonnegative")
	case p.GapMinutes < 0 || p.GapMinutes > maxGapMinutes:
		return nil, nil, invalid("gap_minutes", "", "must be from 0 to the minutes of a week")
	}
	if rest, err = weekdaySet("rest_weekdays", "", p.RestWeekdays); err != nil {
		return nil, nil, err
	}
	study = make(map[string]map[time.Weekday]bool, len(p.StudyWeekdays))
	for code, days := range p.StudyWeekdays {
		if study[code], err = weekdaySet("study_weekdays", code, days); err != nil {
			return nil, nil, err
		}
	}
	return rest, study, nil
}

func weekdaySet(field, code string, days []time.Weekday) (map[time.Weekday]bool, error) {
	set := make(map[time.Weekday]bool, len(days))
	for _, d := range days {
		if d < time.Sunday || d > time.Saturday {
			return nil, invalid(field, code, "must be a weekday from Sunday to Saturday")
		}
		set[d] = true
	}
	return set, nil
}

// nextActivity is the first uncompleted required activity, else the first uncompleted optional one, else the first activity.
func nextActivity(list []Activity) (string, bool) {
	if len(list) == 0 {
		return "", false
	}
	for _, optional := range []bool{false, true} {
		for _, a := range list {
			if a.Optional == optional && !a.Completed {
				return a.ID, true
			}
		}
	}
	return list[0].ID, true
}

// normalizeAvailability is the check of the windows, returning them merged, clipped to the evaluation instant, split by local date and rounded inward to whole minutes.
func (in Input) normalizeAvailability(loc *time.Location) ([]piece, error) {
	if in.Availability == nil {
		return nil, invalid("availability", "", "is required; an empty list means no available time")
	}
	var days [daysInWeek + 1]time.Time
	for i := range days {
		days[i] = in.WeekStart.AddDays(i).In(loc)
	}
	windows := slices.Clone(in.Availability)
	for _, w := range windows {
		switch {
		case !w.End.After(w.Start):
			return nil, invalid("availability", "", "each end must be after its start")
		case !offsetMatches(w.Start, loc) || !offsetMatches(w.End, loc):
			return nil, invalid("availability", "", "each offset must match the time zone at that instant")
		case w.Start.Before(days[0]) || w.End.After(days[daysInWeek]):
			return nil, invalid("availability", "", "each window must lie within the seven local dates of the week")
		}
	}
	slices.SortFunc(windows, func(a, b Window) int { return a.Start.Compare(b.Start) })
	var merged []Window
	for _, w := range windows {
		last := len(merged) - 1
		switch {
		case last >= 0 && w.Start.Before(merged[last].End):
			return nil, invalid("availability", "", "windows must not overlap")
		case last >= 0 && w.Start.Equal(merged[last].End):
			merged[last].End = w.End
		default:
			merged = append(merged, w)
		}
	}
	var pieces []piece
	for _, w := range merged {
		start := later(w.Start, in.EvaluatedAt)
		for day := range daysInWeek {
			lo, hi := later(start, days[day]), earlier(w.End, days[day+1])
			if first, last := ceilMinute(lo), floorMinute(hi); first < last {
				pieces = append(pieces, piece{day: day, start: first, end: last})
			}
		}
	}
	return pieces, nil
}

func offsetMatches(t time.Time, loc *time.Location) bool {
	_, got := t.Zone()
	_, want := t.In(loc).Zone()
	return got == want
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// ceilMinute is the first whole minute at or after t, in minutes since the Unix epoch.
func ceilMinute(t time.Time) int64 {
	floor := t.Truncate(time.Minute)
	if floor.Before(t) {
		floor = floor.Add(time.Minute)
	}
	return floor.Unix() / 60
}

// floorMinute is the last whole minute at or before t, in minutes since the Unix epoch.
func floorMinute(t time.Time) int64 { return t.Truncate(time.Minute).Unix() / 60 }
