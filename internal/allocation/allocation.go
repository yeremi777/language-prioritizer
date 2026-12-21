package allocation

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/yeremi777/language-prioritizer/internal/scoring"
)

const AlgorithmVersion = "1"

var (
	ErrInvalidInput   = errors.New("invalid allocation input")
	ErrBoundsConflict = errors.New("weekly bounds conflict")
	ErrBudgetConflict = errors.New("weekly budget conflict")
)

// Reason is the stable machine-readable code for why a row received its minutes.
type Reason string

const (
	ReasonProtectedMinimum    Reason = "PROTECTED_MINIMUM"
	ReasonAllocationCapped    Reason = "ALLOCATION_CAPPED"
	ReasonEqualWeightFallback Reason = "EQUAL_WEIGHT_FALLBACK"
	ReasonRemainderAward      Reason = "REMAINDER_AWARD"
)

type BaselineSource string

const (
	BaselineTarget  BaselineSource = "target"
	BaselineMinimum BaselineSource = "minimum"
)

type Policy struct {
	Version string
}

func DefaultPolicy() Policy { return Policy{Version: "default-1"} }

// Participation is one learner language with its weekly minute settings; nil target, maximum and modifier mean MinMinutes, uncapped and 1.
type Participation struct {
	LanguageCode     string
	Active           bool
	Rank             int
	MinMinutes       int
	TargetMinutes    *int
	MaxMinutes       *int
	PriorityModifier *float64
}

type Input struct {
	LearnerID      string
	WeekStart      scoring.Date
	BudgetMinutes  int
	UnitMinutes    int
	Participations []Participation
	Scores         []scoring.Result
	Policy         Policy
}

// InputError names the field, and the language when one applies, that failed validation.
type InputError struct {
	Field        string
	LanguageCode string
	Message      string
}

func (e *InputError) Error() string {
	if e.LanguageCode != "" {
		return fmt.Sprintf("%v: %s for %s: %s", ErrInvalidInput, e.Field, e.LanguageCode, e.Message)
	}
	return fmt.Sprintf("%v: %s: %s", ErrInvalidInput, e.Field, e.Message)
}

func (e *InputError) Unwrap() error { return ErrInvalidInput }

// BoundsConflictRow is one language whose rounded maximum falls below its rounded minimum.
type BoundsConflictRow struct {
	LanguageCode      string
	MinMinutes        int
	MaxMinutes        int
	UnitMinutes       int
	RoundedMinMinutes *big.Int
	RoundedMaxMinutes int
}

// BoundsConflict lists every language whose rounded bounds cross, in language code order.
type BoundsConflict struct{ Rows []BoundsConflictRow }

func (e *BoundsConflict) Error() string {
	return fmt.Sprintf("%v: %d language(s) have a rounded maximum below the rounded minimum", ErrBoundsConflict, len(e.Rows))
}

func (e *BoundsConflict) Unwrap() error { return ErrBoundsConflict }

// BudgetConflict reports rounded minima that exceed the spendable budget.
type BudgetConflict struct {
	// AvailableMinutes is the spendable whole-unit part of the budget.
	AvailableMinutes int
	RequiredMinutes  *big.Int
	ShortfallMinutes *big.Int
}

func (e *BudgetConflict) Error() string {
	return fmt.Sprintf("%v: %v minutes required, %d available", ErrBudgetConflict, e.RequiredMinutes, e.AvailableMinutes)
}

func (e *BudgetConflict) Unwrap() error { return ErrBudgetConflict }

// Unallocated splits the minutes left over by cause.
type Unallocated struct {
	SubUnitMinutes           int `json:"sub_unit_minutes"`
	CapacityMinutes          int `json:"capacity_minutes"`
	NoActiveLanguagesMinutes int `json:"no_active_languages_minutes"`
}

// Allocation is one active language's minutes with the values behind them.
type Allocation struct {
	LanguageCode      string         `json:"language_code"`
	Rank              int            `json:"rank"`
	Score             float64        `json:"score"`
	MinMinutes        int            `json:"min_minutes"`
	TargetMinutes     *int           `json:"target_minutes"`
	MaxMinutes        *int           `json:"max_minutes"`
	BaselineSource    BaselineSource `json:"baseline_source"`
	EffectiveMinUnits int            `json:"effective_min_units"`
	EffectiveMaxUnits int            `json:"effective_max_units"`
	Weight            *big.Rat       `json:"weight"`
	ContinuousShare   *big.Rat       `json:"continuous_share"`
	AwardedUnits      int            `json:"awarded_units"`
	Minutes           int            `json:"minutes"`
	Reasons           []Reason       `json:"reasons"`
	Explanation       string         `json:"explanation"`
}

