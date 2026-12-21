package learner

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yeremi777/language-prioritizer/internal/httpx"
	"github.com/yeremi777/language-prioritizer/internal/language"
)

const participationColumns = `SELECT ll.language_code, l.name, l.variant, ll.mode, ll.priority_rank, ll.min_weekly_minutes,
	ll.target_weekly_minutes, ll.max_weekly_minutes, ll.proficiency_framework, ll.proficiency_version, ll.proficiency_level, ll.learning_path_id
	FROM learner_languages ll JOIN languages l ON l.code = ll.language_code`

type Repository struct{ pool *pgxpool.Pool }

func NewRepository(pool *pgxpool.Pool) Repository { return Repository{pool: pool} }

func (r Repository) Profile(ctx context.Context, learnerID string) (Profile, error) {
	return scanProfile(r.pool.QueryRow(ctx, "SELECT time_zone, time_zone_confirmed, weekly_budget_minutes, allocation_unit_minutes, preferred_session_minutes, minimum_session_minutes FROM learners WHERE id = $1", learnerID))
}

func (r Repository) UpdateProfile(ctx context.Context, learnerID string, change ProfileChange) (Profile, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Profile{}, err
	}
	defer tx.Rollback(ctx)
	current, err := scanProfile(tx.QueryRow(ctx, "SELECT time_zone, time_zone_confirmed, weekly_budget_minutes, allocation_unit_minutes, preferred_session_minutes, minimum_session_minutes FROM learners WHERE id = $1 FOR UPDATE", learnerID))
	if err != nil {
		return Profile{}, err
	}
	next, err := change.apply(current)
	if err != nil {
		return Profile{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE learners SET time_zone = $2, time_zone_confirmed = $3, weekly_budget_minutes = $4, allocation_unit_minutes = $5,
		preferred_session_minutes = $6, minimum_session_minutes = $7, updated_at = now() WHERE id = $1`,
		learnerID, next.TimeZone, next.TimeZoneConfirmed, next.WeeklyBudgetMinutes, next.AllocationUnitMinutes, next.PreferredSessionMinutes, next.MinimumSessionMinutes); err != nil {
		return Profile{}, err
	}
	return next, tx.Commit(ctx)
}

func (r Repository) Participations(ctx context.Context, learnerID string) ([]Participation, error) {
	rows, err := r.pool.Query(ctx, participationColumns+" WHERE ll.learner_id = $1 ORDER BY ll.mode <> 'active', ll.priority_rank, ll.language_code", learnerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Participation{}
	for rows.Next() {
		p, err := scanParticipation(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, p)
	}
	return items, rows.Err()
}

func (r Repository) AddParticipation(ctx context.Context, learnerID string, input NewParticipation, maxActive int) (Participation, error) {
	tx, activeCount, err := r.lockLearner(ctx, learnerID, "")
	if err != nil {
		return Participation{}, err
	}
	defer tx.Rollback(ctx)
	var lang language.Language
	err = tx.QueryRow(ctx, "SELECT code, name, variant FROM languages WHERE code = $1", input.LanguageCode).Scan(&lang.Code, &lang.Name, &lang.Variant)
	if errors.Is(err, pgx.ErrNoRows) {
		return Participation{}, httpx.Invalid(httpx.NewFieldError("language_code", "Must be a code from GET /api/v1/languages."))
	}
	if err != nil {
		return Participation{}, err
	}
	var exists bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM learner_languages WHERE learner_id = $1 AND language_code = $2)", learnerID, lang.Code).Scan(&exists); err != nil {
		return Participation{}, err
	}
	if exists {
		return Participation{}, ErrAlreadyAdded
	}
	p, err := input.participation(activeCount)
	if err != nil {
		return Participation{}, err
	}
	if err := checkActivation(false, p.Mode == Active, activeCount, maxActive); err != nil {
		return Participation{}, err
	}
	p.Language = lang
	if err := shiftRanks(ctx, tx, learnerID, lang.Code, nil, p.PriorityRank); err != nil {
		return Participation{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO learner_languages (learner_id, language_code, mode, priority_rank, min_weekly_minutes, target_weekly_minutes,
		max_weekly_minutes, proficiency_framework, proficiency_version, proficiency_level) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		learnerID, lang.Code, p.Mode, p.PriorityRank, p.MinWeeklyMinutes, p.TargetWeeklyMinutes, p.MaxWeeklyMinutes,
		p.ProficiencyFramework, p.ProficiencyVersion, p.ProficiencyLevel); err != nil {
		return Participation{}, err
	}
	return p, tx.Commit(ctx)
}

func (r Repository) UpdateParticipation(ctx context.Context, learnerID, code string, change ParticipationChange, maxActive int) (Participation, error) {
	tx, activeOthers, err := r.lockLearner(ctx, learnerID, code)
	if err != nil {
		return Participation{}, err
	}
	defer tx.Rollback(ctx)
	current, err := scanParticipation(tx.QueryRow(ctx, participationColumns+" WHERE ll.learner_id = $1 AND ll.language_code = $2", learnerID, code))
	if errors.Is(err, pgx.ErrNoRows) {
		return Participation{}, ErrNotFound
	}
	if err != nil {
		return Participation{}, err
	}
	next, err := change.apply(current, activeOthers)
	if err != nil {
		return Participation{}, err
	}
	if err := checkActivation(current.Mode == Active, next.Mode == Active, activeOthers, maxActive); err != nil {
		return Participation{}, err
	}
	if err := shiftRanks(ctx, tx, learnerID, code, current.PriorityRank, next.PriorityRank); err != nil {
		return Participation{}, err
	}
	if change.LearningPathID.Value != nil {
		var selectable bool
		err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM learning_paths WHERE id = $1 AND learner_id = $2 AND language_code = $3 AND NOT archived)",
			*change.LearningPathID.Value, learnerID, code).Scan(&selectable)
		if err != nil {
			return Participation{}, err
		}
		if !selectable {
			return Participation{}, httpx.Invalid(httpx.NewFieldError("learning_path_id", "Must be an unarchived path of this learner for this language."))
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE learner_languages SET mode = $3, priority_rank = $4, min_weekly_minutes = $5, target_weekly_minutes = $6,
		max_weekly_minutes = $7, proficiency_framework = $8, proficiency_version = $9, proficiency_level = $10, learning_path_id = $11, updated_at = now()
		WHERE learner_id = $1 AND language_code = $2`,
		learnerID, code, next.Mode, next.PriorityRank, next.MinWeeklyMinutes, next.TargetWeeklyMinutes, next.MaxWeeklyMinutes,
		next.ProficiencyFramework, next.ProficiencyVersion, next.ProficiencyLevel, next.LearningPathID); err != nil {
		return Participation{}, err
	}
	return next, tx.Commit(ctx)
}

