//go:build windows

package ui

import (
	"math"
	"strings"

	"github.com/Parms221/claude-usage-widget/internal/d2d"
)

// ---- fonts -------------------------------------------------------------------

type fontKind int

const (
	kindSans fontKind = iota
	kindDisplay
	kindMono
	kindIcon
)

// fontSet is the installed family chosen for each role.
type fontSet struct{ sans, display, mono, icon string }

func pickFonts(f *d2d.Factory) fontSet {
	first := func(names ...string) string {
		for _, n := range names {
			if f.HasFont(n) {
				return n
			}
		}
		return names[len(names)-1]
	}
	return fontSet{
		sans:    first("Segoe UI Variable Text", "Segoe UI"),
		display: first("Segoe UI Variable Display", "Segoe UI"),
		mono:    first("Cascadia Mono", "Consolas"),
		icon:    first("Segoe Fluent Icons", "Segoe MDL2 Assets"),
	}
}

// font is a text style in logical pixels.
type font struct {
	kind   fontKind
	size   float32
	weight int
}

func sans(size float32) font  { return font{kindSans, size, 400} }
func sansB(size float32) font { return font{kindSans, size, 600} }
func big(size float32) font   { return font{kindDisplay, size, 600} }
func mono(size float32) font  { return font{kindMono, size, 400} }
func monoB(size float32) font { return font{kindMono, size, 600} }

// ---- canvas ------------------------------------------------------------------

type hit struct {
	r  d2d.Rect
	fn func()
}

// scrollArea is a region the mouse wheel scrolls.
type scrollArea struct {
	r   d2d.Rect
	key string
	max float32
}

type tipRow struct {
	swatch *d2d.Color
	label  string
	value  string
}

type tooltip struct {
	x, y  float32 // anchor: the tooltip is placed next to this point
	title string
	rows  []tipRow
}

// canvas is one frame being drawn. Layout code works in logical pixels; the
// canvas scales them to the device and snaps edges to whole pixels, so
// hairlines and grids stay sharp at any DPI.
//
// It is an immediate-mode UI: while drawing, widgets ask whether the cursor
// is over them and register what a click or a wheel turn there does.
type canvas struct {
	t     *d2d.Target
	f     *d2d.Factory
	th    *theme
	fonts *fontSet
	logo  *d2d.Geometry

	s      float32 // device pixels per logical pixel
	w, h   float32 // logical size of the surface
	mx, my float32 // cursor in logical pixels; negative when outside

	hits  []hit
	areas []scrollArea
	tip   *tooltip
	hand  bool // the cursor is over something clickable
}

func (c *canvas) px(v float32) float32 { return float32(math.Round(float64(v * c.s))) }

func (c *canvas) dev(r d2d.Rect) d2d.Rect {
	return d2d.Rect{L: c.px(r.L), T: c.px(r.T), R: c.px(r.R), B: c.px(r.B)}
}

func (c *canvas) fill(r d2d.Rect, col d2d.Color) { c.t.FillRect(c.dev(r), col) }

func (c *canvas) round(r d2d.Rect, radius float32, col d2d.Color) {
	c.t.FillRoundRect(c.dev(r), radius*c.s, col)
}

// ring strokes a one-device-pixel outline just inside r.
func (c *canvas) ring(r d2d.Rect, radius float32, col d2d.Color) {
	c.t.StrokeRoundRect(c.dev(r).Inset(0.5), radius*c.s, 1, col)
}

func (c *canvas) hline(x0, x1, y float32, col d2d.Color) {
	py := c.px(y)
	c.t.FillRect(d2d.Rect{L: c.px(x0), T: py, R: c.px(x1), B: py + 1}, col)
}

func (c *canvas) dot(cx, cy, radius float32, col d2d.Color) {
	c.t.FillCircle(cx*c.s, cy*c.s, radius*c.s, col)
}

func (c *canvas) face(f font) d2d.Font {
	family := c.fonts.sans
	switch f.kind {
	case kindDisplay:
		family = c.fonts.display
	case kindMono:
		family = c.fonts.mono
	case kindIcon:
		family = c.fonts.icon
	}
	return d2d.Font{Family: family, Size: f.size * c.s, Weight: f.weight}
}

// text draws one line inside r; what does not fit ends in an ellipsis.
func (c *canvas) text(s string, f font, r d2d.Rect, col d2d.Color, halign, valign int) {
	d := d2d.Rect{L: c.px(r.L), T: c.px(r.T), R: c.px(r.R), B: c.px(r.B)}
	c.t.Text(s, c.face(f), d, col, halign, valign)
}

// left, right and center draw vertically centered text in a box.
func (c *canvas) left(s string, f font, r d2d.Rect, col d2d.Color) {
	c.text(s, f, r, col, d2d.AlignStart, d2d.AlignCenter)
}

func (c *canvas) right(s string, f font, r d2d.Rect, col d2d.Color) {
	c.text(s, f, r, col, d2d.AlignEnd, d2d.AlignCenter)
}

func (c *canvas) center(s string, f font, r d2d.Rect, col d2d.Color) {
	c.text(s, f, r, col, d2d.AlignCenter, d2d.AlignCenter)
}

