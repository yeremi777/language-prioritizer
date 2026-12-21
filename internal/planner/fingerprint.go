package planner

import (
	"context"
	"github.com/jackc/pgx/v5"
)

func sourceFingerprint(ctx context.Context, tx pgx.Tx, learnerID, week string) (string, error) {
	const query = `SELECT md5(jsonb_build_object(
  'profile',(SELECT jsonb_build_array(time_zone,time_zone_confirmed,weekly_budget_minutes,allocation_unit_minutes,minimum_session_minutes,preferred_session_minutes,study_tracking_started_on) FROM learners WHERE id=$1),
  'languages',(SELECT COALESCE(jsonb_agg(jsonb_build_array(language_code,mode,priority_rank,min_weekly_minutes,target_weekly_minutes,max_weekly_minutes,learning_path_id) ORDER BY language_code),'[]'::jsonb) FROM learner_languages WHERE learner_id=$1),
  'paths',(SELECT COALESCE(jsonb_agg(jsonb_build_array(id,language_code,archived) ORDER BY id),'[]'::jsonb) FROM learning_paths WHERE learner_id=$1),
  'nodes',(SELECT COALESCE(jsonb_agg(jsonb_build_array(n.id,n.path_id,n.parent_id,n.node_type,n.position,n.optional,n.repeatable,n.archived,n.completed_at,n.created_at) ORDER BY n.id),'[]'::jsonb) FROM learning_nodes n JOIN learning_paths p ON p.id=n.path_id WHERE p.learner_id=$1),
  'prerequisites',(SELECT COALESCE(jsonb_agg(jsonb_build_array(q.node_id,q.prerequisite_id) ORDER BY q.node_id,q.prerequisite_id),'[]'::jsonb) FROM learning_node_prerequisites q JOIN learning_paths p ON p.id=q.path_id WHERE p.learner_id=$1),
  'availability',(SELECT jsonb_build_array(time_zone,windows) FROM weekly_availability WHERE learner_id=$1 AND week_start=$2),
  'study',(SELECT COALESCE(jsonb_agg(jsonb_build_array(id,language_code,study_date,minutes) ORDER BY id),'[]'::jsonb) FROM actual_study_sessions WHERE learner_id=$1),
  'history_plans',(SELECT COALESCE(jsonb_agg(jsonb_build_array(id,week_start,result->'schedule'->'daily_targets') ORDER BY week_start,id),'[]'::jsonb) FROM plans WHERE learner_id=$1 AND week_start < $2 AND status='published'),
  'current_plan',(SELECT id FROM plans WHERE learner_id=$1 AND week_start=$2 AND status='published')
 )::text)`
	var hash string
	err := tx.QueryRow(ctx, query, learnerID, week).Scan(&hash)
	return hash, err
}
