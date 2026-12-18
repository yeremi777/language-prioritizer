package allocation

import (
	"errors"
	"math/big"
	"math/rand/v2"
	"slices"
	"testing"
)

var propertyCodes = []string{"ar-EG", "de-DE", "es-ES", "fr-FR", "ja-JP", "nl-NL", "yue-HK", "zh-CN"}

// randomInput builds a valid snapshot; allPositive keeps every weight above zero.
func randomInput(rng *rand.Rand, allPositive bool) Input {
	n := 1 + rng.IntN(4)
	unit := []int{1, 5, 15}[rng.IntN(3)]
	codes := slices.Clone(propertyCodes)
	rng.Shuffle(len(codes), func(i, j int) { codes[i], codes[j] = codes[j], codes[i] })
	rows := make([]row, n)
	for i := range rows {
		lo := rng.IntN(4) * unit / 2
		if rng.IntN(3) == 0 {
			lo = 0
		}
		var max, target *int
		if rng.IntN(2) == 0 {
			v := lo + rng.IntN(6)*unit/2
			max = &v
		}
		if rng.IntN(3) > 0 {
			hi := lo + 8*unit
			if max != nil {
				hi = *max
			}
			v := lo + rng.IntN(hi-lo+1)
			target = &v
		}
		if baseline := lo; allPositive {
			if target != nil {
				baseline = *target
			}
			if baseline == 0 {
				if max != nil && *max == 0 {
					max = nil
				}
				v := 1 + rng.IntN(60)
				if max != nil {
					v = min(v, *max)
				}
				target = &v
			}
		}
		r := lang(codes[i], lo, target, max).scored([]float64{0, 0.25, 0.5, 0.75, 1, rng.Float64()}[rng.IntN(6)])
		if rng.IntN(4) == 0 {
			r = r.modded([]float64{0, 0.5, 2, 3.75}[rng.IntN(4)])
		}
		rows[i] = r
	}
	in := build(rng.IntN(25*unit), unit, rows...)
	in.Participations = append(in.Participations, Participation{LanguageCode: codes[n], MinMinutes: 100000})
	return in
}

// skipConflict reports whether err is a feasibility conflict and fails the test on any other error.
func skipConflict(t *testing.T, err error) bool {
	t.Helper()
	if err == nil {
		return false
	}
	if errors.Is(err, ErrBoundsConflict) || errors.Is(err, ErrBudgetConflict) {
		return true
	}
	t.Fatalf("Allocate() error = %v", err)
	return true
}

func TestAllocationProperties(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	feasible := 0
	for range 3000 {
		in := randomInput(rng, false)
		res, err := Allocate(in)
		if skipConflict(t, err) {
			continue
		}
		feasible++
		checkInvariants(t, in, res)
		checkPermutation(t, rng, in, res)
	}
	if feasible < 1500 {
		t.Fatalf("only %d of 3000 generated inputs were feasible", feasible)
	}
}

func checkInvariants(t *testing.T, in Input, res Result) {
	t.Helper()
	u, q := in.UnitMinutes, in.BudgetMinutes/in.UnitMinutes
	sum, sumHi := 0, 0
	for i, l := range res.Allocations {
		p := in.Participations[i]
		sum += l.Minutes
		sumHi += expectedMaxUnits(p, u, q)
		if l.Minutes%u != 0 || l.Minutes < p.MinMinutes || l.Minutes < l.EffectiveMinUnits*u || l.Minutes > l.EffectiveMaxUnits*u {
			t.Fatalf("row %s minutes %d break unit or bounds in %+v", l.LanguageCode, l.Minutes, in)
		}
		if p.MaxMinutes != nil && l.Minutes > *p.MaxMinutes {
			t.Fatalf("row %s minutes %d exceed cap %d", l.LanguageCode, l.Minutes, *p.MaxMinutes)
		}
	}
	if want := min(q, sumHi) * u; sum != want || res.AllocatedMinutes != want {
		t.Fatalf("spent %d (reported %d), want %d for %+v", sum, res.AllocatedMinutes, want, in)
	}
	if res.AllocatedMinutes+res.UnallocatedMinutes != in.BudgetMinutes || res.Unallocated.SubUnitMinutes+res.Unallocated.CapacityMinutes != res.UnallocatedMinutes {
		t.Fatalf("balance does not add up: %+v", res)
	}
}

func expectedMaxUnits(p Participation, unit, q int) int {
	if p.MaxMinutes != nil {
		return min(*p.MaxMinutes/unit, q)
	}
	return q
}