// textW measures s in logical pixels.
func (c *canvas) textW(s string, f font) float32 {
	w, _ := c.f.Measure(s, c.face(f))
	return float32(math.Ceil(float64(w/c.s))) + 0.5
}

// glyph draws an icon-font symbol centered in r.
func (c *canvas) glyph(g string, size float32, r d2d.Rect, col d2d.Color) {
	c.center(g, font{kindIcon, size, 400}, r, col)
}

// mark draws the Claude logo in a size×size box.
func (c *canvas) mark(x, y, size float32, col d2d.Color) {
	c.t.FillPath(c.logo, x*c.s, y*c.s, size*c.s/24, col)
}

func (c *canvas) hot(r d2d.Rect) bool { return r.Contains(c.mx, c.my) }

// click makes r clickable and reports whether the cursor is over it.
func (c *canvas) click(r d2d.Rect, fn func()) bool {
	c.hits = append(c.hits, hit{r, fn})
	if c.hot(r) {
		c.hand = true
		return true
	}
	return false
}

func (c *canvas) clip(r d2d.Rect) { c.t.PushClip(c.dev(r)) }
func (c *canvas) unclip()         { c.t.PopClip() }

// ---- widgets -----------------------------------------------------------------

// caption draws a small uppercase label and returns its width.
func (c *canvas) caption(s string, x, y float32, col d2d.Color) float32 {
	f := mono(10.5)
	s = strings.ToUpper(s)
	w := c.textW(s, f)
	c.left(s, f, d2d.XYWH(x, y, w+2, 14), col)
	return w
}

// ticks draws frac (0–1) as a row of thin vertical marks, the way the
// reference design draws its meters.
func (c *canvas) ticks(r d2d.Rect, frac float64, on, off d2d.Color) {
	tw := float32(math.Max(1, math.Round(float64(2*c.s))))
	gap := float32(math.Max(1, math.Round(float64(2*c.s))))
	d := c.dev(r)
	n := int((d.W() + gap) / (tw + gap))
	if n <= 0 {
		return
	}
	filled := int(math.Round(frac * float64(n)))
	if frac > 0 && filled == 0 {
		filled = 1
	}
	for i := 0; i < n; i++ {
		x := d.L + float32(i)*(tw+gap)
		col := off
		if i < filled {
			col = on
		}
		c.t.FillRect(d2d.Rect{L: x, T: d.T, R: x + tw, B: d.B}, col)
	}
}

// pace marks a position (0–1) on a meter drawn with ticks over r.
func (c *canvas) pace(r d2d.Rect, at float64, col d2d.Color) {
	if at < 0 {
		return
	}
	x := r.L + float32(at)*r.W()
	d := d2d.Rect{L: c.px(x) - 1, T: c.px(r.T - 3), R: c.px(x) + 1, B: c.px(r.B + 3)}
	c.t.FillRect(d, col)
}

// bars draws a mini bar chart, right aligned in r; the last bar is the
// current period and takes the highlight color.
func (c *canvas) bars(r d2d.Rect, vals []float64, col, last d2d.Color) {
	n := len(vals)
	if n == 0 {
		return
	}
	d := c.dev(r)
	gap := float32(math.Max(1, math.Round(float64(2*c.s))))
	bw := float32(math.Floor(float64((d.W()+gap)/float32(n)))) - gap
	if bw < 1 {
		bw = 1
	}
	maxW := float32(math.Round(float64(6 * c.s)))
	if bw > maxW {
		bw = maxW
	}
	x := d.R - float32(n)*(bw+gap) + gap
	floor := float32(math.Max(1, math.Round(float64(2*c.s))))
	for i, v := range vals {
		h := float32(math.Round(v * float64(d.H())))
		if h < floor {
			h = floor
		}
		color := col
		if i == n-1 {
			color = last
		}
		if v <= 0 {
			color = c.th.cell
			if i == n-1 {
				color = last.Alpha(0.35)
			}
		}
		c.t.FillRect(d2d.Rect{L: x, T: d.B - h, R: x + bw, B: d.B}, color)
		x += bw + gap
	}
}

// chip draws a small rounded tag and returns its width.
func (c *canvas) chip(s string, x, y float32, bg, fg d2d.Color) float32 {
	f := monoB(10.5)
	w := c.textW(s, f) + 12
	c.round(d2d.XYWH(x, y, w, 18), 5, bg)
	c.center(s, f, d2d.XYWH(x, y, w, 18), fg)
	return w
}

// segmented draws a single-choice control ending at right and returns the x
// where it starts.
func (c *canvas) segmented(right, y, h float32, opts []string, sel int, pick func(i int)) float32 {
	f := sansB(12)
	const pad = 12
	widths := make([]float32, len(opts))
	total := float32(4)
	for i, o := range opts {
		widths[i] = c.textW(o, f) + 2*pad
		total += widths[i]
	}
	x := right - total
	c.round(d2d.XYWH(x, y, total, h), 8, c.th.card)
	cx := x + 2
	for i, o := range opts {
		i := i
		r := d2d.XYWH(cx, y+2, widths[i], h-4)
		hot := c.click(r, func() { pick(i) })
		switch {
		case i == sel:
			c.round(r, 6, c.th.panel)
			c.ring(r, 6, c.th.line)
			c.center(o, f, r, c.th.text)
		case hot:
			c.round(r, 6, c.th.hover)
			c.center(o, f, r, c.th.text)
		default:
			c.center(o, f, r, c.th.sub)
		}
		cx += widths[i]
	}
	return x
}

