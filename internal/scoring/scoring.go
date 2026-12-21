package scoring

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

var (
	ErrInvalidPolicy   = errors.New("invalid scoring policy")
	ErrInvalidInput    = errors.New("invalid scoring input")
	ErrInvalidRanks    = errors.New("invalid active ranks")
	ErrInvalidSnapshot = errors.New("invalid history snapshot")
)

type Signal string

// Reason is the stable machine-readable code for how a signal was observed.
type Reason string

const (
	ReasonStrategicRanked       Reason = "strategic_priority.ranked"
	ReasonStrategicSingleActive Reason = "strategic_priority.single_active_language"

	ReasonDeficitDailyTargets   Reason = "target_deficit.daily_targets"
	ReasonDeficitWeeklyFallback Reason = "target_deficit.weekly_fallback"
	ReasonDeficitMixedTargets   Reason = "target_deficit.mixed_targets"
	ReasonDeficitNoUsableWeeks  Reason = "target_deficit.no_usable_weeks"

	ReasonUrgencyOpenMilestone   Reason = "milestone_urgency.open_milestone"
	ReasonUrgencyNoOpenMilestone Reason = "milestone_urgency.no_open_milestone"
	ReasonUrgencyUnavailable     Reason = "milestone_urgency.unavailable"

	ReasonSkillGapCompared     Reason = "skill_gap.compared"
	ReasonSkillGapNoComparable Reason = "skill_gap.no_comparable_observation"

	ReasonNeglectDaysSinceStudy  Reason = "neglect.days_since_study"
	ReasonNeglectNoKnownPractice Reason = "neglect.no_known_practice"
)

const (
	StrategicPriority Signal = "strategic_priority"
	TargetDeficit     Signal = "target_deficit"
	MilestoneUrgency  Signal = "milestone_urgency"
	SkillGap          Signal = "skill_gap"
	Neglect           Signal = "neglect"
)

var signalLabels = map[Signal]string{
	StrategicPriority: "Strategic priority",
	TargetDeficit:     "Target deficit",
	MilestoneUrgency:  "Milestone urgency",
	SkillGap:          "Skill gap",
	Neglect:           "Neglect",
}

// Participation is an active language with its saved priority rank.
type Participation struct {
	LanguageCode string
	Rank         int
}

type Input struct {
	Participations []Participation
	PlanningDate   Date
	WeekStart      Date
	Location       *time.Location
	Snapshot       Snapshot
	Policy         Policy
}

// Snapshot is the learner history consumed by scoring.
type Snapshot struct {
	StudySessions []ActualStudySession
	Languages     map[string]LanguageHistory
}

type LanguageHistory struct {
	Weeks []Week
	// LastStudied is the latest positive-duration study date across all history, nil when unknown.
	LastStudied     *Date
	MilestonesKnown bool
	Milestones      []Milestone
	Skills          []SkillTarget
}

type Milestone struct {
	Open            bool
	Due             *Date
	ExplicitUrgency *float64
}

// SkillTarget is a targeted skill with its latest comparable observation, nil when none exists.
type SkillTarget struct {
	Skill    string
	Target   float64
	Observed *float64
}

// Week is one completed planning week with the targets that were effective for it.
type Week struct {
	Start               Date
	Covered             bool
	ScheduleRecorded    bool
	DailyTargets        []DailyTarget
	WeeklyTargetMinutes int
}

type DailyTarget struct {
	Date    Date
	Minutes int
}

type SignalResult struct {
	Signal          Signal   `json:"signal"`
	Observed        *float64 `json:"observed"`
	EffectiveWeight float64  `json:"effective_weight"`
	Contribution    float64  `json:"contribution"`
	Reason          Reason   `json:"reason"`
}

type Result struct {
	LanguageCode     string         `json:"language_code"`
	Rank             int            `json:"rank"`
	Score            float64        `json:"score"`
	AlgorithmVersion string         `json:"algorithm_version"`
	PolicyVersion    string         `json:"policy_version"`
	Signals          []SignalResult `json:"signals"`
	Explanation      string         `json:"explanation"`
}

type observation struct {
	value  *float64
	reason Reason
	note   string
}

func Score(in Input) ([]Result, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	ordered := slices.Clone(in.Participations)
	slices.SortFunc(ordered, func(a, b Participation) int { return cmp.Compare(a.Rank, b.Rank) })
	weights := in.Policy.Weights.normalized()
	ledger, err := NewLedger(in.Location, in.Snapshot.StudySessions)
	if err != nil {
		return nil, err
	}
	results := make([]Result, 0, len(ordered))
	for _, p := range ordered {
		obs := [...]observation{
			strategicPriority(p.Rank, len(ordered)),
			in.targetDeficit(ledger, p.LanguageCode),
			in.milestoneUrgency(p.LanguageCode),
			in.skillGap(p.LanguageCode),
			in.neglect(p.LanguageCode),
		}
		results = append(results, in.result(p, len(ordered), weights, obs[:]))
	}
	return results, nil
}

