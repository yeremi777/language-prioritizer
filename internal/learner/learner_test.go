package learner

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/yeremi777/language-prioritizer/internal/httpx"
)

func set[T any](v T) httpx.Optional[T] { return httpx.Optional[T]{Set: true, Value: &v} }
func null[T any]() httpx.Optional[T]   { return httpx.Optional[T]{Set: true} }
func fields(err error) []string {
	var v httpx.ValidationError
	if !errors.As(err, &v) {
		return nil
	}
	var names []string
	for _, f := range v.Fields {
		names = append(names, f.Field)
	}
	return names
}

const pathID = "6f1c9a3e-0b1d-4c5e-8f2a-1234567890ab"

var defaultProfile = Profile{TimeZone: "UTC", WeeklyBudgetMinutes: 270, AllocationUnitMinutes: 15, PreferredSessionMinutes: 45, MinimumSessionMinutes: 10}

func TestProfileChange(t *testing.T) {
	confirmed, err := (ProfileChange{TimeZone: set("UTC")}).apply(defaultProfile)
	if err != nil || !confirmed.TimeZoneConfirmed {
		t.Fatalf("explicit UTC confirmation: %+v, %v", confirmed, err)
	}
	budgetOnly, err := (ProfileChange{WeeklyBudgetMinutes: set(300)}).apply(defaultProfile)
	if err != nil || budgetOnly.TimeZoneConfirmed {
		t.Fatalf("budget-only confirmation: %+v, %v", budgetOnly, err)
	}
	got, err := ProfileChange{TimeZone: set("Asia/Jakarta"), WeeklyBudgetMinutes: set(0), MinimumSessionMinutes: set(45)}.apply(defaultProfile)
	want := Profile{TimeZone: "Asia/Jakarta", TimeZoneConfirmed: true, WeeklyBudgetMinutes: 0, AllocationUnitMinutes: 15, PreferredSessionMinutes: 45, MinimumSessionMinutes: 45}
	if err != nil || got != want {
		t.Fatalf("got = %+v, error = %v", got, err)
	}
	for _, tc := range []struct {
		name   string
		change ProfileChange
		fields []string
	}{
		{"empty", ProfileChange{}, []string{"body"}},
		{"unknown zone", ProfileChange{TimeZone: set("Mars/Olympus")}, []string{"time_zone"}},
		{"local zone", ProfileChange{TimeZone: set("Local")}, []string{"time_zone"}},
		{"null zone", ProfileChange{TimeZone: null[string]()}, []string{"time_zone"}},
		{"negative budget", ProfileChange{WeeklyBudgetMinutes: set(-1)}, []string{"weekly_budget_minutes"}},
		{"zero unit", ProfileChange{AllocationUnitMinutes: set(0)}, []string{"allocation_unit_minutes"}},
		{"zero preferred", ProfileChange{PreferredSessionMinutes: set(0)}, []string{"preferred_session_minutes"}},
		{"budget above a week", ProfileChange{WeeklyBudgetMinutes: set(10081)}, []string{"weekly_budget_minutes"}},
		{"unit above a day", ProfileChange{AllocationUnitMinutes: set(1441)}, []string{"allocation_unit_minutes"}},
		{"preferred above a day", ProfileChange{PreferredSessionMinutes: set(1441)}, []string{"preferred_session_minutes"}},
		{"minimum above a day", ProfileChange{MinimumSessionMinutes: set(1441)}, []string{"minimum_session_minutes"}},
		{"minimum above preferred", ProfileChange{MinimumSessionMinutes: set(46)}, []string{"minimum_session_minutes"}},
		{"preferred below minimum", ProfileChange{PreferredSessionMinutes: set(5)}, []string{"minimum_session_minutes"}},
		{"several", ProfileChange{TimeZone: set(""), AllocationUnitMinutes: null[int]()}, []string{"time_zone", "allocation_unit_minutes"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.change.apply(defaultProfile)
			if got := fields(err); !reflect.DeepEqual(got, tc.fields) {
				t.Fatalf("fields = %v, error = %v", got, err)
			}
		})
	}
}

