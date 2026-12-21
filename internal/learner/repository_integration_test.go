//go:build integration

package learner

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yeremi777/language-prioritizer/internal/database/dbtest"
)

func newLearner(t *testing.T, pool *pgxpool.Pool, email string) string {
	t.Helper()
	var learnerID string
	err := pool.QueryRow(context.Background(), `WITH u AS (INSERT INTO users (email, password_hash, first_name) VALUES ($1, 'hash', 'Test') RETURNING id)
		INSERT INTO learners (user_id, time_zone) SELECT id, 'UTC' FROM u RETURNING id`, email).Scan(&learnerID)
	if err != nil {
		t.Fatal(err)
	}
	return learnerID
}

func seedLanguages(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `INSERT INTO languages (code, name, variant) VALUES
		('en', 'English', ''), ('id-ID', 'Indonesian', 'Indonesia'), ('ja-JP', 'Japanese', ''), ('nl-NL', 'Dutch', 'Netherlands'),
		('yue-HK', 'Cantonese', 'Hong Kong, Traditional Chinese'), ('zh-CN', 'Mandarin', 'Simplified Chinese')`); err != nil {
		t.Fatal(err)
	}
}

func ranks(t *testing.T, repo Repository, learnerID string) map[string]int {
	t.Helper()
	items, err := repo.Participations(context.Background(), learnerID)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, p := range items {
		if p.PriorityRank != nil {
			got[p.Language.Code] = *p.PriorityRank
		}
	}
	return got
}