// button draws a labelled button ending at right and returns where it starts.
func (c *canvas) button(right, y, h float32, ico, label string, primary bool, fn func()) float32 {
	f := sansB(12)
	w := c.textW(label, f) + 24
	if ico != "" {
		w += 20
	}
	r := d2d.XYWH(right-w, y, w, h)
	hot := c.click(r, fn)
	bg, fg := c.th.card, c.th.text
	if primary {
		bg, fg = c.th.ink, c.th.onInk
	}
	if hot {
		if primary {
			bg = bg.Mix(c.th.panel, 0.18)
		} else {
			bg = c.th.hover
		}
	}
	c.round(r, 8, bg)
	tx := r.L + 12
	if ico != "" {
		c.glyph(ico, 12, d2d.XYWH(tx, y, 14, h), fg)
		tx += 20
	}
	c.left(label, f, d2d.Rect{L: tx, T: y, R: r.R, B: y + h}, fg)
	return r.L
}

// iconButton draws a square icon button and returns its left edge.
func (c *canvas) iconButton(right, y, size float32, ico string, active bool, fn func()) float32 {
	r := d2d.XYWH(right-size, y, size, size)
	hot := c.click(r, fn)
	switch {
	case active:
		c.round(r, 8, c.th.ink)
		c.glyph(ico, 12, r, c.th.onInk)
	case hot:
		c.round(r, 8, c.th.hover)
		c.glyph(ico, 12, r, c.th.text)
	default:
		c.glyph(ico, 12, r, c.th.sub)
	}
	return r.L
}

// toggle draws a switch whose right edge is at right, centered on cy.
func (c *canvas) toggle(right, cy float32, on bool) {
	const w, h = 28, 16
	r := d2d.XYWH(right-w, cy-h/2, w, h)
	if on {
		c.round(r, h/2, c.th.ink)
		c.dot(r.R-h/2, cy, 5, c.th.onInk)
	} else {
		c.round(r, h/2, c.th.faint.Alpha(0.55))
		c.dot(r.L+h/2, cy, 5, c.th.panel)
	}
}

// scroller clamps the offset of a scrollable region, registers it for the
// wheel and draws its thumb. view is the visible rectangle, content the
// total height of what scrolls inside.
func (c *canvas) scroller(view d2d.Rect, key string, content float32, offset *float32) {
	max := content - view.H()
	if max < 0 {
		max = 0
	}
	if *offset > max {
		*offset = max
	}
	if *offset < 0 {
		*offset = 0
	}
	c.areas = append(c.areas, scrollArea{view, key, max})
	if max <= 0 {
		return
	}
	track := view.H() - 8
	thumb := track * view.H() / content
	if thumb < 24 {
		thumb = 24
	}
	y := view.T + 4 + (track-thumb)*(*offset/max)
	c.round(d2d.XYWH(view.R-5, y, 3, thumb), 1.5, c.th.scrollC)
}

// drawTip paints the pending tooltip, kept inside the window.
func (c *canvas) drawTip() {
	t := c.tip
	if t == nil {
		return
	}
	title, body := sansB(11.5), sans(11.5)
	w := c.textW(t.title, title)
	for _, r := range t.rows {
		rw := c.textW(r.label, body) + c.textW(r.value, monoB(11)) + 28
		if r.swatch != nil {
			rw += 14
		}
		if rw > w {
			w = rw
		}
	}
	w += 24
	h := float32(16 + 18)
	if len(t.rows) > 0 {
		h += float32(len(t.rows))*18 + 4
	}
	x, y := t.x+14, t.y-h-10
	if x+w > c.w-8 {
		x = t.x - w - 14
	}
	if x < 8 {
		x = 8
	}
	if y < 8 {
		y = t.y + 18
	}
	if y+h > c.h-8 {
		y = c.h - 8 - h
	}
	box := d2d.XYWH(x, y, w, h)
	c.round(d2d.XYWH(x, y+2, w, h), 9, c.th.shadow)
	c.round(box, 8, c.th.tip)
	c.left(t.title, title, d2d.XYWH(x+12, y+8, w-24, 18), c.th.onTip)
	ry := y + 8 + 18 + 4
	for _, r := range t.rows {
		lx := x + 12
		if r.swatch != nil {
			c.round(d2d.XYWH(lx, ry+5, 8, 8), 2, *r.swatch)
			lx += 14
		}
		c.left(r.label, body, d2d.Rect{L: lx, T: ry, R: x + w - 12, B: ry + 18}, c.th.subTip)
		c.right(r.value, monoB(11), d2d.Rect{L: lx, T: ry, R: x + w - 12, B: ry + 18}, c.th.onTip)
		ry += 18
	}
}
