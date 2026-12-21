package learner

import (
	"errors"
	"fmt"
	"time"

	"github.com/yeremi777/language-prioritizer/internal/httpx"
	"github.com/yeremi777/language-prioritizer/internal/language"
)

const (
	maxWeeklyMinutes  = 7 * 24 * 60
	maxSessionMinutes = 24 * 60
)

type Profile struct {
	TimeZone                string `json:"time_zone"`
	TimeZoneConfirmed       bool   `json:"time_zone_confirmed"`
	WeeklyBudgetMinutes     int    `json:"weekly_budget_minutes"`
	AllocationUnitMinutes   int    `json:"allocation_unit_minutes"`
	PreferredSessionMinutes int    `json:"preferred_session_minutes"`
	MinimumSessionMinutes   int    `json:"minimum_session_minutes"`
}

type ProfileChange struct {
	TimeZone                httpx.Optional[string] `json:"time_zone"`
	WeeklyBudgetMinutes     httpx.Optional[int]    `json:"weekly_budget_minutes"`
	AllocationUnitMinutes   httpx.Optional[int]    `json:"allocation_unit_minutes"`
	PreferredSessionMinutes httpx.Optional[int]    `json:"preferred_session_minutes"`
	MinimumSessionMinutes   httpx.Optional[int]    `json:"minimum_session_minutes"`
}

type Mode string

const (
	Active       Mode = "active"
	Paused       Mode = "paused"
	ExposureOnly Mode = "exposure_only"
	Native       Mode = "native"
)

type Participation struct {
	Language             language.Language `json:"language"`
	Mode                 Mode              `json:"mode"`
	PriorityRank         *int              `json:"priority_rank"`
	MinWeeklyMinutes     int               `json:"min_weekly_minutes"`
	TargetWeeklyMinutes  *int              `json:"target_weekly_minutes"`
	MaxWeeklyMinutes     *int              `json:"max_weekly_minutes"`
	ProficiencyFramework *string           `json:"proficiency_framework"`
	ProficiencyVersion   *string           `json:"proficiency_version"`
	ProficiencyLevel     *string           `json:"proficiency_level"`
	LearningPathID       *string           `json:"learning_path_id"`
}

type NewParticipation struct {
	LanguageCode         string  `json:"language_code"`
	Mode                 Mode    `json:"mode"`
	PriorityRank         *int    `json:"priority_rank"`
	MinWeeklyMinutes     int     `json:"min_weekly_minutes"`
	TargetWeeklyMinutes  *int    `json:"target_weekly_minutes"`
	MaxWeeklyMinutes     *int    `json:"max_weekly_minutes"`
	ProficiencyFramework *string `json:"proficiency_framework"`
	ProficiencyVersion   *string `json:"proficiency_version"`
	ProficiencyLevel     *string `json:"proficiency_level"`
}

type ParticipationChange struct {
	Mode                 httpx.Optional[Mode]   `json:"mode"`
	PriorityRank         httpx.Optional[int]    `json:"priority_rank"`
	MinWeeklyMinutes     httpx.Optional[int]    `json:"min_weekly_minutes"`
	TargetWeeklyMinutes  httpx.Optional[int]    `json:"target_weekly_minutes"`
	MaxWeeklyMinutes     httpx.Optional[int]    `json:"max_weekly_minutes"`
	ProficiencyFramework httpx.Optional[string] `json:"proficiency_framework"`
	ProficiencyVersion   httpx.Optional[string] `json:"proficiency_version"`
	ProficiencyLevel     httpx.Optional[string] `json:"proficiency_level"`
	LearningPathID       httpx.Optional[string] `json:"learning_path_id"`
}

type LimitError struct {
	ActiveCount    int `json:"active_count"`
	MaximumAllowed int `json:"maximum_allowed"`
}

func (l LimitError) Error() string { return "active language limit reached" }

var (
	ErrNotFound     = errors.New("participation not found")
	ErrAlreadyAdded = errors.New("language already added")
)