func TestProfileRepository(t *testing.T) {
	pool := dbtest.Migrated(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	learnerID := newLearner(t, pool, "owner@example.com")
	got, err := repo.Profile(ctx, learnerID)
	if err != nil || got != defaultProfile {
		t.Fatalf("profile = %+v, error = %v", got, err)
	}
	var before time.Time
	if err := pool.QueryRow(ctx, "SELECT updated_at FROM learners WHERE id = $1", learnerID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	got, err = repo.UpdateProfile(ctx, learnerID, ProfileChange{TimeZone: set("Asia/Jakarta"), PreferredSessionMinutes: set(30)})
	want := Profile{TimeZone: "Asia/Jakarta", TimeZoneConfirmed: true, WeeklyBudgetMinutes: 270, AllocationUnitMinutes: 15, PreferredSessionMinutes: 30, MinimumSessionMinutes: 10}
	if err != nil || got != want {
		t.Fatalf("updated = %+v, error = %v", got, err)
	}
	if _, err := repo.UpdateProfile(ctx, learnerID, ProfileChange{TimeZone: set("UTC"), MinimumSessionMinutes: set(31)}); fields(err) == nil {
		t.Fatalf("invalid update error = %v", err)
	}
	var after time.Time
	if err := pool.QueryRow(ctx, "SELECT updated_at FROM learners WHERE id = $1", learnerID).Scan(&after); err != nil || !after.After(before) {
		t.Fatalf("updated_at before=%v after=%v error=%v", before, after, err)
	}
	if got, err := repo.Profile(ctx, learnerID); err != nil || got != want {
		t.Fatalf("profile after rejected update = %+v, error = %v", got, err)
	}
}

func TestParticipationRepository(t *testing.T) {
	pool := dbtest.Migrated(t)
	seedLanguages(t, pool)
	repo := NewRepository(pool)
	ctx := context.Background()
	owner := newLearner(t, pool, "owner@example.com")
	other := newLearner(t, pool, "other@example.com")

	for _, input := range []NewParticipation{
		{LanguageCode: "ja-JP", Mode: Active, TargetWeeklyMinutes: new(90), ProficiencyFramework: new("JLPT"), ProficiencyLevel: new("N3")},
		{LanguageCode: "nl-NL", Mode: Active, TargetWeeklyMinutes: new(90)},
		{LanguageCode: "yue-HK", Mode: Active, TargetWeeklyMinutes: new(45)},
		{LanguageCode: "zh-CN", Mode: Active, PriorityRank: new(3), TargetWeeklyMinutes: new(45)},
		{LanguageCode: "id-ID", Mode: Native},
		{LanguageCode: "en", Mode: ExposureOnly},
	} {
		if _, err := repo.AddParticipation(ctx, owner, input, 5); err != nil {
			t.Fatalf("add %s: %v", input.LanguageCode, err)
		}
	}
	items, err := repo.Participations(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, p := range items {
		order = append(order, p.Language.Code)
	}
	if !reflect.DeepEqual(order, []string{"ja-JP", "nl-NL", "zh-CN", "yue-HK", "en", "id-ID"}) {
		t.Fatalf("order = %v", order)
	}
	if items[0].Language.Name != "Japanese" || *items[0].ProficiencyLevel != "N3" || *items[0].TargetWeeklyMinutes != 90 || items[4].PriorityRank != nil {
		t.Fatalf("items = %+v", items)
	}

	if _, err := repo.AddParticipation(ctx, owner, NewParticipation{LanguageCode: "ja-JP", Mode: Paused}, 5); !errors.Is(err, ErrAlreadyAdded) {
		t.Fatalf("duplicate error = %v", err)
	}
	if _, err := repo.AddParticipation(ctx, owner, NewParticipation{LanguageCode: "xx-XX", Mode: Paused}, 5); !reflect.DeepEqual(fields(err), []string{"language_code"}) {
		t.Fatalf("unknown language error = %v", err)
	}
	if _, err := repo.UpdateParticipation(ctx, owner, "fr-FR", ParticipationChange{Mode: set(Paused)}, 5); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing participation error = %v", err)
	}

	paused, err := repo.UpdateParticipation(ctx, owner, "nl-NL", ParticipationChange{Mode: set(Paused)}, 5)
	if err != nil || paused.PriorityRank != nil || *paused.TargetWeeklyMinutes != 90 {
		t.Fatalf("pause = %+v, error = %v", paused, err)
	}
	if got := ranks(t, repo, owner); !reflect.DeepEqual(got, map[string]int{"ja-JP": 1, "zh-CN": 2, "yue-HK": 3}) {
		t.Fatalf("ranks after pause = %v", got)
	}
	if _, err := repo.UpdateParticipation(ctx, owner, "yue-HK", ParticipationChange{PriorityRank: set(1)}, 5); err != nil {
		t.Fatal(err)
	}
	if got := ranks(t, repo, owner); !reflect.DeepEqual(got, map[string]int{"yue-HK": 1, "ja-JP": 2, "zh-CN": 3}) {
		t.Fatalf("ranks after reorder up = %v", got)
	}
	if _, err := repo.UpdateParticipation(ctx, owner, "yue-HK", ParticipationChange{PriorityRank: set(3)}, 5); err != nil {
		t.Fatal(err)
	}
	if got := ranks(t, repo, owner); !reflect.DeepEqual(got, map[string]int{"ja-JP": 1, "zh-CN": 2, "yue-HK": 3}) {
		t.Fatalf("ranks after reorder down = %v", got)
	}
	if _, err := repo.UpdateParticipation(ctx, owner, "nl-NL", ParticipationChange{Mode: set(Active), PriorityRank: set(2)}, 5); err != nil {
		t.Fatal(err)
	}
	if got := ranks(t, repo, owner); !reflect.DeepEqual(got, map[string]int{"ja-JP": 1, "nl-NL": 2, "zh-CN": 3, "yue-HK": 4}) {
		t.Fatalf("ranks after reactivation = %v", got)
	}

	var limit LimitError
	if _, err := repo.UpdateParticipation(ctx, owner, "en", ParticipationChange{Mode: set(Active)}, 4); !errors.As(err, &limit) || limit != (LimitError{ActiveCount: 4, MaximumAllowed: 4}) {
		t.Fatalf("limit error = %v", err)
	}
	if _, err := repo.UpdateParticipation(ctx, owner, "ja-JP", ParticipationChange{TargetWeeklyMinutes: set(120)}, 3); err != nil {
		t.Fatalf("already-active update over a lowered cap: %v", err)
	}
	if _, err := repo.UpdateParticipation(ctx, owner, "en", ParticipationChange{Mode: set(Active)}, 0); err != nil {
		t.Fatalf("unlimited activation: %v", err)
	}
	if got := ranks(t, repo, owner); !reflect.DeepEqual(got, map[string]int{"ja-JP": 1, "nl-NL": 2, "zh-CN": 3, "yue-HK": 4, "en": 5}) {
		t.Fatalf("ranks after unlimited activation = %v", got)
	}
	if _, err := repo.UpdateParticipation(ctx, owner, "zh-CN", ParticipationChange{TargetWeeklyMinutes: set(10), MinWeeklyMinutes: set(20)}, 5); fields(err) == nil {
		t.Fatalf("invalid minutes error = %v", err)
	}

	if items, err := repo.Participations(ctx, other); err != nil || len(items) != 0 {
		t.Fatalf("other learner items = %+v, error = %v", items, err)
	}
	if _, err := repo.UpdateParticipation(ctx, other, "ja-JP", ParticipationChange{Mode: set(Paused)}, 5); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-learner update error = %v", err)
	}
	if _, err := repo.AddParticipation(ctx, other, NewParticipation{LanguageCode: "ja-JP", Mode: Active}, 5); err != nil {
		t.Fatalf("same language for another learner: %v", err)
	}
	if got := ranks(t, repo, other); !reflect.DeepEqual(got, map[string]int{"ja-JP": 1}) {
		t.Fatalf("other learner ranks = %v", got)
	}
}

func TestConcurrentActivationRespectsCap(t *testing.T) {
	pool := dbtest.Migrated(t)
	seedLanguages(t, pool)
	repo := NewRepository(pool)
	ctx := context.Background()
	learnerID := newLearner(t, pool, "owner@example.com")
	codes := []string{"en", "id-ID", "ja-JP", "nl-NL", "yue-HK", "zh-CN"}
	var wg sync.WaitGroup
	results := make([]error, len(codes))
	start := make(chan struct{})
	for i, code := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, results[i] = repo.AddParticipation(ctx, learnerID, NewParticipation{LanguageCode: code, Mode: Active}, 3)
		}()
	}
	close(start)
	wg.Wait()
	var added, limited int
	for i, err := range results {
		var limit LimitError
		switch {
		case err == nil:
			added++
		case errors.As(err, &limit):
			limited++
		default:
			t.Fatalf("%s: %v", codes[i], err)
		}
	}
	got := ranks(t, repo, learnerID)
	if added != 3 || limited != 3 || len(got) != 3 {
		t.Fatalf("added=%d limited=%d ranks=%v", added, limited, got)
	}
	seen := map[int]bool{}
	for _, rank := range got {
		seen[rank] = true
	}
	if !seen[1] || !seen[2] || !seen[3] {
		t.Fatalf("ranks are not 1..3: %v", got)
	}
}

