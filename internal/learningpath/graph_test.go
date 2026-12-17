package learningpath

import (
	"reflect"
	"slices"
	"testing"
	"time"
)

var epoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func group(id string, opts ...func(*Node)) Node {
	n := Node{ID: id, Type: Unit, Position: 1, createdAt: epoch}
	for _, opt := range opts {
		opt(&n)
	}
	return n
}

func activity(id string, opts ...func(*Node)) Node {
	n := Node{ID: id, Type: Lesson, Position: 1, EstimatedMinutes: new(30), createdAt: epoch}
	for _, opt := range opts {
		opt(&n)
	}
	return n
}

func in(parent string) func(*Node)        { return func(n *Node) { n.ParentID = &parent } }
func needs(ids ...string) func(*Node)     { return func(n *Node) { n.PrerequisiteIDs = ids } }
func at(position int) func(*Node)         { return func(n *Node) { n.Position = position } }
func created(d time.Duration) func(*Node) { return func(n *Node) { n.createdAt = epoch.Add(d) } }
func done() func(*Node)                   { return func(n *Node) { n.CompletedAt = &epoch } }
func archived() func(*Node)               { return func(n *Node) { n.Archived = true } }
func optional() func(*Node)               { return func(n *Node) { n.Optional = true } }
func repeatable() func(*Node)             { return func(n *Node) { n.Repeatable = true } }

func ids(nodes []Node) []string {
	out := []string{}
	for _, n := range nodes {
		out = append(out, n.ID)
	}
	return out
}

func eligibleIDs(nodes []Node) []string {
	out := []string{}
	for _, n := range withEligibility(nodes) {
		if n.Eligible {
			out = append(out, n.ID)
		}
	}
	slices.Sort(out)
	return out
}

func TestTreeOrder(t *testing.T) {
	nodes := []Node{
		activity("b2", in("unit-b"), at(2)),
		group("unit-b", at(2)),
		activity("a2", in("unit-a"), at(5)),
		group("unit-a", at(1)),
		activity("a1-late", in("unit-a"), at(1), created(time.Hour)),
		activity("a1-early", in("unit-a"), at(1), created(time.Minute)),
		activity("root-last", at(9)),
		activity("b1", in("unit-b"), at(1)),
		group("inner", in("unit-a"), at(3)),
		activity("deep", in("inner")),
	}
	want := []string{"unit-a", "a1-early", "a1-late", "inner", "deep", "a2", "unit-b", "b1", "b2", "root-last"}
	if got := ids(treeOrder(nodes)); !reflect.DeepEqual(got, want) {
		t.Fatalf("order = %v", got)
	}
	if got := ids(treeOrder(nil)); len(got) != 0 {
		t.Fatalf("empty order = %v", got)
	}
}

