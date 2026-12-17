package learningpath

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

const (
	idA = "6f1c9a3e-0b1d-4c5e-8f2a-1234567890ab"
	idB = "7a2d0b4f-1c2e-4d6f-9a3b-234567890abc"
)

func TestNewPath(t *testing.T) {
	got, err := NewPath{LanguageCode: "ja-JP", Title: "  Genki  ", Description: new("  Textbook  ")}.validate()
	if err != nil || got.Title != "Genki" || *got.Description != "Textbook" {
		t.Fatalf("got = %+v, error = %v", got, err)
	}
	for _, tc := range []struct {
		name  string
		input NewPath
		want  []string
	}{
		{"blank title", NewPath{LanguageCode: "ja-JP", Title: "  "}, []string{"title"}},
		{"long title", NewPath{LanguageCode: "ja-JP", Title: strings.Repeat("t", 201)}, []string{"title"}},
		{"missing language", NewPath{Title: "Genki"}, []string{"language_code"}},
		{"blank description", NewPath{LanguageCode: "ja-JP", Title: "Genki", Description: new(" ")}, []string{"description"}},
		{"several", NewPath{Title: " "}, []string{"language_code", "title"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.input.validate(); !reflect.DeepEqual(fields(err), tc.want) {
				t.Fatalf("fields = %v, error = %v", fields(err), err)
			}
		})
	}
}

func TestPathChange(t *testing.T) {
	current := Path{ID: idA, LanguageCode: "ja-JP", Title: "Genki", Description: new("Textbook")}
	got, err := PathChange{Title: set(" Minna "), Description: null[string](), Archived: set(true)}.apply(current)
	want := Path{ID: idA, LanguageCode: "ja-JP", Title: "Minna", Archived: true}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got = %+v, error = %v", got, err)
	}
	for _, tc := range []struct {
		name   string
		change PathChange
		want   []string
	}{
		{"empty", PathChange{}, []string{"body"}},
		{"null title", PathChange{Title: null[string]()}, []string{"title"}},
		{"blank title", PathChange{Title: set(" ")}, []string{"title"}},
		{"null archived", PathChange{Archived: null[bool]()}, []string{"archived"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.change.apply(current); !reflect.DeepEqual(fields(err), tc.want) {
				t.Fatalf("fields = %v, error = %v", fields(err), err)
			}
		})
	}
}