func (in Input) result(p Participation, n int, w Weights, obs []observation) Result {
	signals := []Signal{StrategicPriority, TargetDeficit, MilestoneUrgency, SkillGap, Neglect}
	weights := []float64{w.StrategicPriority, w.TargetDeficit, w.MilestoneUrgency, w.SkillGap, w.Neglect}
	r := Result{LanguageCode: p.LanguageCode, Rank: p.Rank, AlgorithmVersion: AlgorithmVersion, PolicyVersion: in.Policy.Version}
	var sentences []string
	for i, o := range obs {
		used, observed := neutral, "unknown, 0.5 used"
		if o.value != nil {
			used = *o.value
			observed = fmt.Sprintf("%.2f", used)
		}
		contribution := weights[i] * used
		r.Score += contribution
		r.Signals = append(r.Signals, SignalResult{Signal: signals[i], Observed: o.value, EffectiveWeight: weights[i], Contribution: contribution, Reason: o.reason})
		sentences = append(sentences, fmt.Sprintf("%s %s at weight %.2f: %s.", signalLabels[signals[i]], observed, weights[i], o.note))
	}
	r.Explanation = fmt.Sprintf("Rank %d of %d, score %.3f (algorithm %s, policy %s). %s", p.Rank, n, r.Score, r.AlgorithmVersion, r.PolicyVersion, strings.Join(sentences, " "))
	return r
}

func (in Input) validate() error {
	if err := in.Policy.validate(); err != nil {
		return err
	}
	if in.PlanningDate.IsZero() || in.WeekStart.IsZero() {
		return fmt.Errorf("%w: planning date and week start are required", ErrInvalidInput)
	}
	seen := make(map[string]bool, len(in.Participations))
	ranks := make([]bool, len(in.Participations)+1)
	for _, p := range in.Participations {
		if p.LanguageCode == "" {
			return fmt.Errorf("%w: language code is empty", ErrInvalidInput)
		}
		if seen[p.LanguageCode] {
			return fmt.Errorf("%w: language %q appears twice", ErrInvalidRanks, p.LanguageCode)
		}
		seen[p.LanguageCode] = true
		if p.Rank < 1 || p.Rank > len(in.Participations) || ranks[p.Rank] {
			return fmt.Errorf("%w: ranks must be 1 to %d without repeats", ErrInvalidRanks, len(in.Participations))
		}
		ranks[p.Rank] = true
	}
	return in.Snapshot.validate(in)
}

func (s Snapshot) validate(in Input) error {
	codes := make([]string, 0, len(in.Participations))
	for _, p := range in.Participations {
		codes = append(codes, p.LanguageCode)
	}
	slices.Sort(codes)
	for _, code := range codes {
		h := s.Languages[code]
		starts := make(map[Date]bool, len(h.Weeks))
		if err := h.validate(in.PlanningDate); err != nil {
			return fmt.Errorf("%s: %w", code, err)
		}
		for _, w := range h.Weeks {
			if w.Start.IsZero() || starts[w.Start] {
				return fmt.Errorf("%w: %s has a missing or repeated week start", ErrInvalidSnapshot, code)
			}
			if in.WeekStart.DaysUntil(w.Start)%7 != 0 {
				return fmt.Errorf("%w: %s week %s does not align with the planning week starting %s", ErrInvalidSnapshot, code, w.Start, in.WeekStart)
			}
			starts[w.Start] = true
			if err := w.validate(); err != nil {
				return fmt.Errorf("%s week %s: %w", code, w.Start, err)
			}
		}
	}
	return nil
}

func (w Week) validate() error {
	if w.WeeklyTargetMinutes < 0 {
		return fmt.Errorf("%w: weekly target is negative", ErrInvalidSnapshot)
	}
	if len(w.DailyTargets) > 0 && !w.ScheduleRecorded {
		return fmt.Errorf("%w: daily targets need a recorded schedule", ErrInvalidSnapshot)
	}
	dates := make(map[Date]bool, len(w.DailyTargets))
	for _, t := range w.DailyTargets {
		if t.Minutes < 0 || dates[t.Date] || t.Date.DaysUntil(w.Start) > 0 || w.Start.DaysUntil(t.Date) > 6 {
			return fmt.Errorf("%w: daily target on %s is negative, repeated or outside the week", ErrInvalidSnapshot, t.Date)
		}
		dates[t.Date] = true
	}
	return nil
}

func (h LanguageHistory) validate(planningDate Date) error {
	if h.LastStudied != nil && (h.LastStudied.IsZero() || planningDate.DaysUntil(*h.LastStudied) > 0) {
		return fmt.Errorf("%w: last studied date is unset or after the planning date", ErrInvalidSnapshot)
	}
	for _, m := range h.Milestones {
		if m.ExplicitUrgency != nil && !inUnitRange(*m.ExplicitUrgency) {
			return fmt.Errorf("%w: explicit urgency must be a finite number from 0 to 1", ErrInvalidSnapshot)
		}
		if m.Due != nil && m.Due.IsZero() {
			return fmt.Errorf("%w: milestone due date is unset", ErrInvalidSnapshot)
		}
	}
	skills := make(map[string]bool, len(h.Skills))
	for _, s := range h.Skills {
		if s.Skill == "" || skills[s.Skill] || !inUnitRange(s.Target) || (s.Observed != nil && !finite(*s.Observed)) {
			return fmt.Errorf("%w: skill %q is unnamed, repeated, outside 0 to 1 or not finite", ErrInvalidSnapshot, s.Skill)
		}
		skills[s.Skill] = true
	}
	return nil
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func inUnitRange(v float64) bool { return finite(v) && v >= 0 && v <= 1 }
