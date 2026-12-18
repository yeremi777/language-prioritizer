package schedule

import (
	"cmp"
	"slices"
	"sort"
	"time"
)

type placed struct {
	language   string
	day        int
	start, end int64
}

// candidate is a legal session start with its length and the facts that rank it.
type candidate struct {
	day         int
	start       int64
	minutes     int
	restDay     bool
	languageCnt int
	preferred   bool
}

// planner holds the sessions placed so far, ordered by start.
type planner struct {
	snap     snapshot
	prefs    Preferences
	sessions []placed
}

func weekdayOf(day int) time.Weekday { return time.Weekday((int(time.Monday) + day) % 7) }

// sessionLength is the length of the session starting where available minutes remain, or false when none fits.
func sessionLength(remaining, available, minimum, preferred int) (int, bool) {
	length := min(remaining, preferred, available)
	if tail := remaining - length; tail > 0 && tail < minimum {
		if remaining <= available {
			length = remaining
		} else {
			length = remaining - minimum
		}
	}
	return length, length >= minimum
}

// free is the available time left after removing every session and gap minutes on both sides of it.
func (s *planner) free(gap int64) []piece {
	var out []piece
	for _, p := range s.snap.pieces {
		cursor := p.start
		first := sort.Search(len(s.sessions), func(i int) bool { return s.sessions[i].end+gap > cursor })
		for _, x := range s.sessions[first:] {
			blockedStart, blockedEnd := x.start-gap, x.end+gap
			if blockedStart >= p.end {
				break
			}
			if blockedStart > cursor {
				out = append(out, piece{day: p.day, start: cursor, end: blockedStart})
			}
			cursor = max(cursor, blockedEnd)
		}
		if cursor < p.end {
			out = append(out, piece{day: p.day, start: cursor, end: p.end})
		}
	}
	return out
}

// counts is the number of sessions on each date, overall and for one language.
func (s *planner) counts(language string) (all, ofLanguage [daysInWeek]int) {
	for _, x := range s.sessions {
		all[x.day]++
		if x.language == language {
			ofLanguage[x.day]++
		}
	}
	return all, ofLanguage
}

// candidates is the list of free intervals that can hold a session of the language, under the daily cap only when useCap is set.
func (s *planner) candidates(language string, remaining int, useCap bool, gap int) []candidate {
	var out []candidate
	all, ofLanguage := s.counts(language)
	for _, f := range s.free(int64(gap)) {
		if useCap && s.prefs.MaxSessionsPerDate != nil && all[f.day] >= *s.prefs.MaxSessionsPerDate {
			continue
		}
		length, ok := sessionLength(remaining, int(f.end-f.start), s.prefs.MinSessionMinutes, s.prefs.PreferredSessionMinutes)
		if !ok {
			continue
		}
		weekday := weekdayOf(f.day)
		out = append(out, candidate{
			day: f.day, start: f.start, minutes: length,
			restDay: s.snap.rest[weekday], languageCnt: ofLanguage[f.day], preferred: s.snap.study[language][weekday],
		})
	}
	return out
}

func compareCandidates(a, b candidate) int {
	return cmp.Or(
		boolCompare(a.restDay, b.restDay),
		cmp.Compare(a.languageCnt, b.languageCnt),
		boolCompare(b.preferred, a.preferred),
		cmp.Compare(a.start, b.start),
	)
}

func boolCompare(a, b bool) int {
	switch {
	case a == b:
		return 0
	case b:
		return -1
	default:
		return 1
	}
}

// place is the placement of one language: sessions are added until its allocation is spent or none fits, returning the unscheduled balance.
func (s *planner) place(language string, allocated int) int {
	remaining := allocated
	for remaining > 0 {
		cands := s.candidates(language, remaining, true, s.prefs.GapMinutes)
		if len(cands) == 0 {
			break
		}
		best := slices.MinFunc(cands, compareCandidates)
		next := placed{language: language, day: best.day, start: best.start, end: best.start + int64(best.minutes)}
		at, _ := slices.BinarySearchFunc(s.sessions, next, func(a, b placed) int { return cmp.Compare(a.start, b.start) })
		s.sessions = slices.Insert(s.sessions, at, next)
		remaining -= best.minutes
	}
	return remaining
}

// explain is the reason search for a positive balance, run on the schedule as it stands with each constraint lifted.
func (s *planner) explain(language string, balance int) []Reason {
	minimum := s.prefs.MinSessionMinutes
	if balance < minimum {
		return []Reason{{Code: ReasonBelowMinimumSession, Limit: minimum}}
	}
	dailyCap, gap := s.prefs.MaxSessionsPerDate, s.prefs.GapMinutes
	var out []Reason
	if dailyCap != nil && len(s.candidates(language, balance, false, gap)) > 0 {
		out = append(out, Reason{Code: ReasonDailySessionLimit, Limit: *dailyCap})
	}
	if gap > 0 && len(s.candidates(language, balance, true, 0)) > 0 {
		out = append(out, Reason{Code: ReasonMinimumGap, Limit: gap})
	}
	if len(out) == 0 && dailyCap != nil && gap > 0 && len(s.candidates(language, balance, false, 0)) > 0 {
		out = append(out,
			Reason{Code: ReasonDailySessionLimit, Limit: *dailyCap},
			Reason{Code: ReasonMinimumGap, Limit: gap})
	}
	if len(out) == 0 {
		out = append(out, Reason{Code: ReasonInsufficientAvailability, Limit: balance})
	}
	return out
}