func TestNewNode(t *testing.T) {
	lesson, err := NewNode{Type: Lesson, Title: " Greetings ", EstimatedMinutes: new(30), SourceURL: new("https://example.com/l1"), SkillTags: []string{"grammar", "reading"}, ParentID: new(idA)}.resolve(4)
	if err != nil || lesson.Title != "Greetings" || lesson.Position != 4 || lesson.Repeatable || lesson.Splittable || lesson.Optional || *lesson.ParentID != idA || !reflect.DeepEqual(lesson.SkillTags, []string{"grammar", "reading"}) {
		t.Fatalf("lesson = %+v, error = %v", lesson, err)
	}
	bare, err := NewNode{Type: Unit, Title: "Unit 1"}.resolve(1)
	if err != nil || bare.EstimatedMinutes != nil || bare.SkillTags == nil || len(bare.SkillTags) != 0 {
		t.Fatalf("unit = %+v, error = %v", bare, err)
	}
	for _, nodeType := range []NodeType{Revision, Assessment} {
		if n, err := (NewNode{Type: nodeType, Title: "R", EstimatedMinutes: new(15)}).resolve(1); err != nil || !n.Repeatable {
			t.Errorf("%s repeatable = %v, error = %v", nodeType, n.Repeatable, err)
		}
	}
	if n, err := (NewNode{Type: Revision, Title: "R", EstimatedMinutes: new(15), Repeatable: new(false)}).resolve(1); err != nil || n.Repeatable {
		t.Errorf("explicit repeatable false = %v, error = %v", n.Repeatable, err)
	}
	if n, err := (NewNode{Type: Lesson, Title: "L", EstimatedMinutes: new(15), Repeatable: new(true), Splittable: true, Optional: true, Position: new(7)}).resolve(1); err != nil || !n.Repeatable || !n.Splittable || !n.Optional || n.Position != 7 {
		t.Errorf("flags = %+v, error = %v", n, err)
	}

	for _, tc := range []struct {
		name  string
		input NewNode
		want  []string
	}{
		{"unknown type", NewNode{Type: "chapter", Title: "C"}, []string{"node_type"}},
		{"blank title", NewNode{Type: Unit, Title: " "}, []string{"title"}},
		{"activity without minutes", NewNode{Type: Lesson, Title: "L"}, []string{"estimated_minutes"}},
		{"activity zero minutes", NewNode{Type: Lesson, Title: "L", EstimatedMinutes: new(0)}, []string{"estimated_minutes"}},
		{"group with minutes", NewNode{Type: Unit, Title: "U", EstimatedMinutes: new(30)}, []string{"estimated_minutes"}},
		{"group with source", NewNode{Type: Unit, Title: "U", SourceTitle: new("Book"), SourceURL: new("https://example.com"), Notes: new("n")}, []string{"source_title", "source_url", "notes"}},
		{"group with tags and flags", NewNode{Type: Unit, Title: "U", SkillTags: []string{"grammar"}, Optional: true, Splittable: true, Repeatable: new(true)}, []string{"skill_tags", "optional", "repeatable", "splittable"}},
		{"unknown tag", NewNode{Type: Lesson, Title: "L", EstimatedMinutes: new(5), SkillTags: []string{"grammar", "cooking"}}, []string{"skill_tags"}},
		{"duplicate tag", NewNode{Type: Lesson, Title: "L", EstimatedMinutes: new(5), SkillTags: []string{"grammar", "grammar"}}, []string{"skill_tags"}},
		{"bad url", NewNode{Type: Lesson, Title: "L", EstimatedMinutes: new(5), SourceURL: new("ftp://example.com/file")}, []string{"source_url"}},
		{"relative url", NewNode{Type: Lesson, Title: "L", EstimatedMinutes: new(5), SourceURL: new("/lessons/1")}, []string{"source_url"}},
		{"minutes above a day", NewNode{Type: Lesson, Title: "L", EstimatedMinutes: new(1441)}, []string{"estimated_minutes"}},
		{"position above the limit", NewNode{Type: Lesson, Title: "L", EstimatedMinutes: new(5), Position: new(1_000_001)}, []string{"position"}},
		{"position zero", NewNode{Type: Lesson, Title: "L", EstimatedMinutes: new(5), Position: new(0)}, []string{"position"}},
		{"malformed parent", NewNode{Type: Lesson, Title: "L", EstimatedMinutes: new(5), ParentID: new("unit-1")}, []string{"parent_id"}},
		{"blank notes", NewNode{Type: Lesson, Title: "L", EstimatedMinutes: new(5), Notes: new(" ")}, []string{"notes"}},
		{"long title", NewNode{Type: Lesson, Title: strings.Repeat("t", 201), EstimatedMinutes: new(5)}, []string{"title"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.input.resolve(1); !reflect.DeepEqual(fields(err), tc.want) {
				t.Fatalf("fields = %v, error = %v", fields(err), err)
			}
		})
	}
}

func TestNodeLimits(t *testing.T) {
	n, err := NewNode{Type: Lesson, Title: "L", EstimatedMinutes: new(1440), Position: new(1_000_000)}.resolve(1)
	if err != nil || *n.EstimatedMinutes != 1440 || n.Position != 1_000_000 {
		t.Fatalf("node = %+v, error = %v", n, err)
	}
}

