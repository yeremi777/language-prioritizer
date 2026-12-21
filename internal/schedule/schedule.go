package schedule

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/yeremi777/language-prioritizer/internal/allocation"
	"github.com/yeremi777/language-prioritizer/internal/scoring"
)

const AlgorithmVersion = "1"

var ErrInvalidInput = errors.New("invalid schedule input")

// ReasonCode is the stable machine-readable cause of an unscheduled balance.
type ReasonCode string

const (
	ReasonNoEligibleActivity       ReasonCode = "NO_ELIGIBLE_ACTIVITY"
	ReasonBelowMinimumSession      ReasonCode = "BELOW_MINIMUM_SESSION"
	ReasonDailySessionLimit        ReasonCode = "DAILY_SESSION_LIMIT"
	ReasonMinimumGap               ReasonCode = "MINIMUM_GAP"
	ReasonInsufficientAvailability ReasonCode = "INSUFFICIENT_AVAILABILITY"
)

type Policy struct {
	Version string
}

func DefaultPolicy() Policy { return Policy{Version: "default-1"} }

// Activity is one eligible activity, listed in path order.
type Activity struct {
	ID        string
	PathID    string
	Optional  bool
	Completed bool
}

// Window is one available interval, start-inclusive and end-exclusive.
type Window struct {
	Start, End time.Time
}

// Preferences are the learner's session rules; a nil MaxSessionsPerDate is unlimited.
type Preferences struct {
	MinSessionMinutes       int
	PreferredSessionMinutes int
	MaxSessionsPerDate      *int
	GapMinutes              int
	RestWeekdays            []time.Weekday
	StudyWeekdays           map[string][]time.Weekday
}

// Input is the snapshot of one learner and week; nil Availability is missing and empty means no available time.
type Input struct {
	LearnerID            string
	WeekStart            scoring.Date
	TimeZone             string
	TimeZoneRulesVersion string
	EvaluatedAt          time.Time
	Allocation           allocation.Result
	SelectedPaths        map[string]string
	Eligible             map[string][]Activity
	Availability         []Window
	Preferences          Preferences
	Policy               Policy
}

// InputError is the field, and the language when one applies, that failed validation.
type InputError struct {
	Field        string
	LanguageCode string
	Message      string
}

func (e *InputError) Error() string {
	if e.LanguageCode != "" {
		return fmt.Sprintf("%v: %s for %s: %s", ErrInvalidInput, e.Field, e.LanguageCode, e.Message)
	}
	return fmt.Sprintf("%v: %s: %s", ErrInvalidInput, e.Field, e.Message)
}

func (e *InputError) Unwrap() error { return ErrInvalidInput }

// PlannedSession is one scheduled study block on a learner-local date.
type PlannedSession struct {
	ID           string       `json:"id,omitempty"`
	LanguageCode string       `json:"language_code"`
	ActivityID   string       `json:"activity_id"`
	Start        time.Time    `json:"start"`
	End          time.Time    `json:"end"`
	Minutes      int          `json:"minutes"`
	Date         scoring.Date `json:"date"`
}

// DailyTarget is the total planned minutes of one language on one learner-local date.
type DailyTarget struct {
	LanguageCode string       `json:"language_code"`
	Date         scoring.Date `json:"date"`
	Minutes      int          `json:"minutes"`
}

// Reason is a cause code with the limiting value: the cap, the gap, the minimum or the unscheduled balance.
type Reason struct {
	Code  ReasonCode `json:"code"`
	Limit int        `json:"limit"`
}

// Warning is the explanation of one language's positive unscheduled balance.
type Warning struct {
	LanguageCode       string   `json:"language_code"`
	UnscheduledMinutes int      `json:"unscheduled_minutes"`
	Reasons            []Reason `json:"reasons"`
}

// LanguageMinutes is the accounting of one allocation row; scheduled plus unscheduled equals allocated.
type LanguageMinutes struct {
	LanguageCode       string `json:"language_code"`
	Rank               int    `json:"rank"`
	AllocatedMinutes   int    `json:"allocated_minutes"`
	ScheduledMinutes   int    `json:"scheduled_minutes"`
	UnscheduledMinutes int    `json:"unscheduled_minutes"`
}

