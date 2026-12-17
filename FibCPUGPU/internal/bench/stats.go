package bench

import (
	"math"
	"slices"
)

// MetricStats summarizes latency samples in milliseconds using canonical schema_version=1 keys.
type MetricStats struct {
	Min    float64 `json:"min"`
	Median float64 `json:"median"`
	P95    float64 `json:"p95"`
	Max    float64 `json:"max"`
}

// SampleStats summarizes sample dispersion in milliseconds for internal ABBA scoring.
type SampleStats struct {
	Count    int     `json:"count"`
	MinMS    float64 `json:"min_ms"`
	MedianMS float64 `json:"median_ms"`
	MeanMS   float64 `json:"mean_ms"`
	P95MS    float64 `json:"p95_ms"`
	MaxMS    float64 `json:"max_ms"`
	StddevMS float64 `json:"stddev_ms"`
}

// ToMetricStats projects SampleStats into canonical schema_version=1 {min, median, p95, max} summary.
func (s SampleStats) ToMetricStats() MetricStats {
	return MetricStats{
		Min:    round3(s.MinMS),
		Median: round3(s.MedianMS),
		P95:    round3(s.P95MS),
		Max:    round3(s.MaxMS),
	}
}

// ABBAResult compares candidate A and candidate B across interleaved 3-round ABBA runs.
type ABBAResult struct {
	LabelA          string      `json:"label_a"`
	LabelB          string      `json:"label_b"`
	Rounds          int         `json:"rounds"`
	Sequence        []string    `json:"sequence"`
	SamplesAMS      []float64   `json:"samples_a_ms"`
	SamplesBMS      []float64   `json:"samples_b_ms"`
	StatsA          SampleStats `json:"stats_a"`
	StatsB          SampleStats `json:"stats_b"`
	GainPct         float64     `json:"gain_pct"`
	Stability       float64     `json:"stability"`
	Decisiveness    float64     `json:"decisiveness"`
	ConfidenceScore float64     `json:"confidence_score"`
	Winner          string      `json:"winner"`
}

// ComputeStats calculates min, median, mean, p95, max, and population stddev over ms samples.
func ComputeStats(samples []float64) SampleStats {
	n := len(samples)
	if n == 0 {
		return SampleStats{}
	}
	sorted := make([]float64, n)
	copy(sorted, samples)
	slices.Sort(sorted)

	var sum float64
	for _, v := range sorted {
		sum += v
	}
	mean := sum / float64(n)

	var sqDiffSum float64
	for _, v := range sorted {
		d := v - mean
		sqDiffSum += d * d
	}

	return SampleStats{
		Count:    n,
		MinMS:    sorted[0],
		MedianMS: percentileSorted(sorted, 0.50),
		MeanMS:   mean,
		P95MS:    percentileSorted(sorted, 0.95),
		MaxMS:    sorted[n-1],
		StddevMS: math.Sqrt(sqDiffSum / float64(n)),
	}
}

func percentileSorted(sorted []float64, q float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n == 1 {
		return sorted[0]
	}
	pos := q * float64(n-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return sorted[lo]
	}
	frac := pos - float64(lo)
	return sorted[lo]*(1.0-frac) + sorted[hi]*frac
}

// ScoreABBA computes stability, decisiveness, and stability * decisiveness in [0, 1].
func ScoreABBA(statsA, statsB SampleStats) (stability, decisiveness, confidence float64) {
	if statsA.Count == 0 || statsB.Count == 0 {
		return 0, 0, 0
	}
	var cvA, cvB float64
	if statsA.MeanMS > 0 {
		cvA = statsA.StddevMS / statsA.MeanMS
	}
	if statsB.MeanMS > 0 {
		cvB = statsB.StddevMS / statsB.MeanMS
	}
	stability = clamp01(1.0 / (1.0 + math.Max(cvA, cvB)))

	delta := math.Abs(statsA.MedianMS - statsB.MedianMS)
	if delta > 0 {
		noise := statsA.StddevMS + statsB.StddevMS
		decisiveness = clamp01(delta / (delta + noise))
	}
	stability = round4(stability)
	decisiveness = round4(decisiveness)
	confidence = round4(stability * decisiveness)
	return stability, decisiveness, confidence
}

// CompareABBA builds a statistical ABBA comparison result where positive GainPct means B is faster than A.
func CompareABBA(labelA, labelB string, sequence []string, samplesA, samplesB []float64) ABBAResult {
	statsA := ComputeStats(samplesA)
	statsB := ComputeStats(samplesB)

	var gainPct float64
	if statsA.MedianMS > 0 {
		gainPct = ((statsA.MedianMS - statsB.MedianMS) / statsA.MedianMS) * 100.0
	}
	stability, decisiveness, confidence := ScoreABBA(statsA, statsB)

	winner := labelA
	if statsB.Count > 0 && (statsA.Count == 0 || (statsB.MedianMS < statsA.MedianMS && gainPct > 0)) {
		winner = labelB
	}
	seqCopy := slices.Clone(sequence)
	aCopy := slices.Clone(samplesA)
	bCopy := slices.Clone(samplesB)
	rounds := len(seqCopy) / 4
	if rounds == 0 && len(seqCopy) > 0 {
		rounds = 1
	}

	return ABBAResult{
		LabelA:          labelA,
		LabelB:          labelB,
		Rounds:          rounds,
		Sequence:        seqCopy,
		SamplesAMS:      aCopy,
		SamplesBMS:      bCopy,
		StatsA:          statsA,
		StatsB:          statsB,
		GainPct:         gainPct,
		Stability:       stability,
		Decisiveness:    decisiveness,
		ConfidenceScore: confidence,
		Winner:          winner,
	}
}

func clamp01(v float64) float64 {
	return min(max(v, 0.0), 1.0)
}

func round3(v float64) float64 {
	return math.Round(v*1000.0) / 1000.0
}

func round4(v float64) float64 {
	return math.Round(v*10000.0) / 10000.0
}