func (c ProfileChange) apply(p Profile) (Profile, error) {
	var errs []httpx.FieldError
	if !c.TimeZone.Set && !c.WeeklyBudgetMinutes.Set && !c.AllocationUnitMinutes.Set && !c.PreferredSessionMinutes.Set && !c.MinimumSessionMinutes.Set {
		return Profile{}, httpx.Invalid(httpx.NewFieldError("body", "Provide at least one field."))
	}
	if c.TimeZone.Set {
		if c.TimeZone.Value == nil || !validTimeZone(*c.TimeZone.Value) {
			errs = append(errs, httpx.NewFieldError("time_zone", "Must be an IANA time zone name."))
		} else {
			p.TimeZone = *c.TimeZone.Value
			p.TimeZoneConfirmed = true
		}
	}
	setMinutes := func(field string, o httpx.Optional[int], min, max int, dst *int) {
		if !o.Set {
			return
		}
		if o.Value == nil || *o.Value < min || *o.Value > max {
			errs = append(errs, httpx.NewFieldError(field, fmt.Sprintf("Must be an integer from %d to %d.", min, max)))
			return
		}
		*dst = *o.Value
	}
	setMinutes("weekly_budget_minutes", c.WeeklyBudgetMinutes, 0, maxWeeklyMinutes, &p.WeeklyBudgetMinutes)
	setMinutes("allocation_unit_minutes", c.AllocationUnitMinutes, 1, maxSessionMinutes, &p.AllocationUnitMinutes)
	setMinutes("preferred_session_minutes", c.PreferredSessionMinutes, 1, maxSessionMinutes, &p.PreferredSessionMinutes)
	setMinutes("minimum_session_minutes", c.MinimumSessionMinutes, 1, maxSessionMinutes, &p.MinimumSessionMinutes)
	if len(errs) == 0 && p.MinimumSessionMinutes > p.PreferredSessionMinutes {
		errs = append(errs, httpx.NewFieldError("minimum_session_minutes", "Must not exceed preferred_session_minutes."))
	}
	if len(errs) > 0 {
		return Profile{}, httpx.Invalid(errs...)
	}
	return p, nil
}

func validTimeZone(name string) bool {
	if name == "" || name == "Local" {
		return false
	}
	_, err := time.LoadLocation(name)
	return err == nil
}

func (n NewParticipation) participation(activeCount int) (Participation, error) {
	p := Participation{
		Language: language.Language{Code: n.LanguageCode}, Mode: n.Mode, MinWeeklyMinutes: n.MinWeeklyMinutes,
		TargetWeeklyMinutes: n.TargetWeeklyMinutes, MaxWeeklyMinutes: n.MaxWeeklyMinutes,
		ProficiencyFramework: n.ProficiencyFramework, ProficiencyVersion: n.ProficiencyVersion, ProficiencyLevel: n.ProficiencyLevel,
	}
	var errs []httpx.FieldError
	if !n.Mode.valid() {
		errs = append(errs, httpx.NewFieldError("mode", "Must be active, paused, exposure_only or native."))
	} else if n.Mode == Active {
		p.PriorityRank = new(activeCount + 1)
		if n.PriorityRank != nil {
			if *n.PriorityRank < 1 || *n.PriorityRank > activeCount+1 {
				errs = append(errs, rankError(activeCount))
			}
			p.PriorityRank = n.PriorityRank
		}
	} else if n.PriorityRank != nil {
		errs = append(errs, httpx.NewFieldError("priority_rank", "Only an active language has a rank."))
	}
	if errs = append(errs, p.minutesErrors()...); len(errs) > 0 {
		return Participation{}, httpx.Invalid(errs...)
	}
	return p, nil
}

