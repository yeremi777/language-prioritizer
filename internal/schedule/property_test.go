package schedule

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"sort"
	"testing"
	"time"
)

const (
	dayMinutes  = 24 * 60
	weekMinutes = 7 * dayMinutes
)

var propertyCodes = []string{"ar-EG", "de-DE", "ja-JP", "nl-NL", "zh-CN"}

// randomInput builds a valid UTC snapshot whose windows lie on a minute grid.
func randomInput(rng *rand.Rand) Input {
	codes := slices.Clone(propertyCodes)
	rng.Shuffle(len(codes), func(i, j int) { codes[i], codes[j] = codes[j], codes[i] })
	rows := make([]row, 1+rng.IntN(4))
	for i := range rows {
		rows[i] = lang(codes[i], []int{0, 5, 10, 20, 35, 60, 95}[rng.IntN(7)]).scored([]float64{0.2, 0.5, 0.5, 0.8}[rng.IntN(4)])
		if rng.IntN(6) == 0 {
			rows[i] = rows[i].with()
		}
	}
	in := build(rows...)
	minimum := []int{1, 5, 10}[rng.IntN(3)]
	in.Preferences = Preferences{
		MinSessionMinutes: minimum, PreferredSessionMinutes: minimum + []int{0, 10, 30}[rng.IntN(3)],
		GapMinutes: []int{0, 0, 5, 10}[rng.IntN(4)], StudyWeekdays: map[string][]time.Weekday{},
	}
	if c := rng.IntN(5); c < 3 {
		in.Preferences.MaxSessionsPerDate = p(c)
	}
	for d := range 7 {
		if rng.IntN(5) == 0 {
			in.Preferences.RestWeekdays = append(in.Preferences.RestWeekdays, time.Weekday((int(time.Monday)+d)%7))
		}
	}
	for _, r := range rows {
		for d := range 7 {
			if rng.IntN(4) == 0 {
				in.Preferences.StudyWeekdays[r.code] = append(in.Preferences.StudyWeekdays[r.code], time.Weekday((int(time.Monday)+d)%7))
			}
		}
	}
	cursor := rng.IntN(600)
	for cursor < weekMinutes-1 {
		length := 1 + rng.IntN(90)
		end := min(cursor+length, weekMinutes)
		in.Availability = append(in.Availability, Window{Start: minuteInstant(cursor), End: minuteInstant(end)})
		cursor = end + rng.IntN(500)
		if rng.IntN(4) == 0 {
			cursor = end
		}
	}
	return in
}

func minuteInstant(m int) time.Time { return at(utc(), 0, "00:00").Add(time.Duration(m) * time.Minute) }

type refSession struct {
	language   string
	start, end int
}

// reference is a per-minute greedy scheduler that shares no code with the interval implementation.
func reference(in Input) (sessions []refSession, balance map[string]int, reasons map[string][]Reason) {
	open := make([]bool, weekMinutes)
	for _, w := range in.Availability {
		for m := int(w.Start.Sub(minuteInstant(0)) / time.Minute); m < int(w.End.Sub(minuteInstant(0))/time.Minute); m++ {
			open[m] = true
		}
	}
	type option struct {
		start, length, perLanguage int
		rest, study                bool
	}
	minimum, preferred, gap := in.Preferences.MinSessionMinutes, in.Preferences.PreferredSessionMinutes, in.Preferences.GapMinutes
	options := func(code string, remaining int, useCap bool, gap int) []option {
		blocked := make([]bool, weekMinutes)
		perDay := make([]int, 7)
		perLanguage := make([]int, 7)
		for _, s := range sessions {
			for m := max(0, s.start-gap); m < min(weekMinutes, s.end+gap); m++ {
				blocked[m] = true
			}
			perDay[s.start/dayMinutes]++
			if s.language == code {
				perLanguage[s.start/dayMinutes]++
			}
		}
		free := func(m int) bool { return open[m] && !blocked[m] }
		var out []option
		for m := range weekMinutes {
			if !free(m) || (m%dayMinutes != 0 && free(m-1)) {
				continue
			}
			day := m / dayMinutes
			if c := in.Preferences.MaxSessionsPerDate; useCap && c != nil && perDay[day] >= *c {
				continue
			}
			avail := 0
			for e := m; e < min(weekMinutes, (day+1)*dayMinutes) && free(e); e++ {
				avail++
			}
			length := min(remaining, preferred, avail)
			if rest := remaining - length; rest > 0 && rest < minimum {
				if remaining <= avail {
					length = remaining
				} else {
					length = remaining - minimum
				}
			}
			if length < minimum {
				continue
			}
			weekday := time.Weekday((int(time.Monday) + day) % 7)
			out = append(out, option{start: m, length: length, perLanguage: perLanguage[day],
				rest: slices.Contains(in.Preferences.RestWeekdays, weekday), study: slices.Contains(in.Preferences.StudyWeekdays[code], weekday)})
		}
		return out
	}
	better := func(a, b option) bool {
		switch {
		case a.rest != b.rest:
			return !a.rest
		case a.perLanguage != b.perLanguage:
			return a.perLanguage < b.perLanguage
		case a.study != b.study:
			return a.study
		}
		return a.start < b.start
	}
	order := slices.Clone(in.Allocation.Allocations)
	sort.SliceStable(order, func(i, j int) bool {
		if order[i].Score != order[j].Score {
			return order[i].Score > order[j].Score
		}
		return order[i].LanguageCode < order[j].LanguageCode
	})
	balance, reasons = map[string]int{}, map[string][]Reason{}
	for _, row := range order {
		code, remaining := row.LanguageCode, row.Minutes
		if len(in.Eligible[code]) == 0 {
			balance[code] = remaining
			if remaining > 0 {
				reasons[code] = []Reason{{ReasonNoEligibleActivity, remaining}}
			}
			continue
		}
		for remaining > 0 {
			opts := options(code, remaining, true, gap)
			if len(opts) == 0 {
				break
			}
			best := opts[0]
			for _, o := range opts[1:] {
				if better(o, best) {
					best = o
				}
			}
			sessions = append(sessions, refSession{code, best.start, best.start + best.length})
			remaining -= best.length
		}
		balance[code] = remaining
		if remaining == 0 {
			continue
		}
		c := in.Preferences.MaxSessionsPerDate
		switch {
		case remaining < minimum:
			reasons[code] = []Reason{{ReasonBelowMinimumSession, minimum}}
		default:
			capFits := c != nil && len(options(code, remaining, false, gap)) > 0
			gapFits := gap > 0 && len(options(code, remaining, true, 0)) > 0
			bothFit := c != nil && gap > 0 && len(options(code, remaining, false, 0)) > 0
			if capFits {
				reasons[code] = append(reasons[code], Reason{ReasonDailySessionLimit, *c})
			}
			if gapFits {
				reasons[code] = append(reasons[code], Reason{ReasonMinimumGap, gap})
			}
			if !capFits && !gapFits && bothFit {
				reasons[code] = []Reason{{ReasonDailySessionLimit, *c}, {ReasonMinimumGap, gap}}
			}
			if len(reasons[code]) == 0 {
				reasons[code] = []Reason{{ReasonInsufficientAvailability, remaining}}
			}
		}
	}
	sort.Slice(sessions, func(i, j int) bool { return sessions[i].start < sessions[j].start })
	return sessions, balance, reasons
}

