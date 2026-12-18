//go:build integration

package learningpath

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

type fixture struct {
	pool         *pgxpool.Pool
	repo         Repository
	owner, other string
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	pool := dbtest.Migrated(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, "INSERT INTO languages (code, name) VALUES ('ja-JP', 'Japanese'), ('nl-NL', 'Dutch'), ('zh-CN', 'Mandarin')"); err != nil {
		t.Fatal(err)
	}
	f := fixture{pool: pool, repo: NewRepository(pool)}
	f.owner, f.other = f.learner(t, "owner@example.com"), f.learner(t, "other@example.com")
	f.participate(t, f.owner, "ja-JP", "active", 1)
	f.participate(t, f.owner, "nl-NL", "paused", 0)
	f.participate(t, f.other, "ja-JP", "active", 1)
	return f
}

func (f fixture) learner(t *testing.T, email string) string {
	t.Helper()
	var id string
	err := f.pool.QueryRow(context.Background(), `WITH u AS (INSERT INTO users (email, password_hash, first_name) VALUES ($1, 'hash', 'Test') RETURNING id)
		INSERT INTO learners (user_id, time_zone) SELECT id, 'UTC' FROM u RETURNING id`, email).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (f fixture) participate(t *testing.T, learnerID, code, mode string, rank int) {
	t.Helper()
	var priority *int
	if rank > 0 {
		priority = &rank
	}
	if _, err := f.pool.Exec(context.Background(), "INSERT INTO learner_languages (learner_id, language_code, mode, priority_rank) VALUES ($1, $2, $3, $4)", learnerID, code, mode, priority); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) selectPath(t *testing.T, learnerID, code, pathID string) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), "UPDATE learner_languages SET learning_path_id = $3 WHERE learner_id = $1 AND language_code = $2", learnerID, code, pathID); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) path(t *testing.T, learnerID, code, title string) Path {
	t.Helper()
	p, err := f.repo.CreatePath(context.Background(), learnerID, NewPath{LanguageCode: code, Title: title})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (f fixture) node(t *testing.T, learnerID, pathID string, input NewNode) Node {
	t.Helper()
	n, err := f.repo.AddNode(context.Background(), learnerID, pathID, input)
	if err != nil {
		t.Fatalf("add %q: %v", input.Title, err)
	}
	return n
}

func unit(title string, parent *string) NewNode {
	return NewNode{Type: Unit, Title: title, ParentID: parent}
}

func lesson(title string, parent *string) NewNode {
	return NewNode{Type: Lesson, Title: title, ParentID: parent}
}

func titles(nodes []Node) []string {
	out := []string{}
	for _, n := range nodes {
		out = append(out, n.Title)
	}
	return out
}

func TestPaths(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	genki := f.path(t, f.owner, "ja-JP", "Genki")
	if genki.ID == "" || genki.LanguageCode != "ja-JP" || genki.Archived || genki.Description != nil {
		t.Fatalf("created = %+v", genki)
	}
	if _, err := f.repo.CreatePath(ctx, f.owner, NewPath{LanguageCode: "nl-NL", Title: "Dutch course", Description: new("Paused language")}); err != nil {
		t.Fatalf("path for a paused language: %v", err)
	}
	for name, code := range map[string]string{"no participation": "zh-CN", "unknown language": "xx-XX"} {
		if _, err := f.repo.CreatePath(ctx, f.owner, NewPath{LanguageCode: code, Title: "Path"}); !reflect.DeepEqual(fields(err), []string{"language_code"}) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	if _, err := f.repo.CreatePath(ctx, f.owner, NewPath{LanguageCode: "ja-JP", Title: " "}); !reflect.DeepEqual(fields(err), []string{"title"}) {
		t.Fatalf("blank title error = %v", err)
	}
	f.path(t, f.owner, "ja-JP", "Anki deck")
	f.path(t, f.other, "ja-JP", "Other learner path")

	all, err := f.repo.Paths(ctx, f.owner, "")
	if err != nil || len(all) != 3 || all[0].Title != "Anki deck" || all[1].Title != "Genki" || all[2].LanguageCode != "nl-NL" {
		t.Fatalf("all = %+v, error = %v", all, err)
	}
	if japanese, err := f.repo.Paths(ctx, f.owner, "ja-JP"); err != nil || len(japanese) != 2 {
		t.Fatalf("japanese = %+v, error = %v", japanese, err)
	}
	if none, err := f.repo.Paths(ctx, f.owner, "zh-CN"); err != nil || none == nil || len(none) != 0 {
		t.Fatalf("none = %#v, error = %v", none, err)
	}
	if got, err := f.repo.Path(ctx, f.owner, genki.ID); err != nil || got.ID != genki.ID {
		t.Fatalf("get = %+v, error = %v", got, err)
	}
	if _, err := f.repo.Path(ctx, f.other, genki.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other learner get error = %v", err)
	}
	if _, err := f.repo.UpdatePath(ctx, f.other, genki.ID, PathChange{Title: set("Stolen")}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other learner update error = %v", err)
	}

	var before time.Time
	if err := f.pool.QueryRow(ctx, "SELECT updated_at FROM learning_paths WHERE id = $1", genki.ID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	updated, err := f.repo.UpdatePath(ctx, f.owner, genki.ID, PathChange{Title: set("Genki I"), Description: set("Textbook")})
	if err != nil || updated.Title != "Genki I" || *updated.Description != "Textbook" {
		t.Fatalf("updated = %+v, error = %v", updated, err)
	}
	var after time.Time
	if err := f.pool.QueryRow(ctx, "SELECT updated_at FROM learning_paths WHERE id = $1", genki.ID).Scan(&after); err != nil || !after.After(before) {
		t.Fatalf("updated_at before=%v after=%v error=%v", before, after, err)
	}
	if _, err := f.repo.UpdatePath(ctx, f.owner, genki.ID, PathChange{Title: set("")}); !reflect.DeepEqual(fields(err), []string{"title"}) {
		t.Fatalf("invalid update error = %v", err)
	}

	f.selectPath(t, f.owner, "ja-JP", genki.ID)
	if _, err := f.repo.UpdatePath(ctx, f.owner, genki.ID, PathChange{Archived: set(true)}); !errors.Is(err, ErrPathSelected) {
		t.Fatalf("archive selected error = %v", err)
	}
	if got, _ := f.repo.Path(ctx, f.owner, genki.ID); got.Archived {
		t.Fatal("selected path was archived")
	}
	if _, err := f.pool.Exec(ctx, "UPDATE learner_languages SET learning_path_id = NULL WHERE learner_id = $1", f.owner); err != nil {
		t.Fatal(err)
	}
	if got, err := f.repo.UpdatePath(ctx, f.owner, genki.ID, PathChange{Archived: set(true)}); err != nil || !got.Archived {
		t.Fatalf("archive after unselect = %+v, error = %v", got, err)
	}
	if got, err := f.repo.UpdatePath(ctx, f.owner, genki.ID, PathChange{Archived: set(true)}); err != nil || !got.Archived {
		t.Fatalf("archive again = %+v, error = %v", got, err)
	}
}

func TestNodeTree(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	path := f.path(t, f.owner, "ja-JP", "Genki")
	otherPath := f.path(t, f.other, "ja-JP", "Other")

	u1 := f.node(t, f.owner, path.ID, unit("Unit 1", nil))
	l1 := f.node(t, f.owner, path.ID, NewNode{Type: Lesson, Title: "Greetings", ParentID: &u1.ID, SkillTags: []string{"vocabulary", "listening"}, SourceTitle: new("Genki"), SourceURL: new("https://example.com/genki"), Notes: new("Chapter 1")})
	l2 := f.node(t, f.owner, path.ID, lesson("Numbers", &u1.ID))
	rev := f.node(t, f.owner, path.ID, NewNode{Type: Revision, Title: "Review"})
	if u1.Position != 1 || l1.Position != 1 || l2.Position != 2 || rev.Position != 2 || !rev.Repeatable || l1.Repeatable {
		t.Fatalf("defaults: u1=%d l1=%d l2=%d rev=%d repeatable=%v/%v", u1.Position, l1.Position, l2.Position, rev.Position, rev.Repeatable, l1.Repeatable)
	}
	if l1.PathID != path.ID || *l1.ParentID != u1.ID || !reflect.DeepEqual(l1.SkillTags, []string{"vocabulary", "listening"}) || !reflect.DeepEqual(l1.PrerequisiteIDs, []string{}) || !l1.Eligible || u1.Eligible {
		t.Fatalf("l1 = %+v", l1)
	}
	if got := f.node(t, f.owner, path.ID, NewNode{Type: Lesson, Title: "Explicit", Position: new(10)}); got.Position != 10 {
		t.Fatalf("explicit position = %d", got.Position)
	}

	otherUnit := f.node(t, f.other, otherPath.ID, unit("Other unit", nil))
	for name, parent := range map[string]string{"activity parent": l1.ID, "foreign parent": otherUnit.ID, "unknown parent": "6f1c9a3e-0b1d-4c5e-8f2a-1234567890ab"} {
		if _, err := f.repo.AddNode(ctx, f.owner, path.ID, lesson("Bad", &parent)); !reflect.DeepEqual(fields(err), []string{"parent_id"}) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	if _, err := f.repo.AddNode(ctx, f.owner, path.ID, NewNode{Type: Lesson, Title: " "}); !reflect.DeepEqual(fields(err), []string{"title"}) {
		t.Fatalf("invalid node error = %v", err)
	}
	if _, err := f.repo.AddNode(ctx, f.other, path.ID, unit("Intruder", nil)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign path add error = %v", err)
	}

	nodes, err := f.repo.Nodes(ctx, f.owner, path.ID)
	if err != nil || !reflect.DeepEqual(titles(nodes), []string{"Unit 1", "Greetings", "Numbers", "Review", "Explicit"}) {
		t.Fatalf("tree = %v, error = %v", titles(nodes), err)
	}
	if _, err := f.repo.Nodes(ctx, f.other, path.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign nodes error = %v", err)
	}
	if got, err := f.repo.Node(ctx, f.owner, l2.ID); err != nil || got.Title != "Numbers" {
		t.Fatalf("node = %+v, error = %v", got, err)
	}
	if _, err := f.repo.Node(ctx, f.other, l2.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign node error = %v", err)
	}

	moved, err := f.repo.UpdateNode(ctx, f.owner, rev.ID, NodeChange{ParentID: set(u1.ID)})
	if err != nil || *moved.ParentID != u1.ID || moved.Position != 3 {
		t.Fatalf("move = %+v, error = %v", moved, err)
	}
	reordered, err := f.repo.UpdateNode(ctx, f.owner, rev.ID, NodeChange{Position: set(1), Title: set("Unit review"), SkillTags: set([]string{"grammar"}), Archived: set(false)})
	if err != nil || reordered.Position != 1 || reordered.Title != "Unit review" {
		t.Fatalf("reorder = %+v, error = %v", reordered, err)
	}
	if nodes, _ = f.repo.Nodes(ctx, f.owner, path.ID); !reflect.DeepEqual(titles(nodes)[:4], []string{"Unit 1", "Greetings", "Unit review", "Numbers"}) {
		t.Fatalf("tree after reorder = %v", titles(nodes))
	}
	for name, change := range map[string]NodeChange{
		"group under its descendant": {ParentID: set(u1.ID)},
		"activity to group":          {Type: set(Unit)},
	} {
		target := l1.ID
		if name == "group under its descendant" {
			target = u1.ID
			change = NodeChange{ParentID: set(l2.ID)}
		}
		if _, err := f.repo.UpdateNode(ctx, f.owner, target, change); fields(err) == nil {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	inner := f.node(t, f.owner, path.ID, unit("Inner", &u1.ID))
	if _, err := f.repo.UpdateNode(ctx, f.owner, u1.ID, NodeChange{ParentID: set(inner.ID)}); !reflect.DeepEqual(fields(err), []string{"parent_id"}) {
		t.Fatalf("move under own descendant error = %v", err)
	}
	if _, err := f.repo.UpdateNode(ctx, f.other, l1.ID, NodeChange{Title: set("Stolen")}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign update error = %v", err)
	}
	if got, _ := f.repo.Node(ctx, f.owner, l1.ID); got.Title != "Greetings" {
		t.Fatalf("title changed to %q", got.Title)
	}
	if cleared, err := f.repo.UpdateNode(ctx, f.owner, l1.ID, NodeChange{SourceTitle: null[string](), Notes: null[string]()}); err != nil || cleared.SourceTitle != nil || cleared.Notes != nil || *cleared.SourceURL != "https://example.com/genki" {
		t.Fatalf("cleared = %+v, error = %v", cleared, err)
	}
	if _, err := f.repo.UpdateNode(ctx, f.owner, l1.ID, NodeChange{Description: set("About"), SourceTitle: set("Book"), SourceURL: set("https://example.com/book"), Notes: set("Page 2"), Optional: set(true), Repeatable: set(false)}); err != nil {
		t.Fatal(err)
	}
	saved, err := f.repo.Node(ctx, f.owner, l1.ID)
	if err != nil || *saved.Description != "About" || *saved.SourceTitle != "Book" || *saved.SourceURL != "https://example.com/book" || *saved.Notes != "Page 2" || !saved.Optional || saved.Repeatable {
		t.Fatalf("saved = %+v, error = %v", saved, err)
	}
}

func TestPrerequisitesCompletionAndEligibility(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	path := f.path(t, f.owner, "ja-JP", "Genki")
	otherPath := f.path(t, f.other, "ja-JP", "Other")
	u1 := f.node(t, f.owner, path.ID, unit("Unit 1", nil))
	l1 := f.node(t, f.owner, path.ID, lesson("L1", &u1.ID))
	l2 := f.node(t, f.owner, path.ID, lesson("L2", &u1.ID))
	rev := f.node(t, f.owner, path.ID, NewNode{Type: Revision, Title: "Review", ParentID: &u1.ID})
	u2 := f.node(t, f.owner, path.ID, unit("Unit 2", nil))
	l3 := f.node(t, f.owner, path.ID, lesson("L3", &u2.ID))
	foreign := f.node(t, f.other, otherPath.ID, lesson("Foreign", nil))

	eligible := func() []string {
		t.Helper()
		nodes, err := f.repo.EligibleActivities(ctx, f.owner, "ja-JP")
		if err != nil {
			t.Fatal(err)
		}
		return titles(nodes)
	}
	if got := eligible(); len(got) != 0 {
		t.Fatalf("eligible without a selected path = %v", got)
	}
	f.selectPath(t, f.owner, "ja-JP", path.ID)
	if got := eligible(); !reflect.DeepEqual(got, []string{"L1", "L2", "Review", "L3"}) {
		t.Fatalf("eligible = %v", got)
	}

	withEdge, err := f.repo.AddPrerequisite(ctx, f.owner, l2.ID, l1.ID)
	if err != nil || !reflect.DeepEqual(withEdge.PrerequisiteIDs, []string{l1.ID}) || withEdge.Eligible {
		t.Fatalf("edge = %+v, error = %v", withEdge, err)
	}
	if again, err := f.repo.AddPrerequisite(ctx, f.owner, l2.ID, l1.ID); err != nil || !reflect.DeepEqual(again.PrerequisiteIDs, []string{l1.ID}) {
		t.Fatalf("repeated edge = %+v, error = %v", again, err)
	}
	if _, err := f.repo.AddPrerequisite(ctx, f.owner, u2.ID, u1.ID); err != nil {
		t.Fatal(err)
	}
	if got := eligible(); !reflect.DeepEqual(got, []string{"L1", "Review"}) {
		t.Fatalf("eligible after edges = %v", got)
	}
	for name, id := range map[string]string{"self": l2.ID, "other path": foreign.ID, "unknown": "6f1c9a3e-0b1d-4c5e-8f2a-1234567890ab"} {
		if _, err := f.repo.AddPrerequisite(ctx, f.owner, l2.ID, id); !reflect.DeepEqual(fields(err), []string{"prerequisite_id"}) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	if _, err := f.repo.AddPrerequisite(ctx, f.other, l2.ID, l1.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign edge error = %v", err)
	}

	for name, edge := range map[string][2]string{
		"direct cycle":                   {l1.ID, l2.ID},
		"group requires its descendant":  {u1.ID, l1.ID},
		"activity requires its group":    {l1.ID, u1.ID},
		"cycle through group dependency": {l1.ID, l3.ID},
	} {
		if _, err := f.repo.AddPrerequisite(ctx, f.owner, edge[0], edge[1]); !errors.Is(err, ErrCycle) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	if nodes, _ := f.repo.Nodes(ctx, f.owner, path.ID); len(nodes[1].PrerequisiteIDs) != 0 || unsatisfiable(nodes) {
		t.Fatalf("rejected edges changed the graph: %+v", nodes[1])
	}

	if _, err := f.repo.SetCompletion(ctx, f.owner, u1.ID, true); !reflect.DeepEqual(fields(err), []string{"node_type"}) {
		t.Fatalf("group completion error = %v", err)
	}
	if _, err := f.repo.SetCompletion(ctx, f.other, l1.ID, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign completion error = %v", err)
	}
	completed, err := f.repo.SetCompletion(ctx, f.owner, l1.ID, true)
	if err != nil || completed.CompletedAt == nil || completed.Eligible {
		t.Fatalf("complete = %+v, error = %v", completed, err)
	}
	if again, err := f.repo.SetCompletion(ctx, f.owner, l1.ID, true); err != nil || !again.CompletedAt.Equal(*completed.CompletedAt) {
		t.Fatalf("complete again = %+v, error = %v", again, err)
	}
	if other, _ := f.repo.Node(ctx, f.owner, l2.ID); other.CompletedAt != nil {
		t.Fatal("completing a node completed another node")
	}
	if got := eligible(); !reflect.DeepEqual(got, []string{"L2", "Review"}) {
		t.Fatalf("eligible after completing L1 = %v", got)
	}
	f.repo.SetCompletion(ctx, f.owner, l2.ID, true)
	if got := eligible(); !reflect.DeepEqual(got, []string{"Review"}) {
		t.Fatalf("eligible with Unit 1 pending = %v", got)
	}
	f.repo.SetCompletion(ctx, f.owner, rev.ID, true)
	if got := eligible(); !reflect.DeepEqual(got, []string{"Review", "L3"}) {
		t.Fatalf("eligible after Unit 1 completion = %v", got)
	}
	reopened, err := f.repo.SetCompletion(ctx, f.owner, l1.ID, false)
	if err != nil || reopened.CompletedAt != nil {
		t.Fatalf("reopen = %+v, error = %v", reopened, err)
	}
	if got := eligible(); !reflect.DeepEqual(got, []string{"L1", "Review"}) {
		t.Fatalf("eligible after reopening = %v", got)
	}
	if again, err := f.repo.SetCompletion(ctx, f.owner, l1.ID, false); err != nil || again.CompletedAt != nil {
		t.Fatalf("reopen again = %+v, error = %v", again, err)
	}

	if _, err := f.repo.UpdateNode(ctx, f.owner, l1.ID, NodeChange{Archived: set(true)}); err != nil {
		t.Fatal(err)
	}
	if got := eligible(); !reflect.DeepEqual(got, []string{"Review", "L3"}) {
		t.Fatalf("eligible after archiving L1 = %v", got)
	}
	if _, err := f.repo.UpdateNode(ctx, f.owner, l1.ID, NodeChange{Archived: set(false)}); err != nil {
		t.Fatal(err)
	}
	if got := eligible(); !reflect.DeepEqual(got, []string{"L1", "Review"}) {
		t.Fatalf("eligible after unarchiving L1 = %v", got)
	}
	if err := f.repo.RemovePrerequisite(ctx, f.owner, u2.ID, u1.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.repo.RemovePrerequisite(ctx, f.owner, u2.ID, u1.ID); err != nil {
		t.Fatalf("removing a missing edge: %v", err)
	}
	if err := f.repo.RemovePrerequisite(ctx, f.other, l2.ID, l1.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign remove error = %v", err)
	}
	if got := eligible(); !reflect.DeepEqual(got, []string{"L1", "Review", "L3"}) {
		t.Fatalf("eligible after removing the group edge = %v", got)
	}

	if _, err := f.repo.EligibleActivities(ctx, f.owner, "zh-CN"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no participation error = %v", err)
	}
}

func TestMoveCannotCreateCycle(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	path := f.path(t, f.owner, "ja-JP", "Genki")
	outside := f.node(t, f.owner, path.ID, lesson("Outside", nil))
	g := f.node(t, f.owner, path.ID, unit("Group", nil))
	f.node(t, f.owner, path.ID, lesson("Inside", &g.ID))
	if _, err := f.repo.AddPrerequisite(ctx, f.owner, g.ID, outside.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.UpdateNode(ctx, f.owner, outside.ID, NodeChange{ParentID: set(g.ID)}); !errors.Is(err, ErrCycle) {
		t.Fatalf("move error = %v", err)
	}
	if got, _ := f.repo.Node(ctx, f.owner, outside.ID); got.ParentID != nil {
		t.Fatal("rejected move was stored")
	}
}

func TestConcurrentOpposingPrerequisites(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	path := f.path(t, f.owner, "ja-JP", "Genki")
	const pairs = 6
	type pair struct{ a, b Node }
	var all []pair
	for i := 0; i < pairs; i++ {
		all = append(all, pair{f.node(t, f.owner, path.ID, lesson("a", nil)), f.node(t, f.owner, path.ID, lesson("b", nil))})
	}
	start := make(chan struct{})
	results := make([][2]error, pairs)
	var wg sync.WaitGroup
	for i, p := range all {
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, results[i][0] = f.repo.AddPrerequisite(ctx, f.owner, p.a.ID, p.b.ID)
		}()
		go func() {
			defer wg.Done()
			<-start
			_, results[i][1] = f.repo.AddPrerequisite(ctx, f.owner, p.b.ID, p.a.ID)
		}()
	}
	close(start)
	wg.Wait()
	for i, r := range results {
		added := 0
		for _, err := range r {
			switch {
			case err == nil:
				added++
			case !errors.Is(err, ErrCycle):
				t.Fatalf("pair %d: %v", i, err)
			}
		}
		if added != 1 {
			t.Errorf("pair %d added %d opposing edges", i, added)
		}
	}
	nodes, err := f.repo.Nodes(ctx, f.owner, path.ID)
	if err != nil || unsatisfiable(nodes) {
		t.Fatalf("cycle after concurrent edits, error = %v", err)
	}
}

func TestAddNodeCannotCreateCycle(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	path := f.path(t, f.owner, "ja-JP", "Genki")
	x := f.node(t, f.owner, path.ID, unit("x", nil))
	y := f.node(t, f.owner, path.ID, unit("y", nil))
	f.node(t, f.owner, path.ID, lesson("a", &y.ID))
	for _, edge := range [][2]string{{x.ID, y.ID}, {y.ID, x.ID}} {
		if _, err := f.repo.AddPrerequisite(ctx, f.owner, edge[0], edge[1]); err != nil {
			t.Fatalf("edge between groups where one is empty: %v", err)
		}
	}
	if _, err := f.repo.AddNode(ctx, f.owner, path.ID, lesson("b", &x.ID)); !errors.Is(err, ErrCycle) {
		t.Fatalf("add error = %v", err)
	}
	nodes, err := f.repo.Nodes(ctx, f.owner, path.ID)
	if err != nil || len(nodes) != 3 || unsatisfiable(nodes) {
		t.Fatalf("nodes = %d, unsatisfiable = %v, error = %v", len(nodes), unsatisfiable(nodes), err)
	}
}