func (c ParticipationChange) apply(p Participation, activeOthers int) (Participation, error) {
	if !c.Mode.Set && !c.PriorityRank.Set && !c.MinWeeklyMinutes.Set && !c.TargetWeeklyMinutes.Set && !c.MaxWeeklyMinutes.Set &&
		!c.ProficiencyFramework.Set && !c.ProficiencyVersion.Set && !c.ProficiencyLevel.Set && !c.LearningPathID.Set {
		return Participation{}, httpx.Invalid(httpx.NewFieldError("body", "Provide at least one field."))
	}
	var errs []httpx.FieldError
	wasActive := p.Mode == Active
	if c.Mode.Set {
		if c.Mode.Value == nil || !c.Mode.Value.valid() {
			errs = append(errs, httpx.NewFieldError("mode", "Must be active, paused, exposure_only or native."))
		} else {
			p.Mode = *c.Mode.Value
		}
	}
	switch {
	case p.Mode != Active:
		if c.PriorityRank.Value != nil {
			errs = append(errs, httpx.NewFieldError("priority_rank", "Only an active language has a rank."))
		}
		p.PriorityRank = nil
	case c.PriorityRank.Set:
		if c.PriorityRank.Value == nil || *c.PriorityRank.Value < 1 || *c.PriorityRank.Value > activeOthers+1 {
			errs = append(errs, rankError(activeOthers))
		}
		p.PriorityRank = c.PriorityRank.Value
	case !wasActive:
		p.PriorityRank = new(activeOthers + 1)
	}
	if c.MinWeeklyMinutes.Set {
		if c.MinWeeklyMinutes.Value == nil {
			errs = append(errs, httpx.NewFieldError("min_weekly_minutes", "Must be an integer of at least 0."))
		} else {
			p.MinWeeklyMinutes = *c.MinWeeklyMinutes.Value
		}
	}
	if c.TargetWeeklyMinutes.Set {
		p.TargetWeeklyMinutes = c.TargetWeeklyMinutes.Value
	}
	if c.MaxWeeklyMinutes.Set {
		p.MaxWeeklyMinutes = c.MaxWeeklyMinutes.Value
	}
	if c.ProficiencyFramework.Set {
		p.ProficiencyFramework = c.ProficiencyFramework.Value
	}
	if c.ProficiencyVersion.Set {
		p.ProficiencyVersion = c.ProficiencyVersion.Value
	}
	if c.ProficiencyLevel.Set {
		p.ProficiencyLevel = c.ProficiencyLevel.Value
	}
	if c.LearningPathID.Set {
		if c.LearningPathID.Value != nil && !httpx.IsUUID(*c.LearningPathID.Value) {
			errs = append(errs, httpx.NewFieldError("learning_path_id", "Must be a learning path ID or null."))
		}
		p.LearningPathID = c.LearningPathID.Value
	}
	if len(errs) == 0 {
		errs = p.minutesErrors()
	}
	if len(errs) > 0 {
		return Participation{}, httpx.Invalid(errs...)
	}
	return p, nil
}

func (m Mode) valid() bool { return m == Active || m == Paused || m == ExposureOnly || m == Native }

func rankError(activeOthers int) httpx.FieldError {
	return httpx.NewFieldError("priority_rank", fmt.Sprintf("Must be between 1 and %d.", activeOthers+1))
}

func (p Participation) minutesErrors() []httpx.FieldError {
	var errs []httpx.FieldError
	if p.MinWeeklyMinutes < 0 || p.MinWeeklyMinutes > maxWeeklyMinutes {
		errs = append(errs, httpx.NewFieldError("min_weekly_minutes", fmt.Sprintf("Must be an integer from 0 to %d.", maxWeeklyMinutes)))
	}
	if p.TargetWeeklyMinutes != nil && (*p.TargetWeeklyMinutes < p.MinWeeklyMinutes || *p.TargetWeeklyMinutes > maxWeeklyMinutes) {
		errs = append(errs, httpx.NewFieldError("target_weekly_minutes", fmt.Sprintf("Must be at least min_weekly_minutes and at most %d.", maxWeeklyMinutes)))
	}
	if p.MaxWeeklyMinutes != nil && (*p.MaxWeeklyMinutes < p.MinWeeklyMinutes || (p.TargetWeeklyMinutes != nil && *p.MaxWeeklyMinutes < *p.TargetWeeklyMinutes) || *p.MaxWeeklyMinutes > maxWeeklyMinutes) {
		errs = append(errs, httpx.NewFieldError("max_weekly_minutes", fmt.Sprintf("Must be at least min_weekly_minutes and target_weekly_minutes, and at most %d.", maxWeeklyMinutes)))
	}
	return errs
}

func checkActivation(wasActive, becomesActive bool, activeOthers, maxActive int) error {
	if becomesActive && !wasActive && maxActive > 0 && activeOthers+1 > maxActive {
		return LimitError{ActiveCount: activeOthers, MaximumAllowed: maxActive}
	}
	return nil
}
