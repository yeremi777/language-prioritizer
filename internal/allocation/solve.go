package allocation

import (
	"cmp"
	"math/big"
	"slices"
)

// bound says which limit, if any, held a row away from its unclamped share t × weight.
type bound int

const (
	free bound = iota
	atMin
	atMax
)

type event struct {
	at    *big.Rat
	slope *big.Rat
}

// solve returns each share of the smallest t ≥ 0 with sum(clamp(t × weight, lo, hi)) = need, given positive weights and sum(lo) ≤ need ≤ sum(hi).
func solve(weights []*big.Rat, lo, hi []int, need int) ([]*big.Rat, []bound) {
	value := new(big.Rat)
	var events []event
	for i, w := range weights {
		value.Add(value, ratOf(lo[i]))
		if lo[i] == hi[i] {
			continue
		}
		events = append(events,
			event{at: new(big.Rat).Quo(ratOf(lo[i]), w), slope: w},
			event{at: new(big.Rat).Quo(ratOf(hi[i]), w), slope: new(big.Rat).Neg(w)})
	}
	slices.SortFunc(events, func(a, b event) int { return a.at.Cmp(b.at) })

	target := ratOf(need)
	t, slope := new(big.Rat), new(big.Rat)
	for i := 0; value.Cmp(target) < 0; {
		if i == len(events) {
			panic("allocation: required units exceed the group capacity")
		}
		at := events[i].at
		if slope.Sign() > 0 {
			reached := new(big.Rat).Add(value, new(big.Rat).Mul(slope, new(big.Rat).Sub(at, t)))
			if reached.Cmp(target) >= 0 {
				t.Add(t, new(big.Rat).Quo(new(big.Rat).Sub(target, value), slope))
				break
			}
			value = reached
		}
		t = new(big.Rat).Set(at)
		for ; i < len(events) && events[i].at.Cmp(at) == 0; i++ {
			slope = new(big.Rat).Add(slope, events[i].slope)
		}
	}

	shares := make([]*big.Rat, len(weights))
	bounds := make([]bound, len(weights))
	for i, w := range weights {
		unclamped := new(big.Rat).Mul(t, w)
		switch {
		case unclamped.Cmp(ratOf(lo[i])) < 0:
			shares[i], bounds[i] = ratOf(lo[i]), atMin
		case unclamped.Cmp(ratOf(hi[i])) > 0:
			shares[i], bounds[i] = ratOf(hi[i]), atMax
		default:
			shares[i] = unclamped
		}
	}
	return shares, bounds
}

func ratOf(v int) *big.Rat { return new(big.Rat).SetInt64(int64(v)) }

type award struct {
	row       int
	remainder *big.Rat
}

// roundShares floors each share and hands the leftover units to the largest remainders, ties by language code.
func roundShares(shares []*big.Rat, codes []string, total int) (units, awarded []int) {
	units = make([]int, len(shares))
	awarded = make([]int, len(shares))
	var candidates []award
	left := total
	for i, x := range shares {
		floor := new(big.Int).Div(x.Num(), x.Denom())
		units[i] = int(floor.Int64())
		left -= units[i]
		if rem := new(big.Rat).Sub(x, new(big.Rat).SetInt(floor)); rem.Sign() > 0 {
			candidates = append(candidates, award{row: i, remainder: rem})
		}
	}
	slices.SortFunc(candidates, func(a, b award) int {
		return cmp.Or(b.remainder.Cmp(a.remainder), cmp.Compare(codes[a.row], codes[b.row]))
	})
	if left > len(candidates) {
		panic("allocation: fractional parts cannot cover the leftover units")
	}
	for _, c := range candidates[:left] {
		units[c.row]++
		awarded[c.row] = 1
	}
	return units, awarded
}
