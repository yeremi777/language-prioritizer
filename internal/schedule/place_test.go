package schedule

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

// outcome is the schedule in a compact form: sessions as "ja-JP Mon 09:00-09:45", targets as "ja-JP Mon 45".
type outcome struct {
	sessions    []string
	targets     []string
	unscheduled map[string]int
	reasons     map[string][]Reason
}

func summarize(res Result) outcome {
	out := outcome{unscheduled: map[string]int{}, reasons: map[string][]Reason{}}
	for _, s := range res.PlannedSessions {
		out.sessions = append(out.sessions, fmt.Sprintf("%s %s %s-%s", s.LanguageCode, s.Start.Format("Mon"), s.Start.Format("15:04"), s.End.Format("15:04")))
	}
	for _, d := range res.DailyTargets {
		out.targets = append(out.targets, fmt.Sprintf("%s %s %d", d.LanguageCode, d.Date.Weekday().String()[:3], d.Minutes))
	}
	for _, l := range res.Languages {
		if l.UnscheduledMinutes > 0 {
			out.unscheduled[l.LanguageCode] = l.UnscheduledMinutes
		}
	}
	for _, w := range res.Warnings {
		out.reasons[w.LanguageCode] = w.Reasons
	}
	return out
}

func checkOutcome(t *testing.T, res Result, want outcome) {
	t.Helper()
	got := summarize(res)
	if !slices.Equal(got.sessions, want.sessions) {
		t.Errorf("sessions = %q, want %q", got.sessions, want.sessions)
	}
	if !slices.Equal(got.targets, want.targets) {
		t.Errorf("targets = %q, want %q", got.targets, want.targets)
	}
	if fmt.Sprint(got.unscheduled) != fmt.Sprint(nonNil(want.unscheduled)) {
		t.Errorf("unscheduled = %v, want %v", got.unscheduled, want.unscheduled)
	}
	if fmt.Sprint(got.reasons) != fmt.Sprint(nonNilReasons(want.reasons)) {
		t.Errorf("reasons = %v, want %v", got.reasons, want.reasons)
	}
	checkInvariants(t, res)
}

func nonNil(m map[string]int) map[string]int {
	if m == nil {
		return map[string]int{}
	}
	return m
}

func nonNilReasons(m map[string][]Reason) map[string][]Reason {
	if m == nil {
		return map[string][]Reason{}
	}
	return m
}

// checkInvariants asserts the identities every successful schedule satisfies.
func checkInvariants(t *testing.T, res Result) {
	t.Helper()
	scheduled := map[string]int{}
	for i, s := range res.PlannedSessions {
		scheduled[s.LanguageCode] += s.Minutes
		if got := int(s.End.Sub(s.Start) / time.Minute); got != s.Minutes {
			t.Errorf("session %d spans %d min but reports %d", i, got, s.Minutes)
		}
		if i > 0 && s.Start.Before(res.PlannedSessions[i-1].End) {
			t.Errorf("session %d starts before session %d ends", i, i-1)
		}
	}
	targeted := map[string]int{}
	for _, d := range res.DailyTargets {
		if d.Minutes <= 0 {
			t.Errorf("daily target %v is not positive", d)
		}
		targeted[d.LanguageCode] += d.Minutes
	}
	for _, l := range res.Languages {
		if l.ScheduledMinutes != scheduled[l.LanguageCode] || l.ScheduledMinutes != targeted[l.LanguageCode] {
			t.Errorf("%s: scheduled %d, sessions %d, targets %d", l.LanguageCode, l.ScheduledMinutes, scheduled[l.LanguageCode], targeted[l.LanguageCode])
		}
		if l.ScheduledMinutes+l.UnscheduledMinutes != l.AllocatedMinutes {
			t.Errorf("%s: %d + %d != %d", l.LanguageCode, l.ScheduledMinutes, l.UnscheduledMinutes, l.AllocatedMinutes)
		}
	}
}

func limit(code ReasonCode, v int) []Reason { return []Reason{{Code: code, Limit: v}} }

