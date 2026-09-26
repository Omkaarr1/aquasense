package terrain

import (
	"math"
)

// Metrics holds derived terrain analytics for a grid (plan §9-11).
type Metrics struct {
	// Slope per cell (rise/run, m/m).
	Slope [][]float64 `json:"slope"`
	// FlowDir per cell: index 0-7 of steepest descent neighbor
	// (0=E, 1=SE, 2=S, 3=SW, 4=W, 5=NW, 6=N, 7=NE), -1 if sink.
	FlowDir [][]int `json:"flow_dir"`
	// FlowAccum: number of upstream cells draining into each cell.
	FlowAccum [][]int `json:"flow_accum"`
	// LowPointScore per cell 0-1: how much of a local depression it is.
	LowPoint [][]float64 `json:"low_point"`
	// Elevation summary.
	MinElev  float64 `json:"min_elev"`
	MaxElev  float64 `json:"max_elev"`
	MeanElev float64 `json:"mean_elev"`
	// Center cell elevation.
	CenterElev float64 `json:"center_elev"`
	// RelativeElev: center minus grid min.
	RelativeElev float64 `json:"relative_elev"`
	// MeanSlope of the grid.
	MeanSlope float64 `json:"mean_slope"`
	// DepressionCells: fraction of grid that is a local depression.
	DepressionFraction float64 `json:"depression_fraction"`
}

var dRow = [8]int{0, 1, 1, 1, 0, -1, -1, -1}
var dCol = [8]int{1, 1, 0, -1, -1, -1, 0, 1}

// Analyze computes terrain metrics. cellMeters is used for slope calc.
func Analyze(g *Grid) *Metrics {
	n := g.Size
	m := &Metrics{
		Slope:   make([][]float64, n),
		FlowDir: make([][]int, n),
		FlowAccum: make([][]int, n),
		LowPoint: make([][]float64, n),
	}
	for i := range m.Slope {
		m.Slope[i] = make([]float64, n)
		m.FlowDir[i] = make([]int, n)
		m.FlowAccum[i] = make([]int, n)
		m.LowPoint[i] = make([]float64, n)
	}

	// Elevation summary + slope.
	sum := 0.0
	slopeSum := 0.0
	m.MinElev = math.Inf(1)
	m.MaxElev = math.Inf(-1)
	for r := 0; r < n; r++ {
		for c := 0; c < n; c++ {
			h := g.Height[r][c]
			sum += h
			if h < m.MinElev {
				m.MinElev = h
			}
			if h > m.MaxElev {
				m.MaxElev = h
			}
			m.Slope[r][c] = cellSlope(g, r, c)
			slopeSum += m.Slope[r][c]
		}
	}
	m.MeanElev = sum / float64(n*n)
	m.MeanSlope = slopeSum / float64(n*n)
	mid := n / 2
	m.CenterElev = g.Height[mid][mid]
	m.RelativeElev = m.CenterElev - m.MinElev

	// D8 flow direction: steepest descent using slope/distance.
	for r := 0; r < n; r++ {
		for c := 0; c < n; c++ {
			m.FlowDir[r][c] = steepestDescent(g, r, c)
		}
	}

	// Flow accumulation: process cells in descending elevation order.
	order := make([][2]int, 0, n*n)
	for r := 0; r < n; r++ {
		for c := 0; c < n; c++ {
			order = append(order, [2]int{r, c})
		}
	}
	// sort by height descending
	for i := 1; i < len(order); i++ {
		for j := i; j > 0; j-- {
			a, b := order[j-1], order[j]
			if g.Height[a[0]][a[1]] < g.Height[b[0]][b[1]] {
				order[j-1], order[j] = b, a
			} else {
				break
			}
		}
	}
	for _, cell := range order {
		r, c := cell[0], cell[1]
		d := m.FlowDir[r][c]
		if d < 0 {
			continue // sink: accumulation stays
		}
		nr, nc := r+dRow[d], c+dCol[d]
		if nr < 0 || nr >= n || nc < 0 || nc >= n {
			continue
		}
		m.FlowAccum[nr][nc] += m.FlowAccum[r][c] + 1
	}

	// Low-point score: depth below the mean of the surrounding ring
	// (radius 3 cells), normalized by a 5 m reference depth.
	maxLow := 0.0
	lowCount := 0
	for r := 0; r < n; r++ {
		for c := 0; c < n; c++ {
			ringMean := ringMeanElev(g, r, c, 3)
			if math.IsNaN(ringMean) {
				continue
			}
			depth := ringMean - g.Height[r][c]
			score := clamp01(depth / 5.0)
			m.LowPoint[r][c] = score
			if score > 0.3 {
				lowCount++
			}
			if depth > maxLow {
				maxLow = depth
			}
		}
	}
	m.DepressionFraction = float64(lowCount) / float64(n*n)
	return m
}

func cellSlope(g *Grid, r, c int) float64 {
	n := g.Size
	best := 0.0
	for d := 0; d < 8; d++ {
		nr, nc := r+dRow[d], c+dCol[d]
		if nr < 0 || nr >= n || nc < 0 || nc >= n {
			continue
		}
		dist := g.CellMeters
		if d%2 == 1 { // diagonal
			dist *= math.Sqrt2
		}
		s := math.Abs(g.Height[r][c]-g.Height[nr][nc]) / dist
		if s > best {
			best = s
		}
	}
	return best
}

func steepestDescent(g *Grid, r, c int) int {
	n := g.Size
	h := g.Height[r][c]
	bestDrop := 0.0
	bestD := -1
	for d := 0; d < 8; d++ {
		nr, nc := r+dRow[d], c+dCol[d]
		if nr < 0 || nr >= n || nc < 0 || nc >= n {
			continue
		}
		dist := g.CellMeters
		if d%2 == 1 {
			dist *= math.Sqrt2
		}
		drop := (h - g.Height[nr][nc]) / dist
		if drop > bestDrop {
			bestDrop = drop
			bestD = d
		}
	}
	return bestD
}

func ringMeanElev(g *Grid, r, c int, radius int) float64 {
	n := g.Size
	sum, count := 0.0, 0
	for dr := -radius; dr <= radius; dr++ {
		for dc := -radius; dc <= radius; dc++ {
			if math.Hypot(float64(dr), float64(dc)) < float64(radius) {
				continue
			}
			nr, nc := r+dr, c+dc
			if nr < 0 || nr >= n || nc < 0 || nc >= n {
				continue
			}
			sum += g.Height[nr][nc]
			count++
		}
	}
	if count == 0 {
		return math.NaN()
	}
	return sum / float64(count)
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