func TestSelectLearningPath(t *testing.T) {
	pool := dbtest.Migrated(t)
	seedLanguages(t, pool)
	repo := NewRepository(pool)
	ctx := context.Background()
	owner := newLearner(t, pool, "owner@example.com")
	other := newLearner(t, pool, "other@example.com")
	newPath := func(learnerID, code string, archived bool) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, "INSERT INTO learning_paths (learner_id, language_code, title, archived) VALUES ($1, $2, 'Path', $3) RETURNING id", learnerID, code, archived).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	for _, code := range []string{"ja-JP", "nl-NL"} {
		if _, err := repo.AddParticipation(ctx, owner, NewParticipation{LanguageCode: code, Mode: Active}, 5); err != nil {
			t.Fatal(err)
		}
	}
	japanese, dutch := newPath(owner, "ja-JP", false), newPath(owner, "nl-NL", false)
	archived, foreign := newPath(owner, "ja-JP", true), newPath(other, "ja-JP", false)

	got, err := repo.UpdateParticipation(ctx, owner, "ja-JP", ParticipationChange{LearningPathID: set(japanese)}, 5)
	if err != nil || got.LearningPathID == nil || *got.LearningPathID != japanese {
		t.Fatalf("select = %+v, error = %v", got, err)
	}
	items, err := repo.Participations(ctx, owner)
	if err != nil || items[0].LearningPathID == nil || *items[0].LearningPathID != japanese || items[1].LearningPathID != nil {
		t.Fatalf("listed = %+v, error = %v", items, err)
	}
	for name, id := range map[string]string{"other language": dutch, "archived": archived, "other learner": foreign, "unknown": "6f1c9a3e-0b1d-4c5e-8f2a-1234567890ab"} {
		if _, err := repo.UpdateParticipation(ctx, owner, "ja-JP", ParticipationChange{LearningPathID: set(id)}, 5); !reflect.DeepEqual(fields(err), []string{"learning_path_id"}) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	if got, err := repo.UpdateParticipation(ctx, owner, "ja-JP", ParticipationChange{LearningPathID: set(japanese)}, 5); err != nil || *got.LearningPathID != japanese {
		t.Fatalf("selection changed by rejected updates = %+v, error = %v", got, err)
	}
	got, err = repo.UpdateParticipation(ctx, owner, "ja-JP", ParticipationChange{LearningPathID: null[string]()}, 5)
	if err != nil || got.LearningPathID != nil {
		t.Fatalf("clear = %+v, error = %v", got, err)
	}
}

func TestUnchangedRankLeavesOtherParticipationsUntouched(t *testing.T) {
	pool := dbtest.Migrated(t)
	seedLanguages(t, pool)
	repo := NewRepository(pool)
	ctx := context.Background()
	learnerID := newLearner(t, pool, "owner@example.com")
	for _, code := range []string{"ja-JP", "nl-NL"} {
		if _, err := repo.AddParticipation(ctx, learnerID, NewParticipation{LanguageCode: code, Mode: Active}, 5); err != nil {
			t.Fatal(err)
		}
	}
	updatedAt := func() time.Time {
		var at time.Time
		if err := pool.QueryRow(ctx, "SELECT updated_at FROM learner_languages WHERE learner_id = $1 AND language_code = 'nl-NL'", learnerID).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	before := updatedAt()
	if _, err := repo.UpdateParticipation(ctx, learnerID, "ja-JP", ParticipationChange{TargetWeeklyMinutes: set(90)}, 5); err != nil {
		t.Fatal(err)
	}
	if after := updatedAt(); !after.Equal(before) {
		t.Fatalf("updated_at of an untouched participation changed from %v to %v", before, after)
	}
}