type Result struct {
	LearnerID          string       `json:"learner_id"`
	WeekStart          scoring.Date `json:"week_start"`
	AlgorithmVersion   string       `json:"algorithm_version"`
	PolicyVersion      string       `json:"policy_version"`
	BudgetMinutes      int          `json:"budget_minutes"`
	UnitMinutes        int          `json:"unit_minutes"`
	AllocatedMinutes   int          `json:"allocated_minutes"`
	UnallocatedMinutes int          `json:"unallocated_minutes"`
	Unallocated        Unallocated  `json:"unallocated"`
	Allocations        []Allocation `json:"allocations"`
}

// claim is one active language with its unit bounds and weight.
type claim struct {
	entry
	baseline    int
	source      BaselineSource
	lo, hi      int
	configuredH bool
	weight      *big.Rat
}

func Allocate(in Input) (Result, error) {
	entries, err := in.validate()
	if err != nil {
		return Result{}, err
	}
	res := Result{
		LearnerID: in.LearnerID, WeekStart: in.WeekStart,
		AlgorithmVersion: AlgorithmVersion, PolicyVersion: in.Policy.Version,
		BudgetMinutes: in.BudgetMinutes, UnitMinutes: in.UnitMinutes,
		UnallocatedMinutes: in.BudgetMinutes,
	}
	if len(entries) == 0 {
		res.Unallocated.NoActiveLanguagesMinutes = in.BudgetMinutes
		return res, nil
	}
	units := in.BudgetMinutes / in.UnitMinutes
	rows, err := newRows(entries, in.UnitMinutes, units)
	if err != nil {
		return Result{}, err
	}
	spend := spendableUnits(rows, units)
	shares, bounds, fallback := distribute(rows, spend)
	codes := make([]string, len(rows))
	for i, r := range rows {
		codes[i] = r.LanguageCode
	}
	final, awarded := roundShares(shares, codes, spend)

	res.AllocatedMinutes = spend * in.UnitMinutes
	res.UnallocatedMinutes = in.BudgetMinutes - res.AllocatedMinutes
	res.Unallocated.SubUnitMinutes = in.BudgetMinutes % in.UnitMinutes
	res.Unallocated.CapacityMinutes = (units - spend) * in.UnitMinutes
	for i, r := range rows {
		l := Allocation{
			LanguageCode: r.LanguageCode, Rank: r.Rank, Score: r.score,
			MinMinutes: r.MinMinutes, TargetMinutes: copyOf(r.TargetMinutes), MaxMinutes: copyOf(r.MaxMinutes),
			BaselineSource: r.source, EffectiveMinUnits: r.lo, EffectiveMaxUnits: r.hi,
			Weight: r.weight, ContinuousShare: shares[i],
			AwardedUnits: awarded[i], Minutes: final[i] * in.UnitMinutes,
		}
		l.Reasons = reasons(r, shares[i], bounds[i], fallback[i], awarded[i] > 0, spend < units)
		l.Explanation = explain(r, l, spend, in.UnitMinutes)
		res.Allocations = append(res.Allocations, l)
	}
	return res, nil
}

// newRows converts raw minutes to unit bounds and weights, and rejects bounds that cannot be met.
func newRows(entries []entry, unit, units int) ([]claim, error) {
	rows := make([]claim, len(entries))
	var crossed []BoundsConflictRow
	requiredUnits := new(big.Int)
	for i, e := range entries {
		r := claim{entry: e, baseline: e.MinMinutes, source: BaselineMinimum, lo: ceilDiv(e.MinMinutes, unit), hi: units}
		if e.TargetMinutes != nil {
			r.baseline, r.source = *e.TargetMinutes, BaselineTarget
		}
		if e.MaxMinutes != nil {
			configured := *e.MaxMinutes / unit
			if configured < r.lo {
				crossed = append(crossed, BoundsConflictRow{
					LanguageCode: e.LanguageCode, MinMinutes: e.MinMinutes, MaxMinutes: *e.MaxMinutes, UnitMinutes: unit,
					RoundedMinMinutes: new(big.Int).Mul(big.NewInt(int64(r.lo)), big.NewInt(int64(unit))),
					RoundedMaxMinutes: configured * unit,
				})
			}
			if configured <= units {
				r.hi, r.configuredH = configured, true
			}
		}
		r.weight = weightOf(r.baseline, e.PriorityModifier, e.score)
		requiredUnits.Add(requiredUnits, big.NewInt(int64(r.lo)))
		rows[i] = r
	}
	if len(crossed) > 0 {
		slices.SortFunc(crossed, func(a, b BoundsConflictRow) int { return strings.Compare(a.LanguageCode, b.LanguageCode) })
		return nil, &BoundsConflict{Rows: crossed}
	}
	if requiredUnits.Cmp(big.NewInt(int64(units))) > 0 {
		required := new(big.Int).Mul(requiredUnits, big.NewInt(int64(unit)))
		available := units * unit
		return nil, &BudgetConflict{
			AvailableMinutes: available, RequiredMinutes: required,
			ShortfallMinutes: new(big.Int).Sub(required, big.NewInt(int64(available))),
		}
	}
	return rows, nil
}

