//go:build windows

package ui

import (
	"math"
	"strconv"
	"time"

	"github.com/Parms221/claude-usage-widget/internal/d2d"
	"github.com/Parms221/claude-usage-widget/internal/vm"
)

// seriesColor is the color of the i-th series of a chart.
func (c *canvas) seriesColor(i int) d2d.Color {
	s := c.th.series
	if i >= len(s) {
		i = len(s) - 1
	}
	return s[i]
}

// tipSeriesColor is seriesColor for a swatch inside a tooltip, whose
// background is the inverse of the theme: the series ink would vanish on it.
func (c *canvas) tipSeriesColor(i int) d2d.Color {
	s := themeFor(!c.th.dark).series
	if i >= len(s) {
		i = len(s) - 1
	}
	return s[i]
}

// apportion splits total cells among the parts in proportion to their value
// (largest remainder), so a stacked column always adds up to its height.
func apportion(parts []int64, sum int64, total int) []int {
	out := make([]int, len(parts))
	if sum <= 0 || total <= 0 {
		return out
	}
	type rem struct {
		i int
		f float64
	}
	rems := make([]rem, 0, len(parts))
	used := 0
	for i, p := range parts {
		exact := float64(p) * float64(total) / float64(sum)
		out[i] = int(exact)
		used += out[i]
		rems = append(rems, rem{i, exact - float64(out[i])})
	}
	for used < total {
		best := -1
		for j, r := range rems {
			if r.f > 0 && (best < 0 || r.f > rems[best].f) {
				best = j
			}
		}
		if best < 0 {
			break
		}
		out[rems[best].i]++
		rems[best].f = 0
		used++
	}
	return out
}

// trend draws tokens over time as columns of small cells stacked by model:
// the pixel-grid chart of the reference design.
func (c *canvas) trend(r d2d.Rect, tr *vm.Trend) {
	n := len(tr.Cols)
	if n == 0 {
		return
	}
	const gutter, axis = 46, 20
	plot := c.dev(d2d.Rect{L: r.L + gutter, T: r.T, R: r.R, B: r.B - axis})
	gap := float32(math.Max(1, math.Round(float64(2*c.s))))
	cw := float32(math.Floor(float64((plot.W()+gap)/float32(n)))) - gap
	if cw < 2 {
		cw = 2
	}
	ch := float32(math.Round(float64(8 * c.s)))
	if cw < ch {
		ch = cw
	}
	rows := int((plot.H() + gap) / (ch + gap))
	if rows < 1 {
		return
	}
	radius := float32(math.Min(float64(2*c.s), float64(cw/4)))
	pitch := cw + gap
	// Spread the columns over the whole width.
	x0 := plot.L + float32(math.Floor(float64((plot.W()-(float32(n)*pitch-gap))/2)))
	top := plot.B - float32(rows)*(ch+gap) + gap

	// Scale: top, middle, bottom.
	if len(tr.Scale) == 3 {
		f := mono(10)
		lx, lw := r.L, float32(gutter-8)
		c.right(tr.Scale[0], f, d2d.XYWH(lx, top/c.s-3, lw, 14), c.th.faint)
		c.right(tr.Scale[1], f, d2d.XYWH(lx, (top+plot.B)/2/c.s-7, lw, 14), c.th.faint)
		c.right(tr.Scale[2], f, d2d.XYWH(lx, plot.B/c.s-11, lw, 14), c.th.faint)
	}

	mx, my := c.mx*c.s, c.my*c.s
	for i := range tr.Cols {
		col := &tr.Cols[i]
		x := x0 + float32(i)*pitch
		filled := 0
		if tr.Max > 0 {
			filled = int(math.Round(float64(col.Total) / float64(tr.Max) * float64(rows)))
		}
		if col.Total > 0 && filled == 0 {
			filled = 1
		}
		if filled > rows {
			filled = rows
		}
		counts := apportion(col.Parts, col.Total, filled)

		hot := mx >= x-gap/2 && mx < x+cw+gap/2 && my >= plot.T && my < plot.B+float32(axis)*c.s
		if hot {
			c.t.FillRoundRect(d2d.Rect{L: x - gap, T: top - gap, R: x + cw + gap, B: plot.B + gap}, radius+gap, c.th.hover)
			tip := &tooltip{x: (x + cw/2) / c.s, y: c.my, title: col.Title}
			for p, name := range tr.Legend {
				if p < len(col.Parts) && col.Parts[p] > 0 {
					sw := c.tipSeriesColor(p)
					tip.rows = append(tip.rows, tipRow{&sw, name, col.Texts[p]})
				}
			}
			tip.rows = append(tip.rows, tipRow{nil, "Total", col.Text})
			c.tip = tip
		}

		empty := c.th.cell
		if col.Future {
			empty = empty.Mix(c.th.well, 0.55)
		}
		k := 0
		cell := func(color d2d.Color) {
			y := plot.B - float32(k+1)*ch - float32(k)*gap
			c.t.FillRoundRect(d2d.Rect{L: x, T: y, R: x + cw, B: y + ch}, radius, color)
			k++
		}
		for p, cnt := range counts {
			for j := 0; j < cnt; j++ {
				cell(c.seriesColor(p))
			}
		}
		for k < rows {
			cell(empty)
		}

		if col.Tick != "" {
			cx := (x + cw/2) / c.s
			color := c.th.faint
			if hot {
				color = c.th.text
			}
			c.center(col.Tick, mono(10), d2d.XYWH(cx-34, r.B-axis+5, 68, 14), color)
		}
	}
}