func (r Repository) lockLearner(ctx context.Context, learnerID, exceptCode string) (tx pgx.Tx, activeOthers int, err error) {
	tx, err = r.pool.Begin(ctx)
	if err != nil {
		return nil, 0, err
	}
	_, err = tx.Exec(ctx, "SET CONSTRAINTS learner_languages_unique_active_rank DEFERRED")
	if err == nil {
		_, err = tx.Exec(ctx, "SELECT 1 FROM learners WHERE id = $1 FOR UPDATE", learnerID)
	}
	if err == nil {
		err = tx.QueryRow(ctx, "SELECT COUNT(*) FROM learner_languages WHERE learner_id = $1 AND mode = 'active' AND language_code <> $2", learnerID, exceptCode).Scan(&activeOthers)
	}
	if err != nil {
		_ = tx.Rollback(ctx)
		return nil, 0, err
	}
	return tx, activeOthers, nil
}

func shiftRanks(ctx context.Context, tx pgx.Tx, learnerID, code string, from, to *int) error {
	if from != nil && to != nil && *from == *to {
		return nil
	}
	if from != nil {
		if _, err := tx.Exec(ctx, "UPDATE learner_languages SET priority_rank = priority_rank - 1, updated_at = now() WHERE learner_id = $1 AND language_code <> $2 AND priority_rank > $3", learnerID, code, *from); err != nil {
			return err
		}
	}
	if to != nil {
		if _, err := tx.Exec(ctx, "UPDATE learner_languages SET priority_rank = priority_rank + 1, updated_at = now() WHERE learner_id = $1 AND language_code <> $2 AND priority_rank >= $3", learnerID, code, *to); err != nil {
			return err
		}
	}
	return nil
}

func scanProfile(row pgx.Row) (Profile, error) {
	var p Profile
	err := row.Scan(&p.TimeZone, &p.TimeZoneConfirmed, &p.WeeklyBudgetMinutes, &p.AllocationUnitMinutes, &p.PreferredSessionMinutes, &p.MinimumSessionMinutes)
	return p, err
}

func scanParticipation(row pgx.Row) (Participation, error) {
	var p Participation
	err := row.Scan(&p.Language.Code, &p.Language.Name, &p.Language.Variant, &p.Mode, &p.PriorityRank, &p.MinWeeklyMinutes,
		&p.TargetWeeklyMinutes, &p.MaxWeeklyMinutes, &p.ProficiencyFramework, &p.ProficiencyVersion, &p.ProficiencyLevel, &p.LearningPathID)
	return p, err
}