// ceilDiv is ⌈a / b⌉ for a ≥ 0 and b > 0 without forming a + b.
func ceilDiv(a, b int) int {
	if a%b == 0 {
		return a / b
	}
	return a/b + 1
}

// weightOf is baseline × (1 + modifier × score) with each float64 converted once to an exact rational.
func weightOf(baseline int, modifier *float64, score float64) *big.Rat {
	m := new(big.Rat).SetInt64(1)
	if modifier != nil {
		m.SetFloat64(*modifier)
	}
	boost := new(big.Rat).Mul(m, new(big.Rat).SetFloat64(score))
	boost.Add(boost, ratOf(1))
	return boost.Mul(boost, ratOf(baseline))
}

func spendableUnits(rows []claim, units int) int {
	total := 0
	for _, r := range rows {
		total = saturatingAdd(total, r.hi)
	}
	return min(units, total)
}

func saturatingAdd(a, b int) int {
	if a > math.MaxInt-b {
		return math.MaxInt
	}
	return a + b
}

// distribute returns each row's continuous share, the bound that held it and whether equal weights set it.
func distribute(rows []claim, spend int) (shares []*big.Rat, bounds []bound, fallback []bool) {
	shares = make([]*big.Rat, len(rows))
	bounds = make([]bound, len(rows))
	fallback = make([]bool, len(rows))
	var positive, zero []int
	positiveMax := 0
	for i, r := range rows {
		shares[i] = ratOf(r.lo)
		if r.weight.Sign() > 0 {
			positive = append(positive, i)
			positiveMax = saturatingAdd(positiveMax, r.hi)
		} else {
			zero = append(zero, i)
		}
	}
	if len(positive) > 0 {
		need := min(positiveMax, spend)
		weights := make([]*big.Rat, len(positive))
		lo, hi := make([]int, len(positive)), make([]int, len(positive))
		for j, i := range positive {
			weights[j], lo[j], hi[j] = rows[i].weight, rows[i].lo, rows[i].hi
		}
		got, held := solve(weights, lo, hi, need)
		for j, i := range positive {
			shares[i], bounds[i] = got[j], held[j]
		}
	}
	if spend > positiveMax {
		for _, i := range positive {
			bounds[i] = atMax
		}
		weights := make([]*big.Rat, len(zero))
		lo, hi := make([]int, len(zero)), make([]int, len(zero))
		for j, i := range zero {
			weights[j], lo[j], hi[j] = ratOf(1), rows[i].lo, rows[i].hi
		}
		got, held := solve(weights, lo, hi, spend-positiveMax)
		for j, i := range zero {
			shares[i], bounds[i], fallback[i] = got[j], held[j], true
		}
	}
	return shares, bounds, fallback
}

func reasons(r claim, share *big.Rat, held bound, fallback, awarded, capacityLeft bool) []Reason {
	var out []Reason
	if held == atMin {
		out = append(out, ReasonProtectedMinimum)
	}
	if r.configuredH && share.Cmp(ratOf(r.hi)) == 0 && (held == atMax || capacityLeft) {
		out = append(out, ReasonAllocationCapped)
	}
	if fallback {
		out = append(out, ReasonEqualWeightFallback)
	}
	if awarded {
		out = append(out, ReasonRemainderAward)
	}
	return out
}

func explain(r claim, l Allocation, spend, unit int) string {
	modifier := 1.0
	if r.PriorityModifier != nil {
		modifier = *r.PriorityModifier
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d min were allocated from a share of %s of %d spent units of %d min. ", l.Minutes, formatRat(l.ContinuousShare), spend, unit)
	if r.source == BaselineTarget {
		fmt.Fprintf(&b, "The weight of %s came from the target of %d min", formatRat(l.Weight), r.baseline)
	} else {
		fmt.Fprintf(&b, "The weight of %s came from the minimum of %d min because no target is set", formatRat(l.Weight), r.baseline)
	}
	fmt.Fprintf(&b, ", score %s and modifier %s.", formatFloat(r.score), formatFloat(modifier))
	for _, reason := range l.Reasons {
		switch reason {
		case ReasonProtectedMinimum:
			fmt.Fprintf(&b, " The protected minimum of %d min was applied.", r.MinMinutes)
		case ReasonAllocationCapped:
			fmt.Fprintf(&b, " The cap of %d min was applied.", *r.MaxMinutes)
		case ReasonEqualWeightFallback:
			b.WriteString(" Equal weights were used because no positive weight remained.")
		case ReasonRemainderAward:
			b.WriteString(" One unit was awarded by largest remainder.")
		}
	}
	return b.String()
}

func formatFloat(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }

func copyOf(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// formatRat prints an integer as is and any other value rounded to three decimals without trailing zeros.
func formatRat(x *big.Rat) string {
	if x.IsInt() {
		return x.Num().String()
	}
	return strings.TrimSuffix(strings.TrimRight(x.FloatString(3), "0"), ".")
}
