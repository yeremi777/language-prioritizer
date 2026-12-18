# Weekly language allocation

## Goal

Assign one learner’s structured study budget for one planning week to active languages. Return integer minutes per language and account for every minute left over. The contract refines the [foundation allocation rules](0000-init.md), using [learner inputs](0002-learner-inputs.md) and [priority scores](0004-priority-scoring.md).

## Non-goals

Scheduling owns study days, session lengths, activity selection and unscheduled minutes. Allocation owns weekly totals even when a path has no eligible activity. Plan preview, persistence, HTTP endpoints and score calculation belong to their respective work items.

## Acceptance criteria

1. **Inputs and identity.** Use a pure backend operation over the effective weekly budget, allocation unit, participations, corresponding scores and versioned policy for the same learner and week. Filter to active participations. Require one score per active language, matched by catalogue code, with matching saved rank. Reject missing, duplicate or unmatched score rows, duplicate active codes and ranks outside a permutation of 1 through the active count. Return active rows in saved rank order, including zero allocations. The database uses language code as its primary key. Use ascending byte order of that code for ties.

2. **Bounds and invalid inputs.** Budget and weekly minute settings are nonnegative integers. Unit size is a positive integer. Require minimum ≤ maximum and each supplied target within the supplied bounds. The default minimum is zero. Reject nonfinite or out-of-range scores (valid range 0–1) and nonfinite or negative priority modifiers. Invalid input identifies the offending field and language when applicable. Check raw inputs before unit conversion. Use overflow-safe arithmetic, including for ceiling division, sums and products.

3. **Feasibility.** For budget B and unit u, spend at most Q = floor(B/u) units. For each language, L = ceil(minimum/u). A configured maximum gives H = floor(maximum/u). First report each configured H < L as a bounds conflict, with code, raw bounds, unit and rounded bounds. Otherwise, if sum(L) > Q, report a budget conflict with available minutes, required rounded minimum minutes and shortfall. A conflict returns no partial allocation. After feasibility checks, cap each H at Q and use Q for an absent maximum. Spend exactly K = min(Q, sum(H)) units. An empty active set returns zero allocated minutes and the whole budget unallocated.

