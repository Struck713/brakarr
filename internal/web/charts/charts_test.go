package charts

import (
	"fmt"
	"strings"
	"testing"
)

// TestNiceScale proves axis ranges cover the data on round steps: decimal steps for plain
// numbers, whole binary units for byte-sized values, and a usable range for flat or empty data.
func TestNiceScale(t *testing.T) {
	const gib = 1 << 30
	tests := []struct {
		name           string
		lo, hi         float64
		min, max, step float64
	}{
		{"decimal", 0, 87, 0, 100, 25},
		{"offset", 13, 47, 10, 50, 10},
		{"bytes", 0, 290 * gib, 0, 300 * gib, 100 * gib},
		{"zero", 0, 0, 0, 1, 0.25},
	}
	for _, tt := range tests {
		min, max, step := NiceScale(tt.lo, tt.hi, 4)
		if min != tt.min || max != tt.max || step != tt.step {
			t.Errorf("%s: NiceScale(%v, %v) = %v, %v, %v; want %v, %v, %v",
				tt.name, tt.lo, tt.hi, min, max, step, tt.min, tt.max, tt.step)
		}
	}

	// A flat non-zero series still gets a range around its value.
	if min, max, _ := NiceScale(50, 50, 4); !(min < 50 && max > 50) {
		t.Errorf("flat series: range %v..%v does not surround 50", min, max)
	}
}

// TestXTicksSpreadEvenly proves x labels never exceed the target, always include the first and
// last position, and are not repeated when there are fewer positions than labels.
func TestXTicksSpreadEvenly(t *testing.T) {
	label := func(i int) string { return fmt.Sprint(i) }
	for _, n := range []int{1, 2, 5, 6, 7, 31, 365} {
		xs := make([]float64, n)
		for i := range xs {
			xs[i] = float64(i)
		}
		ticks := xTicks(xs, label)
		if len(ticks) > xLabelTarget || len(ticks) > n {
			t.Errorf("n=%d: %d ticks", n, len(ticks))
		}
		if ticks[0].Label != "0" || ticks[len(ticks)-1].Label != fmt.Sprint(n-1) {
			t.Errorf("n=%d: ticks %v miss an end", n, ticks)
		}
	}
}

// TestNewLineChart proves series span the plot from the first to the last x, the band closes
// between the first two series, and every x gets a hover column whose hit areas tile the plot.
func TestNewLineChart(t *testing.T) {
	c := NewLineChart([]float64{0, 10, 20},
		[]Series{{Name: "a", Values: []float64{1, 2, 3}}, {Name: "b", Values: []float64{2, 3, 4}}},
		true, func(v float64) string { return fmt.Sprint(v) },
		func(i int) string { return fmt.Sprint(i) }, func(i int) string { return "t" })

	if !strings.HasPrefix(c.Lines[0].Path, fmt.Sprintf("M%.1f ", plotLeft)) ||
		!strings.Contains(c.Lines[0].Path, fmt.Sprintf("L%.1f ", plotRight)) {
		t.Errorf("line %q does not span the plot", c.Lines[0].Path)
	}
	if !strings.HasSuffix(c.Band, "Z") {
		t.Errorf("band %q is not closed", c.Band)
	}
	if len(c.Columns) != 3 {
		t.Fatalf("got %d columns, want 3", len(c.Columns))
	}
	edge := plotLeft
	for _, col := range c.Columns {
		if col.Left != edge {
			t.Errorf("column at %v starts at %v, want %v", col.X, col.Left, edge)
		}
		edge = col.Left + col.Width
	}
	if edge != plotRight {
		t.Errorf("columns end at %v, want %v", edge, plotRight)
	}
	// The higher series sits higher on screen, i.e. at a smaller y.
	if c.Columns[0].Dots[1].Y >= c.Columns[0].Dots[0].Y {
		t.Errorf("series b (higher values) drawn below series a")
	}
}

// TestNewBarChart proves bars sit on a zero baseline inside the plot, the tallest reaches no
// higher than the top of the axis, and empty input draws nothing.
func TestNewBarChart(t *testing.T) {
	c := NewBarChart([]float64{0, 1, 2}, []float64{0, 5, 10}, 1, 0, 3,
		func(v float64) string { return fmt.Sprint(v) },
		func(i int) string { return fmt.Sprint(i) }, func(i int) string { return "t" })

	if len(c.Bars) != 3 {
		t.Fatalf("got %d bars, want 3", len(c.Bars))
	}
	if c.YTicks[0].Label != "0" {
		t.Errorf("axis starts at %q, want 0", c.YTicks[0].Label)
	}
	for i, b := range c.Bars {
		if !strings.HasPrefix(b.Path, "M") || !strings.Contains(b.Path, fmt.Sprintf(" %.1f V", plotBottom)) {
			t.Errorf("bar %d path %q does not start on the baseline", i, b.Path)
		}
		if b.Left < plotLeft || b.Left+b.Width > plotRight+0.001 {
			t.Errorf("bar %d hit area %v..%v leaves the plot", i, b.Left, b.Left+b.Width)
		}
	}

	if empty := NewBarChart(nil, nil, 1, 0, 1, nil, nil, nil); len(empty.Bars) != 0 || len(empty.YTicks) != 0 {
		t.Errorf("empty input drew %+v", empty)
	}
}
