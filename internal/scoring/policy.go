package scoring

import "fmt"

const AlgorithmVersion = "1"

type Weights struct {
	StrategicPriority float64
	TargetDeficit     float64
	MilestoneUrgency  float64
	SkillGap          float64
	Neglect           float64
}

type Policy struct {
	Version        string
	Weights        Weights
	LookbackWeeks  int
	HorizonDays    int
	NeglectCapDays int
}

func DefaultPolicy() Policy {
	return Policy{
		Version:        "default-1",
		Weights:        Weights{StrategicPriority: 30, TargetDeficit: 25, MilestoneUrgency: 15, SkillGap: 20, Neglect: 10},
		LookbackWeeks:  4,
		HorizonDays:    28,
		NeglectCapDays: 28,
	}
}

func (p Policy) validate() error {
	if p.Version == "" {
		return fmt.Errorf("%w: version is empty", ErrInvalidPolicy)
	}
	for _, w := range []struct {
		name  string
		value float64
	}{
		{"strategic priority", p.Weights.StrategicPriority}, {"target deficit", p.Weights.TargetDeficit}, {"milestone urgency", p.Weights.MilestoneUrgency},
		{"skill gap", p.Weights.SkillGap}, {"neglect", p.Weights.Neglect},
	} {
		if !finite(w.value) || w.value < 0 {
			return fmt.Errorf("%w: %s weight must be finite and nonnegative", ErrInvalidPolicy, w.name)
		}
	}
	if !finite(p.Weights.sum()) {
		return fmt.Errorf("%w: weights must have a finite sum", ErrInvalidPolicy)
	}
	if p.Weights.StrategicPriority <= 0 {
		return fmt.Errorf("%w: strategic priority weight must be positive", ErrInvalidPolicy)
	}
	if p.LookbackWeeks <= 0 || p.HorizonDays <= 0 || p.NeglectCapDays <= 0 {
		return fmt.Errorf("%w: lookback, horizon and cap must be positive", ErrInvalidPolicy)
	}
	return nil
}

func (w Weights) sum() float64 {
	return w.StrategicPriority + w.TargetDeficit + w.MilestoneUrgency + w.SkillGap + w.Neglect
}

func (w Weights) normalized() Weights {
	sum := w.sum()
	return Weights{w.StrategicPriority / sum, w.TargetDeficit / sum, w.MilestoneUrgency / sum, w.SkillGap / sum, w.Neglect / sum}
}
