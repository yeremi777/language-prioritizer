package scoring

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
)

const neutral = 0.5

func strategicPriority(rank, n int) observation {
	if n == 1 {
		return observation{value: new(1.0), reason: ReasonStrategicSingleActive, note: "rank 1 of 1"}
	}
	return observation{value: new(float64(n-rank) / float64(n-1)), reason: ReasonStrategicRanked, note: fmt.Sprintf("rank %d of %d", rank, n)}
}

func (in Input) targetDeficit(ledger Ledger, code string) observation {
	weeks := make(map[Date]Week)
	for _, w := range in.Snapshot.Languages[code].Weeks {
		weeks[w.Start] = w
	}
	var sum float64
	var daily, weekly, noHistory, noTarget int
	for i := 1; i <= in.Policy.LookbackWeeks; i++ {
		w, ok := weeks[in.WeekStart.AddDays(-7*i)]
		if !ok || !w.Covered {
			noHistory++
			continue
		}
		shortfall, ok := w.shortfall(ledger, code)
		if !ok {
			noTarget++
			continue
		}
		sum += shortfall
		if w.ScheduleRecorded {
			daily++
		} else {
			weekly++
		}
	}
	window := fmt.Sprintf("from %s to %s", in.WeekStart.AddDays(-7*in.Policy.LookbackWeeks), in.WeekStart.AddDays(-1))
	skipped := skippedWeeks(noHistory, noTarget)
	usable := daily + weekly
	if usable == 0 {
		return observation{reason: ReasonDeficitNoUsableWeeks, note: "no usable week " + window + skipped}
	}
	reason, basis := ReasonDeficitDailyTargets, "daily targets"
	switch {
	case daily == 0:
		reason, basis = ReasonDeficitWeeklyFallback, "weekly targets"
	case weekly > 0:
		reason, basis = ReasonDeficitMixedTargets, "daily and weekly targets"
	}
	return observation{
		value:  new(clamp(sum / float64(usable))),
		reason: reason,
		note:   fmt.Sprintf("%d of %d weeks %s used, based on %s%s", usable, in.Policy.LookbackWeeks, window, basis, skipped),
	}
}

func skippedWeeks(noHistory, noTarget int) string {
	var parts []string
	if noHistory > 0 {
		parts = append(parts, count(noHistory, "week")+" without full history coverage")
	}
	if noTarget > 0 {
		parts = append(parts, count(noTarget, "week")+" with a missing or zero target")
	}
	if len(parts) == 0 {
		return ""
	}
	return "; skipped " + strings.Join(parts, " and ")
}

func withoutObservation(missing int) string {
	if missing == 0 {
		return ""
	}
	return ", " + count(missing, "skill") + " without a comparable observation"
}

func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// shortfall is the unmet share of the week's targets, false when the week sets no obligation.
func (w Week) shortfall(ledger Ledger, code string) (float64, bool) {
	if w.ScheduleRecorded {
		var total, unmet time.Duration
		for _, t := range w.DailyTargets {
			target := time.Duration(t.Minutes) * time.Minute
			total += target
			unmet += max(0, target-ledger.actual(code, t.Date))
		}
		if total == 0 {
			return 0, false
		}
		return float64(unmet) / float64(total), true
	}
	if w.WeeklyTargetMinutes <= 0 {
		return 0, false
	}
	target := time.Duration(w.WeeklyTargetMinutes) * time.Minute
	return float64(max(0, target-ledger.week(code, w.Start))) / float64(target), true
}

func clamp(v float64) float64 { return min(1, max(0, v)) }

func (in Input) milestoneUrgency(code string) observation {
	h := in.Snapshot.Languages[code]
	if !h.MilestonesKnown {
		return observation{reason: ReasonUrgencyUnavailable, note: "milestone data unavailable"}
	}
	urgency, qualifying := 0.0, 0
	for _, m := range h.Milestones {
		if !m.Open {
			continue
		}
		var best float64
		var has bool
		if m.ExplicitUrgency != nil {
			best, has = *m.ExplicitUrgency, true
		}
		if m.Due != nil {
			days := in.PlanningDate.DaysUntil(*m.Due)
			best, has = max(best, clamp(1-float64(days)/float64(in.Policy.HorizonDays))), true
		}
		if has {
			urgency = max(urgency, best)
			qualifying++
		}
	}
	if qualifying == 0 {
		return observation{value: new(0.0), reason: ReasonUrgencyNoOpenMilestone, note: "no open milestone with a due date or urgency"}
	}
	return observation{value: new(urgency), reason: ReasonUrgencyOpenMilestone, note: fmt.Sprintf("%s considered, horizon %s", count(qualifying, "open milestone"), count(in.Policy.HorizonDays, "day"))}
}

func (in Input) skillGap(code string) observation {
	skills := slices.Clone(in.Snapshot.Languages[code].Skills)
	slices.SortFunc(skills, func(a, b SkillTarget) int { return cmp.Compare(a.Skill, b.Skill) })
	var sum float64
	var pairs, missing int
	for _, s := range skills {
		if s.Observed == nil {
			missing++
			continue
		}
		sum += max(0, s.Target-clamp(*s.Observed))
		pairs++
	}
	if pairs == 0 {
		if missing == 0 {
			return observation{reason: ReasonSkillGapNoComparable, note: "no targeted skills"}
		}
		return observation{reason: ReasonSkillGapNoComparable, note: "no comparable observation among " + count(missing, "targeted skill")}
	}
	return observation{
		value:  new(clamp(sum / float64(pairs))),
		reason: ReasonSkillGapCompared,
		note:   count(pairs, "skill") + " compared" + withoutObservation(missing),
	}
}

func (in Input) neglect(code string) observation {
	last := in.Snapshot.Languages[code].LastStudied
	if last == nil {
		return observation{reason: ReasonNeglectNoKnownPractice, note: "no known practice date"}
	}
	days := last.DaysUntil(in.PlanningDate)
	return observation{
		value:  new(clamp(float64(days) / float64(in.Policy.NeglectCapDays))),
		reason: ReasonNeglectDaysSinceStudy,
		note:   fmt.Sprintf("last studied %s ago, cap %s", count(days, "day"), count(in.Policy.NeglectCapDays, "day")),
	}
}