func TestEligibility(t *testing.T) {
	for _, tc := range []struct {
		name  string
		nodes []Node
		want  []string
	}{
		{"no prerequisites", []Node{activity("a"), activity("b")}, []string{"a", "b"}},
		{"groups are never eligible", []Node{group("u"), activity("a", in("u"))}, []string{"a"}},
		{"incomplete prerequisite blocks", []Node{activity("a"), activity("b", needs("a"))}, []string{"a"}},
		{"completed prerequisite unlocks", []Node{activity("a", done()), activity("b", needs("a"))}, []string{"b"}},
		{"completed activity is not recommended again", []Node{activity("a", done())}, []string{}},
		{"repeatable completed activity stays eligible", []Node{activity("a", done(), repeatable())}, []string{"a"}},
		{"archived activity is not eligible", []Node{activity("a", archived())}, []string{}},
		{"archived prerequisite counts as complete", []Node{activity("a", archived()), activity("b", needs("a"))}, []string{"b"}},
		{"archived group hides its activities", []Node{group("u", archived()), activity("a", in("u"))}, []string{}},
		{"activity under archived group counts as complete", []Node{group("u", archived()), activity("a", in("u")), activity("b", needs("a"))}, []string{"b"}},
		{"archived group prerequisite counts as complete", []Node{group("u", archived()), activity("a", in("u")), activity("b", needs("u"))}, []string{"b"}},
		{"optional activity can be eligible", []Node{activity("a", optional())}, []string{"a"}},
		{"optional activity still blocks as an explicit prerequisite", []Node{activity("a", optional()), activity("b", needs("a"))}, []string{"a"}},
		{"parallel branches are eligible together", []Node{activity("root"), activity("l", needs("root")), activity("r", needs("root"))}, []string{"root"}},
		{"parallel branches unlock together", []Node{activity("root", done()), activity("l", needs("root")), activity("r", needs("root"))}, []string{"l", "r"}},
		{"join needs every prerequisite", []Node{activity("l", done()), activity("r"), activity("join", needs("l", "r"))}, []string{"r"}},
		{"group prerequisite needs all required activities", []Node{
			group("u1"), activity("a", in("u1"), done()), activity("b", in("u1")),
			group("u2", needs("u1")), activity("c", in("u2")),
		}, []string{"b"}},
		{"group prerequisite complete unlocks dependent group activities", []Node{
			group("u1"), activity("a", in("u1"), done()), activity("b", in("u1"), done()),
			group("u2", needs("u1")), activity("c", in("u2")), activity("d", in("u2")),
		}, []string{"c", "d"}},
		{"optional and archived activities do not block a group prerequisite", []Node{
			group("u1"), activity("a", in("u1"), done()), activity("o", in("u1"), optional()), activity("x", in("u1"), archived()),
			group("u2", needs("u1")), activity("c", in("u2")),
		}, []string{"c", "o"}},
		{"empty group prerequisite is complete", []Node{group("u1"), activity("a", needs("u1"))}, []string{"a"}},
		{"nested group prerequisite needs nested activities", []Node{
			group("u1"), group("m", in("u1")), activity("a", in("m")),
			activity("b", needs("u1")),
		}, []string{"a"}},
		{"ancestor prerequisites are inherited through levels", []Node{
			activity("gate"), group("outer", needs("gate")), group("inner", in("outer")), activity("a", in("inner")),
		}, []string{"gate"}},
		{"ancestor prerequisites unlock after completion", []Node{
			activity("gate", done()), group("outer", needs("gate")), group("inner", in("outer")), activity("a", in("inner")),
		}, []string{"a"}},
		{"activity prerequisites combine with ancestor prerequisites", []Node{
			activity("gate", done()), activity("first"), group("outer", needs("gate")), activity("a", in("outer"), needs("first")),
		}, []string{"first"}},
		{"completed activity under blocked group is not eligible", []Node{activity("gate"), group("u", needs("gate")), activity("a", in("u"), done())}, []string{"gate"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := eligibleIDs(tc.nodes); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("eligible = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestWithEligibilityKeepsInput(t *testing.T) {
	nodes := []Node{activity("a")}
	got := withEligibility(nodes)
	if nodes[0].Eligible || !got[0].Eligible {
		t.Fatalf("input eligible = %v, result eligible = %v", nodes[0].Eligible, got[0].Eligible)
	}
}

func TestUnsatisfiable(t *testing.T) {
	for _, tc := range []struct {
		name  string
		nodes []Node
		want  bool
	}{
		{"no edges", []Node{activity("a"), activity("b")}, false},
		{"chain", []Node{activity("a"), activity("b", needs("a")), activity("c", needs("b"))}, false},
		{"diamond", []Node{activity("a"), activity("b", needs("a")), activity("c", needs("a")), activity("d", needs("b", "c"))}, false},
		{"direct cycle", []Node{activity("a", needs("b")), activity("b", needs("a"))}, true},
		{"indirect cycle", []Node{activity("a", needs("c")), activity("b", needs("a")), activity("c", needs("b"))}, true},
		{"group requires its own descendant", []Node{group("u", needs("a")), activity("a", in("u"))}, true},
		{"group requires its own nested descendant", []Node{group("u", needs("a")), group("m", in("u")), activity("a", in("m"))}, true},
		{"group requires its ancestor", []Node{group("outer"), group("inner", in("outer"), needs("outer")), activity("a", in("inner"))}, true},
		{"activity requires its parent group", []Node{group("u"), activity("a", in("u"), needs("u"))}, true},
		{"cycle through group edges", []Node{
			group("u1"), activity("a", in("u1"), needs("b")),
			group("u2", needs("u1")), activity("b", in("u2")),
		}, true},
		{"group chain without a cycle", []Node{
			group("u1"), activity("a", in("u1")),
			group("u2", needs("u1")), activity("b", in("u2")),
			group("u3", needs("u2")), activity("c", in("u3")),
		}, false},
		{"sibling activities in one direction", []Node{group("u"), activity("a", in("u")), activity("b", in("u"), needs("a"))}, false},
		{"empty groups are satisfiable", []Node{group("x", needs("y")), group("y", needs("x"))}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := unsatisfiable(tc.nodes); got != tc.want {
				t.Fatalf("unsatisfiable = %v, want %v", got, tc.want)
			}
		})
	}
}
