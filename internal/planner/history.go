package planner

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/yeremi777/language-prioritizer/internal/scoring"
)

func dateValue(s string) (scoring.Date, error) {
	day, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return scoring.Date{}, err
	}
	return scoring.NewDate(day.Year(), day.Month(), day.Day()), nil
}
func loadHistory(ctx context.Context, tx pgx.Tx, learnerID string, weekStart, planningDate scoring.Date, codes []string) (scoring.Snapshot, error) {
	snap := scoring.Snapshot{Languages: map[string]scoring.LanguageHistory{}}
	for _, code := range codes {
		snap.Languages[code] = scoring.LanguageHistory{}
	}
	rows, err := tx.Query(ctx, "SELECT language_code,MAX(study_date)::text FROM actual_study_sessions WHERE learner_id=$1 GROUP BY language_code", learnerID)
	if err != nil {
		return snap, err
	}
	for rows.Next() {
		var code, date string
		if err = rows.Scan(&code, &date); err != nil {
			break
		}
		if h, ok := snap.Languages[code]; ok {
			d, e := dateValue(date)
			if e != nil {
				err = e
				break
			}
			h.LastStudied = &d
			snap.Languages[code] = h
		}
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return snap, err
	}
	earliest := weekStart.AddDays(-28)
	rows, err = tx.Query(ctx, "SELECT language_code,study_date::text,minutes FROM actual_study_sessions WHERE learner_id=$1 AND study_date >= $2 AND study_date < $3", learnerID, earliest.String(), planningDate.AddDays(1).String())
	if err != nil {
		return snap, err
	}
	for rows.Next() {
		var code, date string
		var minutes int
		if err = rows.Scan(&code, &date, &minutes); err != nil {
			break
		}
		d, e := dateValue(date)
		if e != nil {
			err = e
			break
		}
		record, e := scoring.LoggedStudySession(code, d, minutes)
		if e != nil {
			err = e
			break
		}
		snap.StudySessions = append(snap.StudySessions, record)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return snap, err
	}
	var trackingStart *time.Time
	if err = tx.QueryRow(ctx, "SELECT study_tracking_started_on FROM learners WHERE id=$1", learnerID).Scan(&trackingStart); err != nil {
		return snap, err
	}
	if trackingStart == nil {
		return snap, nil
	}
	rows, err = tx.Query(ctx, `SELECT week_start::text,result FROM plans WHERE learner_id=$1 AND status='published' AND week_start >= $2 AND week_start < $3 ORDER BY week_start`, learnerID, earliest.String(), weekStart.String())
	if err != nil {
		return snap, err
	}
	for rows.Next() {
		var weekText string
		var raw []byte
		if err = rows.Scan(&weekText, &raw); err != nil {
			break
		}
		d, e := dateValue(weekText)
		if e != nil {
			err = e
			break
		}
		var doc planDocument
		if e = json.Unmarshal(raw, &doc); e != nil {
			err = e
			break
		}
		trackingDate := scoring.NewDate(trackingStart.Year(), trackingStart.Month(), trackingStart.Day())
		if d.AddDays(7).DaysUntil(planningDate) < 0 || d.AddDays(7).DaysUntil(trackingDate) >= 0 {
			continue
		}
		for _, code := range codes {
			h := snap.Languages[code]
			week := scoring.Week{Start: d, Covered: true, ScheduleRecorded: true}
			for _, target := range doc.Schedule.DailyTargets {
				if target.LanguageCode == code {
					week.DailyTargets = append(week.DailyTargets, scoring.DailyTarget{Date: target.Date, Minutes: target.Minutes})
				}
			}
			h.Weeks = append(h.Weeks, week)
			snap.Languages[code] = h
		}
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	return snap, err
}