func checkPermutation(t *testing.T, rng *rand.Rand, in Input, want Result) {
	t.Helper()
	shuffled := in
	shuffled.Participations = slices.Clone(in.Participations)
	shuffled.Scores = slices.Clone(in.Scores)
	rng.Shuffle(len(shuffled.Participations), func(i, j int) {
		shuffled.Participations[i], shuffled.Participations[j] = shuffled.Participations[j], shuffled.Participations[i]
	})
	rng.Shuffle(len(shuffled.Scores), func(i, j int) { shuffled.Scores[i], shuffled.Scores[j] = shuffled.Scores[j], shuffled.Scores[i] })
	got, err := Allocate(shuffled)
	if err != nil {
		t.Fatalf("Allocate(shuffled) error = %v", err)
	}
	for i := range want.Allocations {
		w, g := want.Allocations[i], got.Allocations[i]
		if w.LanguageCode != g.LanguageCode || w.Minutes != g.Minutes || w.Explanation != g.Explanation {
			t.Fatalf("shuffled input changed row %d:\nwant %+v\n got %+v", i, w, g)
		}
	}
}

func TestRoundingMinimizesSquaredDistance(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	checked := 0
	for range 3000 {
		in := randomInput(rng, false)
		res, err := Allocate(in)
		if skipConflict(t, err) || res.AllocatedMinutes/in.UnitMinutes > 14 {
			continue
		}
		checked++
		k := res.AllocatedMinutes / in.UnitMinutes
		order := make([]int, len(res.Allocations))
		for i := range order {
			order[i] = i
		}
		slices.SortFunc(order, func(a, b int) int {
			return compareCodes(res.Allocations[a].LanguageCode, res.Allocations[b].LanguageCode)
		})

		var best []int
		var bestCost *big.Rat
		vec := make([]int, len(order))
		var walk func(pos, left int)
		walk = func(pos, left int) {
			if pos == len(order) {
				if left != 0 {
					return
				}
				cost := new(big.Rat)
				for j, idx := range order {
					d := new(big.Rat).Sub(ratOf(vec[j]), res.Allocations[idx].ContinuousShare)
					cost.Add(cost, d.Mul(d, d))
				}
				if bestCost != nil && cost.Cmp(bestCost) > 0 {
					return
				}
				bestCost, best = cost, slices.Clone(vec)
				return
			}
			l := res.Allocations[order[pos]]
			for v := l.EffectiveMinUnits; v <= min(l.EffectiveMaxUnits, left); v++ {
				vec[pos] = v
				walk(pos+1, left-v)
			}
		}
		walk(0, k)
		for j, idx := range order {
			if got := res.Allocations[idx].Minutes / in.UnitMinutes; got != best[j] {
				t.Fatalf("units by code order = %v at row %d, want %v (cost %v) for %+v", got, j, best, bestCost, in)
			}
		}
	}
	if checked < 500 {
		t.Fatalf("only %d inputs were small enough to enumerate", checked)
	}
}

func compareCodes(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func TestSharesMatchDirectEvaluation(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6))
	checked := 0
	for range 2000 {
		in := randomInput(rng, true)
		res, err := Allocate(in)
		if skipConflict(t, err) {
			continue
		}
		checked++
		spend := res.AllocatedMinutes / in.UnitMinutes
		want := directShares(res.Allocations, spend)
		for i, l := range res.Allocations {
			if l.ContinuousShare.Cmp(want[i]) != 0 {
				t.Fatalf("share of %s = %v, want %v for %+v", l.LanguageCode, l.ContinuousShare, want[i], in)
			}
		}
	}
	if checked < 500 {
		t.Fatalf("only %d inputs were feasible", checked)
	}
}

func directShares(rows []Allocation, need int) []*big.Rat {
	clampedSum := func(t *big.Rat) *big.Rat {
		sum := new(big.Rat)
		for _, l := range rows {
			sum.Add(sum, clampRat(new(big.Rat).Mul(t, l.Weight), l.EffectiveMinUnits, l.EffectiveMaxUnits))
		}
		return sum
	}
	points := []*big.Rat{new(big.Rat)}
	for _, l := range rows {
		points = append(points, new(big.Rat).Quo(ratOf(l.EffectiveMinUnits), l.Weight), new(big.Rat).Quo(ratOf(l.EffectiveMaxUnits), l.Weight))
	}
	slices.SortFunc(points, func(a, b *big.Rat) int { return a.Cmp(b) })
	target := ratOf(need)
	t := new(big.Rat)
	for i, a := range points {
		if clampedSum(a).Cmp(target) >= 0 {
			t = a
			break
		}
		if i+1 < len(points) {
			b := points[i+1]
			fa, fb := clampedSum(a), clampedSum(b)
			if fb.Cmp(target) >= 0 {
				frac := new(big.Rat).Quo(new(big.Rat).Sub(target, fa), new(big.Rat).Sub(fb, fa))
				t = new(big.Rat).Add(a, frac.Mul(frac, new(big.Rat).Sub(b, a)))
				break
			}
		}
	}
	out := make([]*big.Rat, len(rows))
	for i, l := range rows {
		out[i] = clampRat(new(big.Rat).Mul(t, l.Weight), l.EffectiveMinUnits, l.EffectiveMaxUnits)
	}
	return out
}

func clampRat(x *big.Rat, lo, hi int) *big.Rat {
	if x.Cmp(ratOf(lo)) < 0 {
		return ratOf(lo)
	}
	if x.Cmp(ratOf(hi)) > 0 {
		return ratOf(hi)
	}
	return x
}