func TestPlanMatchesTheMinuteReference(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 11))
	for i := range 300 {
		in := randomInput(rng)
		res := plan(t, in)
		checkInvariants(t, res)
		wantSessions, wantBalance, wantReasons := reference(in)
		var got []refSession
		for _, s := range res.PlannedSessions {
			got = append(got, refSession{s.LanguageCode, int(s.Start.Sub(minuteInstant(0)) / time.Minute), int(s.End.Sub(minuteInstant(0)) / time.Minute)})
		}
		if !slices.Equal(got, wantSessions) {
			t.Fatalf("case %d: sessions = %v, want %v\ninput: %+v", i, got, wantSessions, in.Preferences)
		}
		for _, l := range res.Languages {
			if l.UnscheduledMinutes != wantBalance[l.LanguageCode] {
				t.Fatalf("case %d: %s unscheduled = %d, want %d", i, l.LanguageCode, l.UnscheduledMinutes, wantBalance[l.LanguageCode])
			}
		}
		for _, w := range res.Warnings {
			if fmt.Sprint(w.Reasons) != fmt.Sprint(wantReasons[w.LanguageCode]) {
				t.Fatalf("case %d: %s reasons = %v, want %v", i, w.LanguageCode, w.Reasons, wantReasons[w.LanguageCode])
			}
		}
		assertConstraints(t, in, res)
	}
}

// assertConstraints checks containment, minimum length, daily caps, gaps and the allocation ceiling.
func assertConstraints(t *testing.T, in Input, res Result) {
	t.Helper()
	perDay := map[string]int{}
	for i, s := range res.PlannedSessions {
		if s.Minutes < in.Preferences.MinSessionMinutes {
			t.Fatalf("session %v is below the minimum", s)
		}
		if !containedInMerged(in.Availability, s) {
			t.Fatalf("session %v is outside the availability", s)
		}
		perDay[s.Date.String()]++
		if i > 0 && s.Start.Sub(res.PlannedSessions[i-1].End) < time.Duration(in.Preferences.GapMinutes)*time.Minute {
			t.Fatalf("sessions %d and %d are closer than the gap", i-1, i)
		}
	}
	if c := in.Preferences.MaxSessionsPerDate; c != nil {
		for date, n := range perDay {
			if n > *c {
				t.Fatalf("%s has %d sessions, cap %d", date, n, *c)
			}
		}
	}
	for _, l := range res.Languages {
		if l.ScheduledMinutes > l.AllocatedMinutes {
			t.Fatalf("%s schedules more than its allocation", l.LanguageCode)
		}
	}
}

// containedInMerged reports whether a session lies within the union of touching windows.
func containedInMerged(windows []Window, s PlannedSession) bool {
	sorted := slices.Clone(windows)
	slices.SortFunc(sorted, func(a, b Window) int { return a.Start.Compare(b.Start) })
	for i := 0; i < len(sorted); i++ {
		end := sorted[i].End
		for j := i + 1; j < len(sorted) && sorted[j].Start.Equal(end); j++ {
			end = sorted[j].End
		}
		if !s.Start.Before(sorted[i].Start) && !s.End.After(end) {
			return true
		}
	}
	return false
}

func TestPlanIgnoresInputOrder(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 5))
	for i := range 100 {
		in := randomInput(rng)
		want := plan(t, in)
		shuffled := in
		shuffled.Allocation.Allocations = slices.Clone(in.Allocation.Allocations)
		shuffled.Availability = slices.Clone(in.Availability)
		rng.Shuffle(len(shuffled.Allocation.Allocations), func(a, b int) {
			x := shuffled.Allocation.Allocations
			x[a], x[b] = x[b], x[a]
		})
		rng.Shuffle(len(shuffled.Availability), func(a, b int) {
			x := shuffled.Availability
			x[a], x[b] = x[b], x[a]
		})
		got := plan(t, shuffled)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("case %d: permuted input changed the result\n got %v\nwant %v", i, got, want)
		}
	}
}