func TestProfileLimits(t *testing.T) {
	got, err := ProfileChange{WeeklyBudgetMinutes: set(10080), AllocationUnitMinutes: set(1440), PreferredSessionMinutes: set(1440), MinimumSessionMinutes: set(1440)}.apply(defaultProfile)
	if err != nil || got.WeeklyBudgetMinutes != 10080 || got.MinimumSessionMinutes != 1440 {
		t.Fatalf("got = %+v, error = %v", got, err)
	}
}

func TestNewParticipation(t *testing.T) {
	for _, tc := range []struct {
		name        string
		input       NewParticipation
		activeCount int
		rank        *int
		fields      []string
	}{
		{"append active", NewParticipation{Mode: Active}, 2, new(3), nil},
		{"insert active", NewParticipation{Mode: Active, PriorityRank: new(1)}, 2, new(1), nil},
		{"first active", NewParticipation{Mode: Active}, 0, new(1), nil},
		{"native", NewParticipation{Mode: Native}, 2, nil, nil},
		{"rank too high", NewParticipation{Mode: Active, PriorityRank: new(4)}, 2, nil, []string{"priority_rank"}},
		{"rank zero", NewParticipation{Mode: Active, PriorityRank: new(0)}, 2, nil, []string{"priority_rank"}},
		{"rank on paused", NewParticipation{Mode: Paused, PriorityRank: new(1)}, 2, nil, []string{"priority_rank"}},
		{"bad mode", NewParticipation{Mode: "fluent"}, 2, nil, []string{"mode"}},
		{"negative minimum", NewParticipation{Mode: Paused, MinWeeklyMinutes: -1}, 0, nil, []string{"min_weekly_minutes"}},
		{"minimum above a week", NewParticipation{Mode: Paused, MinWeeklyMinutes: 10081}, 0, nil, []string{"min_weekly_minutes"}},
		{"target above a week", NewParticipation{Mode: Paused, TargetWeeklyMinutes: new(10081)}, 0, nil, []string{"target_weekly_minutes"}},
		{"maximum above a week", NewParticipation{Mode: Paused, MaxWeeklyMinutes: new(10081)}, 0, nil, []string{"max_weekly_minutes"}},
		{"a full week is allowed", NewParticipation{Mode: Paused, MinWeeklyMinutes: 10080, TargetWeeklyMinutes: new(10080), MaxWeeklyMinutes: new(10080)}, 0, nil, nil},
		{"target below minimum", NewParticipation{Mode: Paused, MinWeeklyMinutes: 30, TargetWeeklyMinutes: new(20)}, 0, nil, []string{"target_weekly_minutes"}},
		{"maximum below target", NewParticipation{Mode: Paused, TargetWeeklyMinutes: new(90), MaxWeeklyMinutes: new(60)}, 0, nil, []string{"max_weekly_minutes"}},
		{"maximum below minimum", NewParticipation{Mode: Paused, MinWeeklyMinutes: 30, MaxWeeklyMinutes: new(20)}, 0, nil, []string{"max_weekly_minutes"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.input.participation(tc.activeCount)
			if names := fields(err); !reflect.DeepEqual(names, tc.fields) {
				t.Fatalf("fields = %v, error = %v", names, err)
			}
			if tc.fields == nil && !reflect.DeepEqual(got.PriorityRank, tc.rank) {
				t.Fatalf("rank = %v, want %v", got.PriorityRank, tc.rank)
			}
		})
	}
}