func TestNodeChange(t *testing.T) {
	appendAt := func(parent *string) int {
		if parent == nil {
			return 9
		}
		return 3
	}
	lesson := Node{ID: idB, ParentID: new(idA), Type: Lesson, Title: "Greetings", Position: 2, EstimatedMinutes: new(30), SkillTags: []string{"grammar"}}
	unit := Node{ID: idA, Type: Unit, Title: "Unit 1", Position: 1, SkillTags: []string{}}

	got, err := NodeChange{Title: set(" Hello "), EstimatedMinutes: set(45), SourceTitle: set("Book"), Archived: set(true), SkillTags: set([]string{"listening"})}.apply(lesson, appendAt)
	if err != nil || got.Title != "Hello" || *got.EstimatedMinutes != 45 || *got.SourceTitle != "Book" || !got.Archived || !reflect.DeepEqual(got.SkillTags, []string{"listening"}) || got.Position != 2 {
		t.Fatalf("edit = %+v, error = %v", got, err)
	}
	got, err = NodeChange{ParentID: null[string]()}.apply(lesson, appendAt)
	if err != nil || got.ParentID != nil || got.Position != 9 {
		t.Fatalf("move to root = %+v, error = %v", got, err)
	}
	got, err = NodeChange{ParentID: set(idA), Position: set(1)}.apply(Node{ID: idB, Type: Lesson, Title: "L", Position: 5, EstimatedMinutes: new(30)}, appendAt)
	if err != nil || *got.ParentID != idA || got.Position != 1 {
		t.Fatalf("move with position = %+v, error = %v", got, err)
	}
	got, err = NodeChange{ParentID: set(idA)}.apply(lesson, appendAt)
	if err != nil || got.Position != 2 {
		t.Fatalf("same parent keeps position = %+v, error = %v", got, err)
	}
	got, err = NodeChange{SourceTitle: null[string](), Notes: null[string]()}.apply(Node{Type: Lesson, Title: "L", Position: 1, EstimatedMinutes: new(5), SourceTitle: new("x"), Notes: new("y")}, appendAt)
	if err != nil || got.SourceTitle != nil || got.Notes != nil {
		t.Fatalf("cleared = %+v, error = %v", got, err)
	}
	if got, err = (NodeChange{Type: set(Exercise)}).apply(lesson, appendAt); err != nil || got.Type != Exercise || got.Repeatable {
		t.Fatalf("activity type change = %+v, error = %v", got, err)
	}
	if got, err = (NodeChange{Type: set(Module)}).apply(unit, appendAt); err != nil || got.Type != Module {
		t.Fatalf("group type change = %+v, error = %v", got, err)
	}

	for _, tc := range []struct {
		name    string
		current Node
		change  NodeChange
		want    []string
	}{
		{"empty", lesson, NodeChange{}, []string{"body"}},
		{"activity to group", lesson, NodeChange{Type: set(Unit)}, []string{"node_type"}},
		{"group to activity", unit, NodeChange{Type: set(Lesson)}, []string{"node_type"}},
		{"unknown type", lesson, NodeChange{Type: set(NodeType("chapter"))}, []string{"node_type"}},
		{"null type", lesson, NodeChange{Type: null[NodeType]()}, []string{"node_type"}},
		{"null title", lesson, NodeChange{Title: null[string]()}, []string{"title"}},
		{"null position", lesson, NodeChange{Position: null[int]()}, []string{"position"}},
		{"null flag", lesson, NodeChange{Optional: null[bool]()}, []string{"optional"}},
		{"null tags", lesson, NodeChange{SkillTags: null[[]string]()}, []string{"skill_tags"}},
		{"cleared minutes on activity", lesson, NodeChange{EstimatedMinutes: null[int]()}, []string{"estimated_minutes"}},
		{"minutes on group", unit, NodeChange{EstimatedMinutes: set(30)}, []string{"estimated_minutes"}},
		{"malformed parent", lesson, NodeChange{ParentID: set("unit-1")}, []string{"parent_id"}},
		{"bad url", lesson, NodeChange{SourceURL: set("example.com")}, []string{"source_url"}},
		{"minutes above a day", lesson, NodeChange{EstimatedMinutes: set(1441)}, []string{"estimated_minutes"}},
		{"position above the limit", lesson, NodeChange{Position: set(1_000_001)}, []string{"position"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.change.apply(tc.current, appendAt); !reflect.DeepEqual(fields(err), tc.want) {
				t.Fatalf("fields = %v, error = %v", fields(err), err)
			}
		})
	}
}

func TestCheckParent(t *testing.T) {
	nodes := []Node{
		{ID: "unit", Type: Unit},
		{ID: "inner", Type: Module, ParentID: new("unit")},
		{ID: "lesson", Type: Lesson, ParentID: new("inner")},
		{ID: "root-lesson", Type: Lesson},
	}
	for _, tc := range []struct {
		name  string
		node  Node
		valid bool
	}{
		{"root", Node{ID: "new", Type: Lesson}, true},
		{"under group", Node{ID: "new", Type: Lesson, ParentID: new("unit")}, true},
		{"under nested group", Node{ID: "new", Type: Lesson, ParentID: new("inner")}, true},
		{"under activity", Node{ID: "new", Type: Lesson, ParentID: new("lesson")}, false},
		{"unknown parent", Node{ID: "new", Type: Lesson, ParentID: new("ghost")}, false},
		{"under itself", Node{ID: "unit", Type: Unit, ParentID: new("unit")}, false},
		{"under its descendant", Node{ID: "unit", Type: Unit, ParentID: new("inner")}, false},
		{"group under its grandchild group", Node{ID: "unit", Type: Unit, ParentID: new("inner")}, false},
		{"sibling move", Node{ID: "lesson", Type: Lesson, ParentID: new("unit")}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := checkParent(nodes, tc.node)
			if tc.valid != (err == nil) || (err != nil && !reflect.DeepEqual(fields(err), []string{"parent_id"})) {
				t.Fatalf("error = %v", err)
			}
		})
	}
}