4. **Targets and priority.** Use the configured target in minutes as the baseline. For a blank target, use the raw protected minimum and identify that fallback in the explanation. Preserve an explicit zero. With modifier m (default 1) and the unrounded score s from 0004, use weight w = baseline × (1 + m × s). The multiplier lies between 1 and 1 + m. A zero modifier disables the score adjustment. Targets are soft. Equal scores preserve target proportions wherever bounds and whole units permit. Use the exact numeric value of each input throughout the allocation. For Go float64 score or modifier inputs, convert once to an exact rational before multiplication. Go supplies this conversion in its standard library. [Go math/big.Rat.SetFloat64](https://pkg.go.dev/math/big#Rat.SetFloat64)

5. **Continuous shares in allocation units.** Hold zero-weight rows at L. For positive weights solve xᵢ = clamp(t × wᵢ, Lᵢ, Hᵢ), choosing a common nonnegative t. The required sum for these rows is the smaller of their combined H and K minus the zero-weight minima. If units remain after all positive weights reach H, hold those rows fixed and solve for the zero-weight rows with equal weights of one and their original bounds. With only zero weights, use that equal-weight solve for the whole budget. Equal weights apply to each row’s total share.

   Solve each nonempty group by sweeping its sorted distinct breakpoints Lᵢ/wᵢ and Hᵢ/wᵢ from t = 0. Between adjacent points the sum is linear with slope equal to the sum of free weights. Process simultaneous events together. At the first interval containing the required sum, use exact linear interpolation. At an exact endpoint or plateau use the first point attaining the sum. This gives the bounded shares even when one language is at its minimum and another reaches its cap. A sorted slope sweep takes O(n log n) comparisons and does not iterate over budget minutes.

6. **Whole units.** Floor each continuous share. Award the remaining K − sum(floors) units, one each, to rows with positive fractional remainder in descending remainder order. Break exact ties by language code. Multiply by u to obtain minutes. Integer bounds ensure that both the floor and ceiling of each share are feasible. The fractional parts sum to the number of awards, so the result spends exactly K units. Reordering input rows must reproduce the result and explanations. A larger budget triggers a fresh calculation and can shift a remainder award away from a language. This is a known property of largest-remainder rounding. [U.S. Census Bureau, Hamilton method](https://www.census.gov/topics/public-sector/congressional-apportionment/about/historical-perspective.html)

7. **Result and handoff.** Include learner, week, allocation algorithm and policy versions, budget, unit, allocated and unallocated minutes. For each row return code, saved rank, score, raw bounds and nullable target, baseline source, effective bounds, weight, continuous share, rounding award and final minutes. Include stable reason codes and a human explanation grounded in those values. Identify a binding positive minimum, a binding configured cap, equal-weight fallback and a remainder award when applicable. Use the PRD codes PROTECTED_MINIMUM and ALLOCATION_CAPPED for the first two. Report the budget remainder B mod u separately from the whole units left for lack of capacity, (Q − K) × u. For an empty set attribute the entire balance once to no active languages. In every success, allocated plus unallocated equals B. The scheduler consumes the final per-language minutes and accounts separately for allocated minutes it cannot place.

## Acceptance examples

Unless stated, use 15-minute units, equal scores, zero minima and no configured caps. Language order in tie examples is ascending catalogue code.

| Case | Expected result |
|---|---|
| Budget 270, targets 90/90/45/45 | Allocate 90/90/45/45. |
| Budget 180, Dutch minimum 30 with a blank target, Japanese target 90 | Baselines 30/90. Allocate 45/135. If Dutch instead has minimum zero and an explicit zero target, allocate 0/180. |
| Budget 120, equal positive targets, scores 1 and 0 | Default modifier yields weights in a 2-to-1 ratio. Shares of 5⅓ and 2⅔ units give 75/45 minutes. Modifier zero gives 60/60. |
| Budget 90, equal targets of 15 except the first row has a blank target and minimum 45; second row has cap 15 | Weights 45/15/15. Allocate 60/15/15. |
| Budget 90, effective weights 1/1/1, minimum 45 on first, cap 15 on second | With equal weights the bounded solve gives 45/15/30. A valid input giving these weight ratios uses targets 45/15/45, scores 0/1/0 and modifier 2. |
| Budget 15, equal targets, Dutch ranked first and Japanese second | Japanese (ja-JP) wins the tied unit ahead of Dutch (nl-NL). Return Dutch first with zero. |
| Budget 75, three zero targets, first cap 15 | Equal-weight fallback gives 15/30/30. With budget 90, two rows, targets 0/30 and second cap 30, allocate 60/30. |
| Budget 67, two maxima of 20 | Allocate 15/15. Explain 7 sub-unit minutes and 30 minutes beyond capacity. |
| Minimum 16 and maximum 29 | Rounded bounds are 30 and 15. Return a bounds conflict. |
| Budget 45, two minima of 16 | The rounded minima require 60. Return a budget conflict with a 15-minute shortfall. |
| Budget 10, active languages with zero minima | Every active row receives zero. All 10 minutes remain. At budget zero the unallocated balance is also zero. |
| Japanese receives 90 and its selected path is empty | Return the full 90. Scheduling can subsequently report 90 unscheduled minutes. |

## Design choice

Apply weights to the whole spendable week. Reserving minima and then dividing the balance by the same weights would count a minimum twice when it already serves as the baseline. For the 180-minute example this would give continuous totals of 67.5/112.5. Funding all targets before considering scores would remove the score’s effect whenever targets already consume the budget. Whole-week weighting meets the foundation requirement while letting a learner protect specific minutes with a minimum.

## Verification

At implementation, run the fixtures as table-driven Go tests. Include empty and inactive-only inputs, invalid joins, invalid policy, rounded conflicts, permuted inputs, a tied remainder and two distinct scores close enough to have the same display value. Exercise large supported minute values. For generated feasible snapshots check unit alignment, every bound, conservation, maximum spend, exclusion of inactive languages and identical results after input permutation. For small budgets enumerate feasible integer vectors summing to K and check that the output minimizes squared distance to the exact continuous shares, breaking equal costs in favor of earlier language codes. Compare continuous shares to direct evaluation of the clamped sum on each breakpoint interval. Run the repository checks after the allocator exists.

~~~sh
make test
make vet
go test -race ./...
~~~