func TestParticipationChange(t *testing.T) {
	active := Participation{Mode: Active, PriorityRank: new(2), TargetWeeklyMinutes: new(90), MaxWeeklyMinutes: new(120), ProficiencyLevel: new("N3")}
	paused := Participation{Mode: Paused, TargetWeeklyMinutes: new(45)}
	for _, tc := range []struct {
		name         string
		current      Participation
		change       ParticipationChange
		activeOthers int
		want         Participation
		fields       []string
	}{
		{"keep rank", active, ParticipationChange{TargetWeeklyMinutes: set(60)}, 3, Participation{Mode: Active, PriorityRank: new(2), TargetWeeklyMinutes: new(60), MaxWeeklyMinutes: new(120), ProficiencyLevel: new("N3")}, nil},
		{"reorder", active, ParticipationChange{PriorityRank: set(4)}, 3, Participation{Mode: Active, PriorityRank: new(4), TargetWeeklyMinutes: new(90), MaxWeeklyMinutes: new(120), ProficiencyLevel: new("N3")}, nil},
		{"pause drops rank", active, ParticipationChange{Mode: set(Paused)}, 3, Participation{Mode: Paused, TargetWeeklyMinutes: new(90), MaxWeeklyMinutes: new(120), ProficiencyLevel: new("N3")}, nil},
		{"clear nullable", active, ParticipationChange{MaxWeeklyMinutes: null[int](), ProficiencyLevel: null[string]()}, 3, Participation{Mode: Active, PriorityRank: new(2), TargetWeeklyMinutes: new(90)}, nil},
		{"activate appends", paused, ParticipationChange{Mode: set(Active)}, 3, Participation{Mode: Active, PriorityRank: new(4), TargetWeeklyMinutes: new(45)}, nil},
		{"activate at rank", paused, ParticipationChange{Mode: set(Active), PriorityRank: set(1)}, 3, Participation{Mode: Active, PriorityRank: new(1), TargetWeeklyMinutes: new(45)}, nil},
		{"select path", active, ParticipationChange{LearningPathID: set(pathID)}, 3, Participation{Mode: Active, PriorityRank: new(2), TargetWeeklyMinutes: new(90), MaxWeeklyMinutes: new(120), ProficiencyLevel: new("N3"), LearningPathID: new(pathID)}, nil},
		{"clear path", Participation{Mode: Active, PriorityRank: new(1), LearningPathID: new(pathID)}, ParticipationChange{LearningPathID: null[string]()}, 0, Participation{Mode: Active, PriorityRank: new(1)}, nil},
		{"malformed path", active, ParticipationChange{LearningPathID: set("path-1")}, 3, Participation{}, []string{"learning_path_id"}},
		{"uppercase path", active, ParticipationChange{LearningPathID: set(strings.ToUpper(pathID))}, 3, Participation{}, []string{"learning_path_id"}},
		{"empty", active, ParticipationChange{}, 3, Participation{}, []string{"body"}},
		{"rank beyond end", active, ParticipationChange{PriorityRank: set(5)}, 3, Participation{}, []string{"priority_rank"}},
		{"null rank on active", active, ParticipationChange{PriorityRank: null[int]()}, 3, Participation{}, []string{"priority_rank"}},
		{"null rank with pause", active, ParticipationChange{Mode: set(Paused), PriorityRank: null[int]()}, 3, Participation{Mode: Paused, TargetWeeklyMinutes: new(90), MaxWeeklyMinutes: new(120), ProficiencyLevel: new("N3")}, nil},
		{"rank on paused", paused, ParticipationChange{PriorityRank: set(1)}, 3, Participation{}, []string{"priority_rank"}},
		{"null mode", active, ParticipationChange{Mode: null[Mode]()}, 3, Participation{}, []string{"mode"}},
		{"null minimum", active, ParticipationChange{MinWeeklyMinutes: null[int]()}, 3, Participation{}, []string{"min_weekly_minutes"}},
		{"target above a week", paused, ParticipationChange{TargetWeeklyMinutes: set(10081)}, 3, Participation{}, []string{"target_weekly_minutes"}},
		{"target above max", active, ParticipationChange{TargetWeeklyMinutes: set(150)}, 3, Participation{}, []string{"max_weekly_minutes"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.change.apply(tc.current, tc.activeOthers)
			if names := fields(err); !reflect.DeepEqual(names, tc.fields) {
				t.Fatalf("fields = %v, error = %v", names, err)
			}
			if tc.fields == nil && !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestCheckActivation(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		wasActive, becomesActive bool
		activeOthers, max        int
		limited                  bool
	}{
		{"below cap", false, true, 4, 5, false},
		{"at cap", false, true, 5, 5, true},
		{"already active at cap", true, true, 4, 5, false},
		{"over a lowered cap", true, true, 6, 5, false},
		{"unlimited", false, true, 100, 0, false},
		{"not activating", false, false, 5, 5, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := checkActivation(tc.wasActive, tc.becomesActive, tc.activeOthers, tc.max)
			var limit LimitError
			if errors.As(err, &limit) != tc.limited {
				t.Fatalf("error = %v", err)
			}
			if tc.limited && (limit.ActiveCount != tc.activeOthers || limit.MaximumAllowed != tc.max) {
				t.Fatalf("limit = %+v", limit)
			}
		})
	}
}
