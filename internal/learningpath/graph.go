package learningpath

import (
	"slices"
	"sort"

	"github.com/yeremi777/language-prioritizer/internal/httpx"
)

type index struct {
	byID     map[string]Node
	children map[string][]string
}

func newIndex(nodes []Node) index {
	x := index{byID: make(map[string]Node, len(nodes)), children: map[string][]string{}}
	for _, n := range nodes {
		x.byID[n.ID] = n
		if n.ParentID != nil {
			x.children[*n.ParentID] = append(x.children[*n.ParentID], n.ID)
		}
	}
	return x
}

func (x index) effectivelyArchived(id string) bool {
	for n, ok := x.byID[id]; ok; n, ok = x.byID[*n.ParentID] {
		if n.Archived {
			return true
		}
		if n.ParentID == nil {
			break
		}
	}
	return false
}

func (x index) complete(id string) bool {
	n, ok := x.byID[id]
	if !ok {
		return false
	}
	if x.effectivelyArchived(id) {
		return true
	}
	if !n.Type.IsGroup() {
		return n.CompletedAt != nil
	}
	for _, childID := range x.children[id] {
		child := x.byID[childID]
		switch {
		case child.Archived:
		case child.Type.IsGroup():
			if !x.complete(childID) {
				return false
			}
		case !child.Optional && child.CompletedAt == nil:
			return false
		}
	}
	return true
}

func (x index) eligible(id string) bool {
	n := x.byID[id]
	if n.Type.IsGroup() || x.effectivelyArchived(id) || (n.CompletedAt != nil && !n.Repeatable) {
		return false
	}
	for cur, ok := n, true; ok; cur, ok = x.parent(cur) {
		for _, prerequisite := range cur.PrerequisiteIDs {
			if !x.complete(prerequisite) {
				return false
			}
		}
	}
	return true
}

func (x index) parent(n Node) (Node, bool) {
	if n.ParentID == nil {
		return Node{}, false
	}
	parent, ok := x.byID[*n.ParentID]
	return parent, ok
}

func treeOrder(nodes []Node) []Node {
	byParent := map[string][]Node{}
	for _, n := range nodes {
		key := ""
		if n.ParentID != nil {
			key = *n.ParentID
		}
		byParent[key] = append(byParent[key], n)
	}
	for _, siblings := range byParent {
		sort.Slice(siblings, func(i, j int) bool {
			a, b := siblings[i], siblings[j]
			if a.Position != b.Position {
				return a.Position < b.Position
			}
			if !a.createdAt.Equal(b.createdAt) {
				return a.createdAt.Before(b.createdAt)
			}
			return a.ID < b.ID
		})
	}
	ordered := make([]Node, 0, len(nodes))
	var visit func(key string)
	visit = func(key string) {
		for _, n := range byParent[key] {
			ordered = append(ordered, n)
			visit(n.ID)
		}
	}
	visit("")
	return ordered
}

func withEligibility(nodes []Node) []Node {
	x := newIndex(nodes)
	out := slices.Clone(nodes)
	for i := range out {
		out[i].Eligible = x.eligible(out[i].ID)
	}
	return out
}

func checkParent(nodes []Node, n Node) error {
	if n.ParentID == nil {
		return nil
	}
	x := newIndex(nodes)
	parent, ok := x.byID[*n.ParentID]
	if !ok || !parent.Type.IsGroup() {
		return httpx.Invalid(httpx.NewFieldError("parent_id", "Must be a group of the same path."))
	}
	for cur, ok := parent, true; ok; cur, ok = x.parent(cur) {
		if cur.ID == n.ID {
			return httpx.Invalid(httpx.NewFieldError("parent_id", "Must not be the node itself or one of its descendants."))
		}
	}
	return nil
}

func unsatisfiable(nodes []Node) bool {
	position := make(map[string]int, len(nodes))
	for i, n := range nodes {
		position[n.ID] = i
	}
	started, completed := func(i int) int { return 2 * i }, func(i int) int { return 2*i + 1 }
	requires := make([][]int, 2*len(nodes))
	for i, n := range nodes {
		if n.ParentID != nil {
			if p, ok := position[*n.ParentID]; ok {
				requires[started(i)] = append(requires[started(i)], started(p))
				requires[completed(p)] = append(requires[completed(p)], completed(i))
			}
		}
		if !n.Type.IsGroup() {
			requires[completed(i)] = append(requires[completed(i)], started(i))
		}
		for _, prerequisite := range n.PrerequisiteIDs {
			if p, ok := position[prerequisite]; ok {
				requires[started(i)] = append(requires[started(i)], completed(p))
			}
		}
	}
	const (
		unvisited = iota
		visiting
		finished
	)
	state := make([]int, len(requires))
	var cyclic func(v int) bool
	cyclic = func(v int) bool {
		state[v] = visiting
		for _, w := range requires[v] {
			if state[w] == visiting || (state[w] == unvisited && cyclic(w)) {
				return true
			}
		}
		state[v] = finished
		return false
	}
	for v := range requires {
		if state[v] == unvisited && cyclic(v) {
			return true
		}
	}
	return false
}