type Result struct {
	LearnerID            string            `json:"learner_id"`
	WeekStart            scoring.Date      `json:"week_start"`
	TimeZone             string            `json:"time_zone"`
	TimeZoneRulesVersion string            `json:"time_zone_rules_version"`
	EvaluatedAt          time.Time         `json:"evaluated_at"`
	AlgorithmVersion     string            `json:"algorithm_version"`
	PolicyVersion        string            `json:"policy_version"`
	PlannedSessions      []PlannedSession  `json:"planned_sessions"`
	DailyTargets         []DailyTarget     `json:"daily_targets"`
	Warnings             []Warning         `json:"warnings"`
	Languages            []LanguageMinutes `json:"languages"`
}

// Plan is the greedy schedule of one week, languages taken by descending score.
func Plan(in Input) (Result, error) {
	snap, err := in.validate()
	if err != nil {
		return Result{}, err
	}
	s := &planner{snap: snap, prefs: in.Preferences}
	balances := make(map[string]int, len(snap.rows))
	reasons := make(map[string][]Reason, len(snap.rows))
	order := slices.Clone(snap.rows)
	slices.SortFunc(order, func(a, b allocation.Allocation) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), strings.Compare(a.LanguageCode, b.LanguageCode))
	})
	for _, row := range order {
		code := row.LanguageCode
		if _, ok := snap.activities[code]; !ok {
			balances[code] = row.Minutes
			if row.Minutes > 0 {
				reasons[code] = []Reason{{Code: ReasonNoEligibleActivity, Limit: row.Minutes}}
			}
			continue
		}
		balances[code] = s.place(code, row.Minutes)
		if balances[code] > 0 {
			reasons[code] = s.explain(code, balances[code])
		}
	}
	return s.result(in, balances, reasons), nil
}

func (s *planner) result(in Input, balances map[string]int, reasons map[string][]Reason) Result {
	res := Result{
		LearnerID: in.LearnerID, WeekStart: in.WeekStart,
		TimeZone: in.TimeZone, TimeZoneRulesVersion: in.TimeZoneRulesVersion, EvaluatedAt: in.EvaluatedAt,
		AlgorithmVersion: AlgorithmVersion, PolicyVersion: in.Policy.Version,
		PlannedSessions: []PlannedSession{}, DailyTargets: []DailyTarget{}, Warnings: []Warning{}, Languages: []LanguageMinutes{},
	}
	perDay := make(map[string][daysInWeek]int, len(s.snap.rows))
	for _, x := range s.sessions {
		minutes := int(x.end - x.start)
		res.PlannedSessions = append(res.PlannedSessions, PlannedSession{
			LanguageCode: x.language, ActivityID: s.snap.activities[x.language],
			Start: time.Unix(x.start*60, 0).In(s.snap.loc), End: time.Unix(x.end*60, 0).In(s.snap.loc),
			Minutes: minutes, Date: in.WeekStart.AddDays(x.day),
		})
		days := perDay[x.language]
		days[x.day] += minutes
		perDay[x.language] = days
	}
	for _, row := range s.snap.rows {
		code := row.LanguageCode
		res.Languages = append(res.Languages, LanguageMinutes{
			LanguageCode: code, Rank: row.Rank, AllocatedMinutes: row.Minutes,
			ScheduledMinutes: row.Minutes - balances[code], UnscheduledMinutes: balances[code],
		})
		for day, minutes := range perDay[code] {
			if minutes > 0 {
				res.DailyTargets = append(res.DailyTargets, DailyTarget{LanguageCode: code, Date: in.WeekStart.AddDays(day), Minutes: minutes})
			}
		}
		if balances[code] > 0 {
			res.Warnings = append(res.Warnings, Warning{LanguageCode: code, UnscheduledMinutes: balances[code], Reasons: reasons[code]})
		}
	}
	return res
}
