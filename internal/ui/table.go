//go:build windows

package ui

import (
	"math"
	"strings"

	"github.com/Parms221/claude-usage-widget/internal/d2d"
)

// column describes one column of a table.
type column struct {
	title string
	w     float32 // fixed width; 0 shares what is left
	right bool    // right aligned
}

// table is a header plus rows drawn by a callback. With a scroll key the
// rows scroll under the header; without one, the rows that do not fit are
// simply not drawn.
type table struct {
	cols   []column
	rows   int
	rowH   float32
	cell   func(row, col int, r d2d.Rect, hot bool)
	key    string
	offset *float32
	empty  string
	// onRow, when set, makes whole rows clickable.
	onRow func(row int)
}

const (
	tableHead = 28
	colGap    = 14
)

func (c *canvas) table(r d2d.Rect, t table) {
	// Column rectangles.
	fixed, flex := float32(0), 0
	for _, col := range t.cols {
		if col.w > 0 {
			fixed += col.w
		} else {
			flex++
		}
	}
	free := r.W() - fixed - float32(len(t.cols)-1)*colGap
	if free < 60 {
		free = 60
	}
	xs := make([]float32, len(t.cols)+1)
	x := r.L
	for i, col := range t.cols {
		xs[i] = x
		w := col.w
		if w == 0 {
			w = float32(math.Floor(float64(free / float32(flex))))
		}
		x += w + colGap
	}
	xs[len(t.cols)] = x

	// Header.
	for i, col := range t.cols {
		hr := d2d.Rect{L: xs[i], T: r.T, R: xs[i+1] - colGap, B: r.T + tableHead - 6}
		s := strings.ToUpper(col.title)
		if col.right {
			c.right(s, mono(10), hr, c.th.faint)
		} else {
			c.left(s, mono(10), hr, c.th.faint)
		}
	}
	c.hline(r.L, r.R, r.T+tableHead-1, c.th.line)

	body := d2d.Rect{L: r.L, T: r.T + tableHead, R: r.R, B: r.B}
	if t.rows == 0 {
		msg := t.empty
		if msg == "" {
			msg = "Sin datos en este periodo"
		}
		c.center(msg, sans(12.5), body, c.th.faint)
		return
	}

	first, last := 0, t.rows
	var off float32
	if t.key != "" && t.offset != nil {
		c.scroller(d2d.Rect{L: body.L, T: body.T, R: body.R + 10, B: body.B}, t.key, float32(t.rows)*t.rowH, t.offset)
		off = *t.offset
		first = int(off / t.rowH)
		last = int((off+body.H())/t.rowH) + 1
		if last > t.rows {
			last = t.rows
		}
		c.clip(d2d.Rect{L: body.L - 8, T: body.T, R: body.R + 8, B: body.B})
		defer c.unclip()
	} else if fit := int(body.H() / t.rowH); fit < last {
		last = fit
	}

	for row := first; row < last; row++ {
		y := body.T + float32(row)*t.rowH - off
		rr := d2d.Rect{L: r.L - 8, T: y, R: r.R + 8, B: y + t.rowH}
		hot := c.hot(rr) && c.hot(body)
		if t.onRow != nil {
			row := row
			vis := rr
			if vis.T < body.T {
				vis.T = body.T
			}
			if vis.B > body.B {
				vis.B = body.B
			}
			c.click(vis, func() { t.onRow(row) })
		}
		if hot {
			c.round(d2d.Rect{L: rr.L, T: rr.T + 1, R: rr.R, B: rr.B - 1}, 7, c.th.hover)
		} else if row > first {
			c.hline(r.L, r.R, y, c.th.line.Alpha(0.6))
		}
		for i := range t.cols {
			t.cell(row, i, d2d.Rect{L: xs[i], T: y, R: xs[i+1] - colGap, B: y + t.rowH}, hot)
		}
	}
}
