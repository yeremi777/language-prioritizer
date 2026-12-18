package allocation

import (
	"cmp"
	"math"
	"slices"

	"github.com/yeremi777/language-prioritizer/internal/scoring"
)

// entry is an active participation joined with its score.
type entry struct {
	Participation
	score float64
}

func invalid(field, code, message string) error {
	return &InputError{Field: field, LanguageCode: code, Message: message}
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// validate checks the raw inputs and returns the active entries in saved rank order.
func (in Input) validate() ([]entry, error) {
	if in.LearnerID == "" {
		return nil, invalid("learner_id", "", "is required")
	}
	if in.WeekStart.IsZero() {
		return nil, invalid("week_start", "", "is required")
	}
	if in.BudgetMinutes < 0 {
		return nil, invalid("weekly_budget_minutes", "", "must be nonnegative")
	}
	if in.UnitMinutes <= 0 {
		return nil, invalid("allocation_unit_minutes", "", "must be positive")
	}
	if in.Policy.Version == "" {
		return nil, invalid("policy.version", "", "is required")
	}
	var active []Participation
	for _, p := range in.Participations {
		if p.Active {
			active = append(active, p)
		}
	}
	for _, p := range active {
		if err := p.validateMinutes(); err != nil {
			return nil, err
		}
	}
	if err := validateIdentity(active); err != nil {
		return nil, err
	}
	scores, err := joinScores(active, in.Scores)
	if err != nil {
		return nil, err
	}
	entries := make([]entry, len(active))
	for i, p := range active {
		entries[i] = entry{Participation: p, score: scores[p.LanguageCode]}
	}
	slices.SortFunc(entries, func(a, b entry) int { return cmp.Compare(a.Rank, b.Rank) })
	return entries, nil
}

func (p Participation) validateMinutes() error {
	code := p.LanguageCode
	if p.MinMinutes < 0 {
		return invalid("min_weekly_minutes", code, "must be nonnegative")
	}
	if p.TargetMinutes != nil && *p.TargetMinutes < 0 {
		return invalid("target_weekly_minutes", code, "must be nonnegative")
	}
	if p.MaxMinutes != nil && *p.MaxMinutes < 0 {
		return invalid("max_weekly_minutes", code, "must be nonnegative")
	}
	if p.MaxMinutes != nil && p.MinMinutes > *p.MaxMinutes {
		return invalid("max_weekly_minutes", code, "must not be below min_weekly_minutes")
	}
	if p.TargetMinutes != nil && *p.TargetMinutes < p.MinMinutes {
		return invalid("target_weekly_minutes", code, "must not be below min_weekly_minutes")
	}
	if p.TargetMinutes != nil && p.MaxMinutes != nil && *p.TargetMinutes > *p.MaxMinutes {
		return invalid("target_weekly_minutes", code, "must not exceed max_weekly_minutes")
	}
	if m := p.PriorityModifier; m != nil && (!finite(*m) || *m < 0) {
		return invalid("priority_modifier", code, "must be finite and nonnegative")
	}
	return nil
}

func validateIdentity(active []Participation) error {
	seen := make(map[string]bool, len(active))
	ranks := make([]bool, len(active)+1)
	for _, p := range active {
		if p.LanguageCode == "" {
			return invalid("participations", "", "language code is empty")
		}
		if seen[p.LanguageCode] {
			return invalid("participations", p.LanguageCode, "language appears twice")
		}
		seen[p.LanguageCode] = true
		if p.Rank < 1 || p.Rank > len(active) || ranks[p.Rank] {
			return invalid("rank", p.LanguageCode, "ranks must be 1 to the active count without repeats")
		}
		ranks[p.Rank] = true
	}
	return nil
}

// joinScores matches one score per active language by code and returns it by code.
func joinScores(active []Participation, results []scoring.Result) (map[string]float64, error) {
	rank := make(map[string]int, len(active))
	for _, p := range active {
		rank[p.LanguageCode] = p.Rank
	}
	scores := make(map[string]float64, len(active))
	for _, r := range results {
		savedRank, ok := rank[r.LanguageCode]
		if !ok {
			return nil, invalid("scores", r.LanguageCode, "has no active participation")
		}
		if _, dup := scores[r.LanguageCode]; dup {
			return nil, invalid("scores", r.LanguageCode, "appears twice")
		}
		if !finite(r.Score) || r.Score < 0 || r.Score > 1 {
			return nil, invalid("score", r.LanguageCode, "must be a finite number from 0 to 1")
		}
		if r.Rank != savedRank {
			return nil, invalid("scores", r.LanguageCode, "rank does not match the saved rank")
		}
		scores[r.LanguageCode] = r.Score
	}
	for _, p := range active {
		if _, ok := scores[p.LanguageCode]; !ok {
			return nil, invalid("scores", p.LanguageCode, "is missing")
		}
	}
	return scores, nil
}
