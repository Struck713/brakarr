// Package charts turns data series into SVG geometry for server-rendered charts. Charts are
// drawn in a fixed viewBox and scaled to their container by the browser.
package charts

import (
	"fmt"
	"math"
	"strings"
)

// Chart dimensions in viewBox units.
const (
	Width        = 800.0
	Height       = 240.0
	padLeft      = 72.0
	padRight     = 12.0
	padTop       = 12.0
	padBottom    = 26.0
	plotLeft     = padLeft
	plotRight    = Width - padRight
	plotTop      = padTop
	plotBottom   = Height - padBottom
	yTickTarget  = 4
	xLabelTarget = 6
	barGap       = 2.0
)

// Tick is an axis position and its label.
type Tick struct {
	Pos   float64
	Label string
}

// Dot is one series' value at a column, drawn while the column is hovered.
type Dot struct {
	X, Y  float64
	Class string
}

// Column is the hover target for one x value of a line chart.
type Column struct {
	X           float64 // where the hairline is drawn
	Left, Width float64 // the hit area
	Title       string  // tooltip text
	Dots        []Dot
}

// Line is one drawn series.
type Line struct {
	Name   string
	Class  string
	Path   string
	Dashed bool
}

// Series is one line's values, one per x value.
type Series struct {
	Name   string
	Class  string
	Values []float64
	Dashed bool
}

// LineChart is the geometry of a line chart with an optional shaded band between its first
// two series.
type LineChart struct {
	Lines   []Line
	Band    string
	YTicks  []Tick
	XTicks  []Tick
	Columns []Column
}

// Bar is one drawn bar, as a path with a rounded top, with its tooltip and hit area.
type Bar struct {
	Path        string
	Left, Width float64 // the hit area, which spans the plot's full height
	Title       string
}

// barRadius rounds a bar's data end.
const barRadius = 4.0

// barPath outlines a bar from the baseline up to top, rounding the top corners.
func barPath(x, w, top float64) string {
	r := math.Min(barRadius, math.Min(w/2, plotBottom-top))
	return fmt.Sprintf("M%.1f %.1f V%.1f Q%.1f %.1f %.1f %.1f H%.1f Q%.1f %.1f %.1f %.1f V%.1f Z",
		x, plotBottom, top+r, x, top, x+r, top, x+w-r, x+w, top, x+w, top+r, plotBottom)
}

// BarChart is the geometry of a bar chart.
type BarChart struct {
	Bars   []Bar
	YTicks []Tick
	XTicks []Tick
}

// Viewport bounds shared by the templates.
func (LineChart) PlotLeft() float64   { return plotLeft }
func (LineChart) PlotRight() float64  { return plotRight }
func (LineChart) PlotTop() float64    { return plotTop }
func (LineChart) PlotBottom() float64 { return plotBottom }
func (BarChart) PlotLeft() float64    { return plotLeft }
func (BarChart) PlotRight() float64   { return plotRight }
func (BarChart) PlotTop() float64     { return plotTop }
func (BarChart) PlotBottom() float64  { return plotBottom }

// NiceScale returns a rounded axis range covering [lo, hi] with about n steps.
func NiceScale(lo, hi float64, n int) (min, max, step float64) {
	if hi < lo {
		lo, hi = hi, lo
	}
	if hi == lo {
		if hi == 0 {
			return 0, 1, 1.0 / float64(n)
		}
		lo, hi = lo-math.Abs(lo)*0.1, hi+math.Abs(hi)*0.1
	}
	step = niceStep((hi - lo) / float64(n))
	return math.Floor(lo/step) * step, math.Ceil(hi/step) * step, step
}

// niceStep rounds a raw step up to 1, 2, 2.5 or 5 times a power of ten, or for byte-sized
// values a power of 1024 times one of those, so byte axes land on whole units.
func niceStep(raw float64) float64 {
	base := 1.0
	for raw/base >= 1024 {
		base *= 1024
	}
	mag := math.Pow(10, math.Floor(math.Log10(raw/base)))
	for _, m := range []float64{1, 2, 2.5, 5, 10} {
		if raw <= m*mag*base {
			return m * mag * base
		}
	}
	return 10 * mag * base
}

// linear maps v from [d0, d1] onto [r0, r1]; a zero-width domain maps to the middle.
func linear(v, d0, d1, r0, r1 float64) float64 {
	if d1 == d0 {
		return (r0 + r1) / 2
	}
	return r0 + (v-d0)/(d1-d0)*(r1-r0)
}

// yTicks lays out labelled gridlines for [min, max] in steps.
func yTicks(min, max, step float64, label func(float64) string) []Tick {
	var out []Tick
	for v := min; v <= max+step/2; v += step {
		out = append(out, Tick{Pos: linear(v, min, max, plotBottom, plotTop), Label: label(v)})
	}
	return out
}