func TestAcceptanceExamples(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   Input
		want outcome
	}{
		{
			name: "a language without an eligible activity keeps its minutes unscheduled",
			in: func() Input {
				in := build(lang("ja-JP", 90).with(), lang("nl-NL", 30))
				in.Availability = []Window{win(0, "09:00", "09:30")}
				return in
			}(),
			want: outcome{
				sessions:    []string{"nl-NL Mon 09:00-09:30"},
				targets:     []string{"nl-NL Mon 30"},
				unscheduled: map[string]int{"ja-JP": 90},
				reasons:     map[string][]Reason{"ja-JP": limit(ReasonNoEligibleActivity, 90)},
			},
		},
		{
			name: "a tail below the minimum moves to the next day",
			in: func() Input {
				in := build(lang("ja-JP", 50))
				in.Availability = []Window{win(0, "09:00", "09:45"), win(1, "09:00", "09:15")}
				return in
			}(),
			want: outcome{
				sessions: []string{"ja-JP Mon 09:00-09:40", "ja-JP Tue 09:00-09:10"},
				targets:  []string{"ja-JP Mon 40", "ja-JP Tue 10"},
			},
		},
		{
			name: "a tail below the minimum with one window stays unscheduled",
			in: func() Input {
				in := build(lang("ja-JP", 50))
				in.Availability = []Window{win(0, "09:00", "09:45")}
				return in
			}(),
			want: outcome{
				sessions:    []string{"ja-JP Mon 09:00-09:40"},
				targets:     []string{"ja-JP Mon 40"},
				unscheduled: map[string]int{"ja-JP": 10},
				reasons:     map[string][]Reason{"ja-JP": limit(ReasonInsufficientAvailability, 10)},
			},
		},
		{
			name: "adjacent windows merge",
			in: func() Input {
				in := build(lang("ja-JP", 60))
				in.Availability = []Window{win(0, "09:30", "10:00"), win(0, "09:00", "09:30")}
				return in
			}(),
			want: outcome{
				sessions: []string{"ja-JP Mon 09:00-09:45", "ja-JP Mon 09:45-10:00"},
				targets:  []string{"ja-JP Mon 60"},
			},
		},
		{
			name: "a preferred study day beats a later day and a rest day",
			in: func() Input {
				in := build(lang("ja-JP", 40))
				in.Availability = []Window{win(0, "09:00", "09:20"), win(1, "09:00", "09:20"), win(6, "09:00", "09:20")}
				in.Preferences.StudyWeekdays["ja-JP"] = []time.Weekday{time.Monday}
				in.Preferences.RestWeekdays = []time.Weekday{time.Sunday}
				return in
			}(),
			want: outcome{
				sessions: []string{"ja-JP Mon 09:00-09:20", "ja-JP Tue 09:00-09:20"},
				targets:  []string{"ja-JP Mon 20", "ja-JP Tue 20"},
			},
		},
		{
			name: "a rest day is the fallback",
			in: func() Input {
				in := build(lang("ja-JP", 40))
				in.Availability = []Window{win(6, "09:00", "09:20")}
				in.Preferences.RestWeekdays = []time.Weekday{time.Sunday}
				return in
			}(),
			want: outcome{
				sessions:    []string{"ja-JP Sun 09:00-09:20"},
				targets:     []string{"ja-JP Sun 20"},
				unscheduled: map[string]int{"ja-JP": 20},
				reasons:     map[string][]Reason{"ja-JP": limit(ReasonInsufficientAvailability, 20)},
			},
		},
		{
			name: "a gap separates sessions",
			in: func() Input {
				in := build(lang("ja-JP", 40))
				in.Preferences.PreferredSessionMinutes, in.Preferences.GapMinutes = 20, 10
				in.Availability = []Window{win(0, "09:00", "09:50")}
				return in
			}(),
			want: outcome{
				sessions: []string{"ja-JP Mon 09:00-09:20", "ja-JP Mon 09:30-09:50"},
				targets:  []string{"ja-JP Mon 40"},
			},
		},
		{
			name: "a gap that blocks the last session is reported",
			in: func() Input {
				in := build(lang("ja-JP", 40))
				in.Preferences.PreferredSessionMinutes, in.Preferences.GapMinutes = 20, 10
				in.Availability = []Window{win(0, "09:00", "09:45")}
				return in
			}(),
			want: outcome{
				sessions:    []string{"ja-JP Mon 09:00-09:20", "ja-JP Mon 09:30-09:40"},
				targets:     []string{"ja-JP Mon 30"},
				unscheduled: map[string]int{"ja-JP": 10},
				reasons:     map[string][]Reason{"ja-JP": limit(ReasonMinimumGap, 10)},
			},
		},
		{
			name: "a daily cap that blocks the second session is reported",
			in: func() Input {
				in := build(lang("ja-JP", 40))
				in.Preferences.PreferredSessionMinutes, in.Preferences.GapMinutes = 20, 10
				in.Preferences.MaxSessionsPerDate = p(1)
				in.Availability = []Window{win(0, "09:00", "09:50")}
				return in
			}(),
			want: outcome{
				sessions:    []string{"ja-JP Mon 09:00-09:20"},
				targets:     []string{"ja-JP Mon 20"},
				unscheduled: map[string]int{"ja-JP": 20},
				reasons:     map[string][]Reason{"ja-JP": limit(ReasonDailySessionLimit, 1)},
			},
		},
		{
			name: "the cap spans languages and the higher score takes the earlier day",
			in: func() Input {
				in := build(lang("nl-NL", 20), lang("ja-JP", 20).scored(0.9))
				in.Preferences.MaxSessionsPerDate = p(1)
				in.Availability = []Window{win(0, "09:00", "09:30"), win(1, "09:00", "09:20")}
				return in
			}(),
			want: outcome{
				sessions: []string{"ja-JP Mon 09:00-09:20", "nl-NL Tue 09:00-09:20"},
				targets:  []string{"nl-NL Tue 20", "ja-JP Mon 20"},
			},
		},
		{
			name: "the gap and the cap hold across midnight",
			in: func() Input {
				in := build(lang("ja-JP", 20))
				in.Preferences.GapMinutes, in.Preferences.MaxSessionsPerDate = 10, p(1)
				in.Availability = []Window{{Start: at(utc(), 0, "23:50"), End: at(utc(), 1, "00:20")}}
				return in
			}(),
			want: outcome{
				sessions: []string{"ja-JP Mon 23:50-00:00", "ja-JP Tue 00:10-00:20"},
				targets:  []string{"ja-JP Mon 10", "ja-JP Tue 10"},
			},
		},
		{
			name: "evaluation rounds the start inward to the next minute",
			in: func() Input {
				in := build(lang("ja-JP", 30))
				in.EvaluatedAt = at(utc(), 0, "09:12").Add(20 * time.Second)
				in.Availability = []Window{win(0, "09:00", "09:30")}
				return in
			}(),
			want: outcome{
				sessions:    []string{"ja-JP Mon 09:13-09:30"},
				targets:     []string{"ja-JP Mon 17"},
				unscheduled: map[string]int{"ja-JP": 13},
				reasons:     map[string][]Reason{"ja-JP": limit(ReasonInsufficientAvailability, 13)},
			},
		},
		{
			name: "a session absorbs a tail shorter than the minimum",
			in: func() Input {
				in := build(lang("ja-JP", 15))
				in.Preferences.MinSessionMinutes, in.Preferences.PreferredSessionMinutes = 10, 10
				in.Availability = []Window{win(0, "09:00", "10:00")}
				return in
			}(),
			want: outcome{
				sessions: []string{"ja-JP Mon 09:00-09:15"},
				targets:  []string{"ja-JP Mon 15"},
			},
		},
		{
			name: "lifting the cap and the gap together lets a session fit",
			in: func() Input {
				in := build(lang("ja-JP", 30))
				in.Preferences.PreferredSessionMinutes, in.Preferences.GapMinutes = 20, 10
				in.Preferences.MaxSessionsPerDate = p(1)
				in.Availability = []Window{win(0, "09:00", "09:35")}
				return in
			}(),
			want: outcome{
				sessions:    []string{"ja-JP Mon 09:00-09:20"},
				targets:     []string{"ja-JP Mon 20"},
				unscheduled: map[string]int{"ja-JP": 10},
				reasons:     map[string][]Reason{"ja-JP": {{Code: ReasonDailySessionLimit, Limit: 1}, {Code: ReasonMinimumGap, Limit: 10}}},
			},
		},
		{
			name: "the gap also holds before a session placed in later time",
			in: func() Input {
				in := build(lang("ja-JP", 20).scored(0.9), lang("nl-NL", 10))
				in.Preferences.PreferredSessionMinutes, in.Preferences.GapMinutes = 20, 10
				in.Preferences.StudyWeekdays["ja-JP"] = []time.Weekday{time.Tuesday}
				in.Availability = []Window{{Start: at(utc(), 0, "23:45"), End: at(utc(), 1, "00:30")}}
				return in
			}(),
			want: outcome{
				sessions:    []string{"ja-JP Tue 00:00-00:20"},
				targets:     []string{"ja-JP Tue 20"},
				unscheduled: map[string]int{"nl-NL": 10},
				reasons:     map[string][]Reason{"nl-NL": limit(ReasonMinimumGap, 10)},
			},
		},
		{
			name: "a rest day loses to a later working day",
			in: func() Input {
				in := build(lang("ja-JP", 20))
				in.Preferences.RestWeekdays = []time.Weekday{time.Monday}
				in.Availability = []Window{win(0, "09:00", "09:20"), win(1, "09:00", "09:20")}
				return in
			}(),
			want: outcome{sessions: []string{"ja-JP Tue 09:00-09:20"}, targets: []string{"ja-JP Tue 20"}},
		},
		{
			name: "fewer sessions of the language beat an earlier date",
			in: func() Input {
				in := build(lang("ja-JP", 40))
				in.Preferences.PreferredSessionMinutes = 20
				in.Availability = []Window{win(0, "09:00", "09:40"), win(1, "09:00", "09:20")}
				return in
			}(),
			want: outcome{
				sessions: []string{"ja-JP Mon 09:00-09:20", "ja-JP Tue 09:00-09:20"},
				targets:  []string{"ja-JP Mon 20", "ja-JP Tue 20"},
			},
		},
		{
			name: "a preferred study weekday beats an earlier date",
			in: func() Input {
				in := build(lang("ja-JP", 20))
				in.Preferences.StudyWeekdays["ja-JP"] = []time.Weekday{time.Tuesday}
				in.Availability = []Window{win(0, "09:00", "09:20"), win(1, "09:00", "09:20")}
				return in
			}(),
			want: outcome{sessions: []string{"ja-JP Tue 09:00-09:20"}, targets: []string{"ja-JP Tue 20"}},
		},
		{
			name: "an allocation below the minimum schedules nothing",
			in: func() Input {
				in := build(lang("ja-JP", 5))
				in.Availability = []Window{win(0, "09:00", "10:00")}
				return in
			}(),
			want: outcome{
				unscheduled: map[string]int{"ja-JP": 5},
				reasons:     map[string][]Reason{"ja-JP": limit(ReasonBelowMinimumSession, 10)},
			},
		},
		{
			name: "the tail rule can leave a window unused",
			in: func() Input {
				in := build(lang("ja-JP", 13))
				in.Availability = []Window{win(0, "09:00", "09:12")}
				return in
			}(),
			want: outcome{
				unscheduled: map[string]int{"ja-JP": 13},
				reasons:     map[string][]Reason{"ja-JP": limit(ReasonInsufficientAvailability, 13)},
			},
		},
		{
			name: "equal scores break by catalogue code",
			in: func() Input {
				in := build(lang("nl-NL", 20), lang("ja-JP", 20))
				in.Availability = []Window{win(0, "09:00", "09:20")}
				return in
			}(),
			want: outcome{
				sessions:    []string{"ja-JP Mon 09:00-09:20"},
				targets:     []string{"ja-JP Mon 20"},
				unscheduled: map[string]int{"nl-NL": 20},
				reasons:     map[string][]Reason{"nl-NL": limit(ReasonInsufficientAvailability, 20)},
			},
		},
		{
			name: "no available time",
			in:   build(lang("ja-JP", 30)),
			want: outcome{
				unscheduled: map[string]int{"ja-JP": 30},
				reasons:     map[string][]Reason{"ja-JP": limit(ReasonInsufficientAvailability, 30)},
			},
		},
		{
			name: "a window that ends before evaluation",
			in: func() Input {
				in := build(lang("ja-JP", 30))
				in.EvaluatedAt = at(utc(), 0, "11:00")
				in.Availability = []Window{win(0, "09:00", "10:00")}
				return in
			}(),
			want: outcome{
				unscheduled: map[string]int{"ja-JP": 30},
				reasons:     map[string][]Reason{"ja-JP": limit(ReasonInsufficientAvailability, 30)},
			},
		},
		{
			name: "a zero cap permits no sessions",
			in: func() Input {
				in := build(lang("ja-JP", 30))
				in.Preferences.MaxSessionsPerDate = p(0)
				in.Availability = []Window{win(0, "09:00", "10:00")}
				return in
			}(),
			want: outcome{
				unscheduled: map[string]int{"ja-JP": 30},
				reasons:     map[string][]Reason{"ja-JP": limit(ReasonDailySessionLimit, 0)},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) { checkOutcome(t, plan(t, tc.in), tc.want) })
	}
}
