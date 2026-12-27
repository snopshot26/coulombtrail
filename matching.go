package coulombtrail

import "math"

// Relative errors use the larger measurement, just like the tolerance checks.
// Inputs are positive durations, excess amplitudes or periods.
func relativeError(x, y float64) float64 { return math.Abs(x-y) / max(x, y) }

func (g *train) distance(width, amplitude float64, byAmplitude bool) float64 {
	if !closeTo(g.width, width, .15) {
		return math.Inf(1)
	}
	d := relativeError(g.width, width)
	if byAmplitude {
		// Integrating and dividing by duration can round a boundary pulse
		// differently across time units. Allow eight float64 epsilons.
		const rounding = 8 * 0x1p-52
		if !closeTo(g.amplitude, amplitude, .15+rounding) {
			return math.Inf(1)
		}
		d += relativeError(g.amplitude, amplitude)
	}
	return d
}

func pairCost(a, b *train, byAmplitude bool) float64 {
	d := a.distance(b.width, b.amplitude, byAmplitude)
	if a.period == nil && b.period == nil {
		return d
	}
	if a.period == nil || b.period == nil || !closeTo(*a.period, *b.period, .1) {
		return math.Inf(1)
	}
	return d + relativeError(*a.period, *b.period)
}

// matchTrains returns the before index for each after group, or -1.
// Allow one unmatched column per row. A real edge costs less than 0.41
// including rounding, so one unmatched penalty exceeds the total cost of
// any set of real edges. Minimizing cost therefore maximizes matches first.
func matchTrains(before, after []*train, byAmplitude bool) []int {
	n, m := len(after), len(before)
	cost := make([][]float64, n)
	for i, a := range after {
		cost[i] = make([]float64, m+n)
		for j, b := range before {
			cost[i][j] = pairCost(b, a, byAmplitude)
		}
		for j := range after {
			cost[i][m+j] = maxGroups
		}
	}

	// Rectangular Hungarian algorithm. Column zero starts each augmenting
	// path. Strict comparisons break ties in capture order.
	u, v := make([]float64, n+1), make([]float64, m+n+1)
	owner, prev := make([]int, m+n+1), make([]int, m+n+1)
	for row := 1; row <= n; row++ {
		owner[0] = row
		used := make([]bool, m+n+1)
		slack := make([]float64, m+n+1)
		for j := range slack {
			slack[j] = math.Inf(1)
		}
		col := 0
		for owner[col] != 0 {
			used[col] = true
			i := owner[col]
			step, next := math.Inf(1), 0
			for j := 1; j <= m+n; j++ {
				if used[j] {
					continue
				}
				reduced := cost[i-1][j-1] - u[i] - v[j]
				if reduced < slack[j] {
					slack[j], prev[j] = reduced, col
				}
				if slack[j] < step {
					step, next = slack[j], j
				}
			}
			for j := range used {
				if used[j] {
					u[owner[j]] += step
					v[j] -= step
				} else {
					slack[j] -= step
				}
			}
			col = next
		}
		for col != 0 {
			owner[col] = owner[prev[col]]
			col = prev[col]
		}
	}
	matches := make([]int, n)
	for col, row := range owner[1:] {
		if row != 0 {
			matches[row-1] = col
			if col >= m {
				matches[row-1] = -1
			}
		}
	}
	return matches
}