// xTicks labels up to xLabelTarget of the given positions, evenly spread and always
// including the first and last.
func xTicks(xs []float64, label func(i int) string) []Tick {
	n := min(len(xs), xLabelTarget)
	if n == 0 {
		return nil
	}
	var out []Tick
	prev := -1
	for k := range n {
		i := len(xs) - 1
		if n > 1 {
			i = int(math.Round(float64(k) * float64(len(xs)-1) / float64(n-1)))
		}
		if i != prev {
			out = append(out, Tick{Pos: xs[i], Label: label(i)})
			prev = i
		}
	}
	return out
}

// path joins points into an SVG path, starting with a move.
func path(xs, ys []float64) string {
	var b strings.Builder
	for i := range xs {
		cmd := "L"
		if i == 0 {
			cmd = "M"
		}
		fmt.Fprintf(&b, "%s%.1f %.1f ", cmd, xs[i], ys[i])
	}
	return strings.TrimSpace(b.String())
}

// NewLineChart lays out series over x values (in any linear unit, such as unix seconds).
// yLabel formats axis values, xLabel names the i-th x value and title gives its tooltip.
// With band set, the area between the first two series is shaded.
func NewLineChart(xs []float64, series []Series, band bool,
	yLabel func(float64) string, xLabel func(i int) string, title func(i int) string) LineChart {
	var c LineChart
	if len(xs) == 0 || len(series) == 0 {
		return c
	}

	lo, hi := math.Inf(1), math.Inf(-1)
	for _, s := range series {
		for _, v := range s.Values {
			lo, hi = math.Min(lo, v), math.Max(hi, v)
		}
	}
	ymin, ymax, step := NiceScale(lo, hi, yTickTarget)
	if lo >= 0 && ymin < 0 {
		ymin = 0
	}
	c.YTicks = yTicks(ymin, ymax, step, yLabel)

	px := make([]float64, len(xs))
	for i, x := range xs {
		px[i] = linear(x, xs[0], xs[len(xs)-1], plotLeft, plotRight)
	}
	c.XTicks = xTicks(px, xLabel)

	pys := make([][]float64, len(series))
	for si, s := range series {
		pys[si] = make([]float64, len(xs))
		for i, v := range s.Values {
			pys[si][i] = linear(v, ymin, ymax, plotBottom, plotTop)
		}
		c.Lines = append(c.Lines, Line{Name: s.Name, Class: s.Class, Path: path(px, pys[si]), Dashed: s.Dashed})
	}

	if band && len(series) >= 2 {
		rx := make([]float64, len(px))
		ry := make([]float64, len(px))
		for i := range px {
			rx[len(px)-1-i], ry[len(px)-1-i] = px[i], pys[1][i]
		}
		c.Band = path(append(append([]float64{}, px...), rx...), append(append([]float64{}, pys[0]...), ry...)) + " Z"
	}

	for i, x := range px {
		left, right := plotLeft, plotRight
		if i > 0 {
			left = (px[i-1] + x) / 2
		}
		if i < len(px)-1 {
			right = (x + px[i+1]) / 2
		}
		col := Column{X: x, Left: left, Width: right - left, Title: title(i)}
		for si, s := range series {
			col.Dots = append(col.Dots, Dot{X: x, Y: pys[si][i], Class: s.Class})
		}
		c.Columns = append(c.Columns, col)
	}
	return c
}

// NewBarChart lays out one bar per value, each spanning [starts[i], starts[i]+width) on an x
// domain of [from, to], with a zero baseline. Labels and tooltips are as for NewLineChart.
func NewBarChart(starts, values []float64, width, from, to float64,
	yLabel func(float64) string, xLabel func(i int) string, title func(i int) string) BarChart {
	var c BarChart
	if len(values) == 0 {
		return c
	}

	hi := 0.0
	for _, v := range values {
		hi = math.Max(hi, v)
	}
	_, ymax, step := NiceScale(0, hi, yTickTarget)
	c.YTicks = yTicks(0, ymax, step, yLabel)

	centers := make([]float64, len(values))
	for i, v := range values {
		x0 := linear(starts[i], from, to, plotLeft, plotRight)
		x1 := linear(starts[i]+width, from, to, plotLeft, plotRight)
		w := math.Max(1, x1-x0-barGap)
		top := linear(math.Max(v, 0), 0, ymax, plotBottom, plotTop)
		c.Bars = append(c.Bars, Bar{Path: barPath(x0+barGap/2, w, top), Left: x0, Width: x1 - x0, Title: title(i)})
		centers[i] = x0 + (x1-x0)/2
	}
	c.XTicks = xTicks(centers, xLabel)
	return c
}