// legend draws the series names with their swatches, right aligned at right,
// and returns where it starts.
func (c *canvas) legend(right, y float32, names []string) float32 {
	f := sans(11.5)
	x := right
	for i := len(names) - 1; i >= 0; i-- {
		w := c.textW(names[i], f)
		x -= w
		c.left(names[i], f, d2d.XYWH(x, y, w+2, 16), c.th.sub)
		x -= 13
		c.round(d2d.XYWH(x, y+4, 8, 8), 2, c.seriesColor(i))
		x -= 12
	}
	return x + 12
}

// shade is the fill of a heat cell for an intensity of 0–1.
func (c *canvas) shade(f float64) d2d.Color {
	if f <= 0 {
		return c.th.cell
	}
	t := 0.14 + 0.86*math.Pow(f, 0.6)
	return c.th.cell.Mix(c.th.ink, float32(t))
}

// heat draws the weekday × hour heatmap.
func (c *canvas) heat(r d2d.Rect, a *vm.Activity) {
	const gutter, axis, gap = 34, 18, 3
	cw := float32(math.Floor(float64((r.W()-gutter+gap)/24))) - gap
	ch := float32(math.Floor(float64((r.H()-axis+gap)/7))) - gap
	if ch > cw {
		ch = cw
	}
	if cw < 3 || ch < 3 {
		return
	}
	x0 := r.L + gutter
	y0 := r.T + float32(math.Floor(float64((r.H()-axis-(7*(ch+gap)-gap))/2)))
	for d := 0; d < 7; d++ {
		y := y0 + float32(d)*(ch+gap)
		c.left(vm.Weekday(d), mono(10), d2d.XYWH(r.L, y, gutter-6, ch), c.th.faint)
		for h := 0; h < 24; h++ {
			cell := d2d.XYWH(x0+float32(h)*(cw+gap), y, cw, ch)
			c.round(cell, 3, c.shade(a.Heat[d][h]))
			if c.hot(d2d.Rect{L: cell.L - gap/2, T: cell.T - gap/2, R: cell.R + gap/2, B: cell.B + gap/2}) {
				c.ring(cell, 3, c.th.accent)
				c.tip = &tooltip{x: cell.L + cw/2, y: cell.T, title: a.HeatText[d][h]}
			}
		}
	}
	for _, h := range []int{0, 6, 12, 18, 23} {
		cx := x0 + float32(h)*(cw+gap) + cw/2
		c.center(strconv.Itoa(h)+" h", mono(10), d2d.XYWH(cx-20, y0+7*(ch+gap), 40, 14), c.th.faint)
	}
}

func mondayIndex(t time.Time) int { return (int(t.Weekday()) + 6) % 7 }

// calendar draws one cell per day, a column per week (Monday on top).
func (c *canvas) calendar(r d2d.Rect, days []vm.DayCell) {
	if len(days) == 0 {
		return
	}
	const gutter, head = 30, 16
	offset := mondayIndex(days[0].Date)
	weeks := (offset + len(days) + 6) / 7
	pitch := float32(math.Floor(float64((r.W() - gutter) / float32(weeks))))
	if byH := float32(math.Floor(float64((r.H() - head) / 7))); byH < pitch {
		pitch = byH
	}
	if pitch > 27 {
		pitch = 27
	}
	// A long history makes the cells small: tighten the grid with them.
	gap, radius := float32(3), float32(3)
	if pitch < 10 {
		gap, radius = 1, 1
	}
	cell := pitch - gap
	if cell < 2 {
		return
	}
	gridW := float32(weeks)*pitch - gap
	x0 := r.L + gutter + float32(math.Floor(float64((r.W()-gutter-gridW)/2)))
	y0 := r.T + head + float32(math.Floor(float64((r.H()-head-(7*pitch-gap))/2)))

	for _, d := range []int{0, 2, 4, 6} {
		c.left(vm.Weekday(d), mono(10), d2d.XYWH(x0-gutter, y0+float32(d)*pitch, gutter-6, cell), c.th.faint)
	}
	lastMonth := time.Month(0)
	lastLabel := float32(-100)
	for i := range days {
		d := &days[i]
		idx := offset + i
		col, row := idx/7, idx%7
		x := x0 + float32(col)*pitch
		box := d2d.XYWH(x, y0+float32(row)*pitch, cell, cell)
		c.round(box, radius, c.shade(d.Frac))
		if i == len(days)-1 {
			c.ring(box, radius, c.th.accent)
		}
		// A month label over the first column where the month shows up.
		if m := d.Date.Month(); m != lastMonth {
			lastMonth = m
			if x-lastLabel >= 30 && col < weeks-1 {
				c.left(vm.Month(m), mono(10), d2d.XYWH(x, y0-head, 40, 13), c.th.faint)
				lastLabel = x
			}
		}
		if c.hot(d2d.Rect{L: box.L - gap/2, T: box.T - gap/2, R: box.R + gap/2, B: box.B + gap/2}) {
			c.ring(box, radius, c.th.text)
			c.tip = &tooltip{x: box.L + cell/2, y: box.T, title: d.Label,
				rows: []tipRow{{nil, "Tokens", d.Tokens}, {nil, d.Detail, ""}}}
		}
	}
}
