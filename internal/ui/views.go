//go:build windows

package ui

import (
	"math"
	"strconv"
	"strings"

	"github.com/Parms221/claude-usage-widget/internal/api"
	"github.com/Parms221/claude-usage-widget/internal/config"
	"github.com/Parms221/claude-usage-widget/internal/d2d"
	"github.com/Parms221/claude-usage-widget/internal/vm"
	"github.com/Parms221/claude-usage-widget/internal/winutil"
)

// The views of the dashboard, in sidebar order.
const (
	viewOverview = iota
	viewLimits
	viewModels
	viewProjects
	viewSessions
	viewActivity
)

var views = []struct{ name, icon string }{
	{"Resumen", icoHome},
	{"Límites", icoGauge},
	{"Modelos", icoModels},
	{"Proyectos", icoFolder},
	{"Sesiones", icoChat},
	{"Actividad", icoCalendar},
}

// Logical layout of the dashboard window.
const (
	panelW = 1120
	panelH = 720
	sideW  = 212
	topH   = 66
	gap    = 12
)

const usageURL = "https://claude.ai/settings/usage"

func floor(v float32) float32 { return float32(math.Floor(float64(v))) }

// draw paints the whole dashboard for the current state.
func (p *panel) draw(c *canvas, m *vm.Model) {
	c.t.Clear(c.th.bg)
	p.sidebar(c, m)

	main := d2d.Rect{L: sideW, T: 8, R: c.w - 8, B: c.h - 8}
	c.round(main, 14, c.th.panel)
	c.ring(main, 14, c.th.line)
	p.topbar(c, m, main)

	body := d2d.Rect{L: main.L + 20, T: main.T + topH, R: main.R - 20, B: main.B - 20}
	switch p.view {
	case viewLimits:
		p.limitsView(c, m, body)
	case viewModels:
		p.modelsView(c, m, body)
	case viewProjects:
		p.projectsView(c, m, body)
	case viewSessions:
		p.sessionsView(c, m, body)
	case viewActivity:
		p.activityView(c, m, body)
	default:
		p.overview(c, m, body)
	}
	c.drawTip()
}

// ---- chrome ------------------------------------------------------------------

func themeName(mode string) string {
	switch mode {
	case "dark":
		return "Oscuro"
	case "light":
		return "Claro"
	}
	return "Automático"
}

func nextTheme(mode string) string {
	switch mode {
	case "auto":
		return "light"
	case "light":
		return "dark"
	}
	return "auto"
}

func (p *panel) sidebar(c *canvas, m *vm.Model) {
	th := c.th
	const x, w = 12, sideW - 22

	// Brand block.
	c.round(d2d.XYWH(x+4, 18, 32, 32), 9, th.ink)
	c.mark(x+4+7, 18+7, 18, d2d.RGB(claudeOrange))
	c.left("Claude Usage", sansB(13.5), d2d.XYWH(x+46, 17, w-46, 18), th.text)
	c.left(m.Plan, sans(11.5), d2d.XYWH(x+46, 34, w-46, 16), th.sub)

	y := float32(74)
	section := func(title string) {
		c.caption(title, x+10, y, th.faint)
		y += 22
	}
	row := func(ico, label string, selected bool, fn func()) (d2d.Rect, d2d.Color) {
		r := d2d.XYWH(x, y, w, 32)
		hot := c.click(r, fn)
		fg, f := th.sub, sans(12.5)
		switch {
		case selected:
			c.round(r, 8, th.panel)
			c.ring(r, 8, th.line)
			fg, f = th.text, sansB(12.5)
		case hot:
			c.round(r, 8, th.hover)
			fg = th.text
		}
		c.glyph(ico, 13, d2d.XYWH(x+8, y, 20, 32), fg)
		c.left(label, f, d2d.XYWH(x+36, y, w-44, 32), fg)
		y += 34
		return r, fg
	}
	nav := func(v int) {
		row(views[v].icon, views[v].name, p.view == v, func() { p.setView(v) })
	}

	section("General")
	nav(viewOverview)
	nav(viewLimits)
	y += 12
	section("Desglose")
	nav(viewModels)
	nav(viewProjects)
	nav(viewSessions)
	nav(viewActivity)
	y += 12
	section("Ajustes")
	cb := &p.u.cb
	mode := m.ThemeMode
	r, _ := row(icoTheme, "Tema", false, func() { cb.OnSetTheme(nextTheme(mode)) })
	c.right(themeName(mode), sans(11.5), d2d.Rect{L: r.L + 80, T: r.T, R: r.R - 10, B: r.B}, th.faint)
	auto := m.Autostart
	r, _ = row(icoStartup, "Iniciar con Windows", false, func() { cb.OnSetAutostart(!auto) })
	c.toggle(r.R-8, r.T+16, auto)
	r, fg := row(icoLink, "Uso en claude.ai", false, func() { winutil.OpenURL(usageURL) })
	c.right("↗", sans(12), d2d.Rect{L: r.L + 80, T: r.T, R: r.R - 12, B: r.B}, fg)
	row(icoExit, "Salir", false, cb.OnQuit)

	// Status card, pinned to the bottom. A problem gets up to two lines.
	const inW = w - 24
	var note []string
	noteCol := th.sub
	week := findLimit(m, api.KindWeeklyAll)
	switch {
	case m.StatusMsg != "":
		note, noteCol = c.wrap(m.StatusMsg, sans(11), inW, 2), th.warn
	case week != nil && week.Short != "":
		note = []string{"Reinicio " + week.Short}
	}
	extra := float32(0)
	if len(note) > 1 {
		extra = 14
	}
	ch := 100 + extra
	card := d2d.XYWH(x, c.h-12-ch, w, ch)
	if card.T < y+4 {
		return // window too short: the settings win
	}
	c.round(card, 10, th.panel)
	c.ring(card, 10, th.line)
	in := d2d.Rect{L: card.L + 12, T: card.T + 10, R: card.R - 12, B: card.B - 10}
	c.caption("Semana", in.L, in.T+1, th.sub)
	meter := d2d.XYWH(in.L, in.T+22, in.W(), 12)
	if week != nil {
		c.right(strconv.Itoa(week.Pct)+" %", monoB(11.5), d2d.Rect{L: in.L, T: in.T, R: in.R, B: in.T + 16}, th.text)
		c.ticks(meter, week.Frac, th.levelColor(week.Level), th.cell)
	} else {
		c.right("—", monoB(11.5), d2d.Rect{L: in.L, T: in.T, R: in.R, B: in.T + 16}, th.faint)
		c.ticks(meter, 0, th.ink, th.cell)
	}
	for i, l := range note {
		ly := in.T + 39 + float32(i)*14
		c.left(l, sans(11), d2d.Rect{L: in.L, T: ly, R: in.R, B: ly + 16}, noteCol)
	}
	foot := in.T + 62 + extra
	c.hline(in.L, in.R, foot, th.line)
	dot := th.faint
	switch m.Status {
	case "ok":
		dot = th.good
	case "stale":
		dot = th.warn
	case "auth", "error":
		dot = th.bad
	}
	if m.Demo {
		dot = th.accent
	}
	c.dot(in.L+4, foot+11, 3.5, dot)
	c.left(m.StatusTitle, sans(11.5), d2d.Rect{L: in.L + 14, T: foot + 3, R: in.R - 40, B: foot + 19}, th.text)
	c.right(m.UpdatedAt, mono(10.5), d2d.Rect{L: in.L, T: foot + 3, R: in.R, B: foot + 19}, th.faint)
}

// wrap breaks s into at most max lines no wider than w; what does not fit in
// the last one is left to the ellipsis of the text layout.
func (c *canvas) wrap(s string, f font, w float32, max int) []string {
	var lines []string
	cur := ""
	for _, word := range strings.Fields(s) {
		if cur == "" {
			cur = word
			continue
		}
		if try := cur + " " + word; c.textW(try, f) <= w || len(lines) == max-1 {
			cur = try
			continue
		}
		lines = append(lines, cur)
		cur = word
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

func findLimit(m *vm.Model, kind string) *vm.Limit {
	for i := range m.Limits {
		if m.Limits[i].Kind == kind {
			return &m.Limits[i]
		}
	}
	return nil
}

func (p *panel) subtitle(m *vm.Model) string {
	switch {
	case p.view == viewLimits:
		if m.UpdatedAt != "" {
			return "Lectura del plan · actualizada a las " + m.UpdatedAt
		}
		return "Lectura del plan"
	case !m.HasHist:
		return "Leyendo el historial local de Claude Code…"
	case p.view == viewOverview:
		return m.RangeLabel + " · actividad local de Claude Code"
	}
	return m.RangeLabel + " · " + m.ScanNote
}

func (p *panel) topbar(c *canvas, m *vm.Model, main d2d.Rect) {
	th := c.th
	c.left(views[p.view].name, big(19), d2d.XYWH(main.L+20, main.T+12, 300, 26), th.text)

	const bh = 32
	y := main.T + 17
	x := main.R - 16
	x = c.iconButton(x, y, bh, icoClose, false, p.hide) - 2
	pin := icoPin
	if p.pinned {
		pin = icoPinned
	}
	x = c.iconButton(x, y, bh, pin, p.pinned, p.togglePin) - 8
	x = c.button(x, y, bh, icoRefresh, "Actualizar", true, p.u.cb.OnRefresh) - 8
	if p.view != viewLimits {
		var opts []string
		var days []int
		sel := -1
		for _, d := range config.Ranges {
			if d > p.u.cfg.ScanDays {
				continue
			}
			if d == m.RangeDays {
				sel = len(opts)
			}
			opts = append(opts, strconv.Itoa(d)+" d")
			days = append(days, d)
		}
		x = c.segmented(x, y, bh, opts, sel, func(i int) { p.u.cb.OnSetRange(days[i]) }) - 8
	}
	c.left(p.subtitle(m), sans(12), d2d.Rect{L: main.L + 20, T: main.T + 38, R: x - 8, B: main.T + 54}, th.sub)
}

// ---- shared pieces -----------------------------------------------------------

// card paints a titled card and returns the rectangle left for its content.
func (c *canvas) card(r d2d.Rect, title, note string) d2d.Rect {
	c.round(r, 12, c.th.card)
	c.left(title, sansB(13), d2d.XYWH(r.L+16, r.T+12, r.W()-32, 18), c.th.text)
	if note != "" {
		c.right(note, sans(11.5), d2d.XYWH(r.L+16, r.T+12, r.W()-32, 18), c.th.sub)
	}
	return d2d.Rect{L: r.L + 16, T: r.T + 42, R: r.R - 16, B: r.B - 14}
}

// needsHistory draws a placeholder while the transcripts are still being
// read and reports whether the caller can draw its content.
func (c *canvas) needsHistory(m *vm.Model, r d2d.Rect) bool {
	if m.HasHist {
		return true
	}
	c.center("Leyendo el historial local…", sans(12.5), r, c.th.faint)
	return false
}

// strip draws a row of small figure cards.
func (c *canvas) strip(r d2d.Rect, stats []vm.Stat) {
	n := float32(len(stats))
	if n == 0 {
		return
	}
	w := (r.W() - (n-1)*gap) / n
	for i, s := range stats {
		b := d2d.XYWH(r.L+float32(i)*(w+gap), r.T, w, r.H())
		c.round(b, 12, c.th.card)
		c.caption(s.Label, b.L+14, b.T+11, c.th.sub)
		c.left(s.Value, big(18), d2d.XYWH(b.L+14, b.T+29, w-28, 26), c.th.text)
		if s.Hint != "" && b.H() >= stripTallH {
			c.left(s.Hint, sans(11), d2d.XYWH(b.L+14, b.T+57, w-28, 16), c.th.faint)
		}
	}
}

func (c *canvas) kpi(r d2d.Rect, k vm.KPI) {
	th := c.th
	c.round(r, 12, th.card)
	const sw, sh = 66, 40
	well := d2d.XYWH(r.R-12-sw, r.T+12, sw, sh)
	c.round(well, 8, th.well)
	c.bars(well.Inset(7), k.Spark, th.ink, th.accent)

	c.caption(k.Label, r.L+14, r.T+13, th.sub)
	c.left(k.Value, big(24), d2d.Rect{L: r.L + 14, T: r.T + 31, R: well.L - 6, B: r.T + 63}, th.text)
	x, y := r.L+14, r.B-28
	if k.Delta != "" {
		bg, fg := th.cell, th.sub
		if k.Dir > 0 {
			bg, fg = th.goodBg, th.good
		}
		x += c.chip(k.Delta, x, y, bg, fg) + 7
	}
	c.left(k.Hint, sans(11.5), d2d.Rect{L: x, T: y, R: r.R - 12, B: y + 18}, th.sub)
}

func (p *panel) trendCard(c *canvas, m *vm.Model, r d2d.Rect, title string) {
	in := c.card(r, title, "")
	if !c.needsHistory(m, in) {
		return
	}
	legendL := c.legend(r.R-16, r.T+13, m.Trend.Legend)
	// The unit sits after the title, when the legend leaves room for it.
	unit := "Tokens " + m.Trend.Unit
	if x := r.L + 16 + c.textW(title, sansB(13)) + 10; x+c.textW(unit, sans(11.5)) <= legendL-12 {
		c.left(unit, sans(11.5), d2d.Rect{L: x, T: r.T + 12, R: legendL - 12, B: r.T + 30}, c.th.faint)
	}
	c.round(in, 10, c.th.well)
	c.trend(d2d.Rect{L: in.L + 6, T: in.T + 12, R: in.R - 12, B: in.B - 4}, &m.Trend)
}

// ---- Resumen -----------------------------------------------------------------

func (p *panel) overview(c *canvas, m *vm.Model, r d2d.Rect) {
	const kh = 98
	kw := (r.W() - 3*gap) / 4
	for i, k := range m.KPIs {
		c.kpi(d2d.XYWH(r.L+float32(i)*(kw+gap), r.T, kw, kh), k)
	}
	y := r.T + kh + gap
	midH := floor((r.B - y - gap) * 0.57)
	leftW := floor((r.W() - gap) * 0.61)
	p.trendCard(c, m, d2d.XYWH(r.L, y, leftW, midH), "Tendencia de uso")
	p.shareCard(c, m, d2d.XYWH(r.L+leftW+gap, y, r.W()-leftW-gap, midH))
	p.recentCard(c, m, d2d.Rect{L: r.L, T: y + midH + gap, R: r.R, B: r.B})
}

// shareCard is the per-model breakdown next to the trend.
func (p *panel) shareCard(c *canvas, m *vm.Model, r d2d.Rect) {
	th := c.th
	in := c.card(r, "Por modelo", m.RangeLabel)
	if !c.needsHistory(m, in) {
		return
	}
	if len(m.Models) == 0 {
		c.center("Sin uso en este periodo", sans(12.5), in, th.faint)
		return
	}
	n := len(m.Models)
	if n > 5 {
		n = 5
	}
	rowH := floor(in.H() / float32(n))
	if rowH > 50 {
		rowH = 50
	}
	for n > 1 && rowH < 38 {
		n--
		rowH = floor(in.H() / float32(n))
	}
	for i := 0; i < n; i++ {
		row := &m.Models[i]
		y := in.T + float32(i)*rowH
		c.round(d2d.XYWH(in.L, y+5, 8, 8), 2, c.seriesColor(i))
		c.left(row.Name, sansB(12.5), d2d.XYWH(in.L+14, y, in.W()-150, 18), th.text)
		c.right(row.Tokens, monoB(11.5), d2d.Rect{L: in.L, T: y, R: in.R - 54, B: y + 18}, th.text)
		c.right(row.Pct, mono(11), d2d.Rect{L: in.R - 52, T: y, R: in.R, B: y + 18}, th.sub)
		c.ticks(d2d.XYWH(in.L, y+24, in.W(), 12), row.Share, c.seriesColor(i), th.cell)
	}
}

func (p *panel) recentCard(c *canvas, m *vm.Model, r d2d.Rect) {
	th := c.th
	in := c.card(r, "Sesiones recientes", "")
	link := "Ver todas  →"
	lw := c.textW(link, sansB(11.5)) + 16
	lr := d2d.XYWH(r.R-12-lw, r.T+9, lw, 24)
	if c.click(lr, func() { p.setView(viewSessions) }) {
		c.round(lr, 7, th.hover)
		c.center(link, sansB(11.5), lr, th.text)
	} else {
		c.center(link, sansB(11.5), lr, th.sub)
	}
	if !c.needsHistory(m, in) {
		return
	}
	// Headless runs (hooks, scripts) would crowd out the conversations here;
	// the full list has them.
	var recent []int
	for i := range m.Sessions {
		if !m.Sessions[i].Auto {
			recent = append(recent, i)
		}
		if len(recent) == 12 {
			break
		}
	}
	c.table(d2d.Rect{L: in.L, T: in.T - 6, R: in.R, B: in.B + 6}, table{
		cols: []column{
			{title: "Sesión"}, {title: "Proyecto", w: 150}, {title: "Modelo", w: 92},
			{title: "Actividad", w: 96}, {title: "Prompts", w: 58, right: true}, {title: "Tokens", w: 72, right: true},
		},
		rows: len(recent),
		rowH: 30,
		cell: func(row, col int, cr d2d.Rect, _ bool) {
			s := &m.Sessions[recent[row]]
			switch col {
			case 0:
				c.left(s.Title, sans(12.5), cr, th.text)
			case 1:
				c.left(s.Project, sans(12), cr, th.sub)
			case 2:
				c.left(s.Model, sans(12), cr, th.sub)
			case 3:
				c.left(s.When, sans(12), cr, th.sub)
			case 4:
				c.right(s.Prompts, mono(11.5), cr, th.sub)
			case 5:
				c.right(s.Tokens, monoB(11.5), cr, th.text)
			}
		},
	})
}

// ---- Límites -----------------------------------------------------------------

func (p *panel) limitsView(c *canvas, m *vm.Model, r d2d.Rect) {
	th := c.th
	leftW := floor((r.W() - gap) * 0.6)
	left := d2d.XYWH(r.L, r.T, leftW, r.H())
	right := d2d.Rect{L: left.R + gap, T: r.T, R: r.R, B: r.B}

	if len(m.Limits) == 0 {
		c.round(left, 12, th.card)
		msg := m.StatusMsg
		if msg == "" {
			msg = "Todavía no hay una lectura del plan"
		}
		c.center(msg, sans(12.5), left, th.faint)
	} else {
		n := float32(len(m.Limits))
		h := floor((left.H() - (n-1)*gap) / n)
		if h > 132 {
			h = 132
		}
		for i := range m.Limits {
			p.limitCard(c, &m.Limits[i], d2d.XYWH(left.L, left.T+float32(i)*(h+gap), left.W(), h))
		}
		// What the orange mark on the meters means.
		ly := left.T + n*(h+gap) + 2
		if ly+16 <= left.B {
			c.fill(d2d.XYWH(left.L+2, ly+2, 2, 12), th.accent)
			c.left("Tiempo transcurrido de la ventana: con el uso a su izquierda vas con margen.",
				sans(11.5), d2d.Rect{L: left.L + 12, T: ly, R: left.R, B: ly + 16}, th.faint)
		}
	}

	// Right column: where the week goes.
	y := right.T
	if n := len(m.Surfaces); n > 0 {
		h := float32(42+14) + float32(n)*38
		in := c.card(d2d.XYWH(right.L, y, right.W(), h), "Por superficie", "semana en curso")
		for i, s := range m.Surfaces {
			ry := in.T + float32(i)*38
			c.left(s.Name, sansB(12.5), d2d.XYWH(in.L, ry, 120, 18), th.text)
			c.left(s.Value, sans(11), d2d.Rect{L: in.L + c.textW(s.Name, sansB(12.5)) + 8, T: ry + 1, R: in.R - 50, B: ry + 18}, th.faint)
			c.right(s.Pct, monoB(11.5), d2d.Rect{L: in.R - 60, T: ry, R: in.R, B: ry + 18}, th.text)
			c.ticks(d2d.XYWH(in.L, ry+22, in.W(), 8), s.Frac, th.ink, th.cell)
		}
		y += h + gap
	}

	const footH = 86
	if rest := right.B - footH - gap - y; rest >= 100 {
		in := c.card(d2d.XYWH(right.L, y, right.W(), rest), "Semana del plan", "tokens en Claude Code")
		if c.needsHistory(m, in) {
			shown := 0
			for i := range m.Models {
				row := &m.Models[i]
				ry := in.T + float32(shown)*28
				if row.Week == "—" {
					continue
				}
				if ry+24 > in.B {
					break
				}
				if shown > 0 {
					c.hline(in.L, in.R, ry, th.line.Alpha(0.6))
				}
				c.round(d2d.XYWH(in.L, ry+10, 8, 8), 2, c.seriesColor(i))
				c.left(row.Name, sans(12.5), d2d.XYWH(in.L+14, ry, in.W()-110, 28), th.text)
				c.right(row.Week, monoB(11.5), d2d.Rect{L: in.R - 100, T: ry, R: in.R, B: ry + 28}, th.text)
				shown++
			}
			if shown == 0 {
				c.center("Sin uso local desde el reinicio semanal", sans(12), in, th.faint)
			}
		}
	}

	foot := d2d.Rect{L: right.L, T: right.B - footH, R: right.R, B: right.B}
	c.round(foot, 12, th.card)
	c.left("Los límites vienen del mismo servicio que", sans(11.5), d2d.XYWH(foot.L+16, foot.T+12, foot.W()-32, 16), th.sub)
	c.left("usa /usage en Claude Code.", sans(11.5), d2d.XYWH(foot.L+16, foot.T+28, foot.W()-32, 16), th.sub)
	c.button(foot.L+16+c.buttonW("Ver en claude.ai", icoLink), foot.T+50, 26, icoLink, "Ver en claude.ai", false,
		func() { winutil.OpenURL(usageURL) })
}

// buttonW is the width button() gives a label.
func (c *canvas) buttonW(label, ico string) float32 {
	w := c.textW(label, sansB(12)) + 24
	if ico != "" {
		w += 20
	}
	return w
}

func (p *panel) limitCard(c *canvas, l *vm.Limit, r d2d.Rect) {
	th := c.th
	c.round(r, 12, th.card)
	col := th.levelColor(l.Level)
	c.left(l.Title, sansB(13.5), d2d.XYWH(r.L+18, r.T+14, r.W()-170, 18), th.text)
	c.left(l.Caption, sans(11.5), d2d.XYWH(r.L+18, r.T+33, r.W()-170, 16), th.sub)
	c.right(strconv.Itoa(l.Pct)+" %", big(28), d2d.Rect{L: r.R - 150, T: r.T + 10, R: r.R - 18, B: r.T + 50}, col)

	meter := d2d.XYWH(r.L+18, r.T+64, r.W()-36, 20)
	c.ticks(meter, l.Frac, col, th.cell)
	c.pace(meter, l.Pace, th.accent)

	foot := d2d.Rect{L: r.L + 18, T: meter.B + 9, R: r.R - 18, B: meter.B + 25}
	if foot.B > r.B-4 {
		return
	}
	c.left(l.Reset, sans(11.5), foot, th.sub)
	note := th.sub
	if l.Level > vm.LevelOK {
		note = col
	}
	rw := c.textW(l.Reset, sans(11.5))
	c.right(l.Note, sans(11.5), d2d.Rect{L: foot.L + rw + 12, T: foot.T, R: foot.R, B: foot.B}, note)
}

// ---- Modelos -----------------------------------------------------------------

func (p *panel) modelsView(c *canvas, m *vm.Model, r d2d.Rect) {
	th := c.th
	top := floor(r.H() * 0.45)
	p.trendCard(c, m, d2d.XYWH(r.L, r.T, r.W(), top), "Uso por modelo")
	in := c.card(d2d.Rect{L: r.L, T: r.T + top + gap, R: r.R, B: r.B}, "Detalle por modelo", m.RangeLabel)
	if !c.needsHistory(m, in) {
		return
	}
	c.table(d2d.Rect{L: in.L, T: in.T - 6, R: in.R, B: in.B + 6}, table{
		cols: []column{
			{title: "Modelo"}, {title: "Tokens", w: 70, right: true}, {title: "Cuota", w: 112},
			{title: "Entrada", w: 60, right: true}, {title: "Salida", w: 60, right: true},
			{title: "Caché escr.", w: 78, right: true}, {title: "Caché leída", w: 78, right: true},
			{title: "Subagentes", w: 74, right: true}, {title: "Semana plan", w: 78, right: true},
		},
		rows:   len(m.Models),
		rowH:   34,
		key:    "models",
		offset: p.offset("models"),
		cell: func(row, col int, cr d2d.Rect, _ bool) {
			s := &m.Models[row]
			switch col {
			case 0:
				c.round(d2d.XYWH(cr.L, cr.T+13, 8, 8), 2, c.seriesColor(row))
				c.left(s.Name, sansB(12.5), d2d.Rect{L: cr.L + 14, T: cr.T, R: cr.R, B: cr.B}, th.text)
			case 1:
				c.right(s.Tokens, monoB(11.5), cr, th.text)
			case 2:
				c.ticks(d2d.Rect{L: cr.L, T: cr.T + 12, R: cr.R - 50, B: cr.B - 12}, s.Share, c.seriesColor(row), th.cell)
				c.right(s.Pct, mono(11), cr, th.sub)
			case 3:
				c.right(s.In, mono(11.5), cr, th.sub)
			case 4:
				c.right(s.Out, mono(11.5), cr, th.sub)
			case 5:
				c.right(s.CacheW, mono(11.5), cr, th.sub)
			case 6:
				c.right(s.CacheR, mono(11.5), cr, th.sub)
			case 7:
				c.right(s.Side, mono(11.5), cr, th.sub)
			case 8:
				c.right(s.Week, mono(11.5), cr, th.text)
			}
		},
	})
}

// ---- Proyectos ---------------------------------------------------------------

// Height of a strip of figures: plain, and with a line of context under each.
const (
	stripH     = 68
	stripTallH = 84
)

func (p *panel) projectsView(c *canvas, m *vm.Model, r d2d.Rect) {
	th := c.th
	c.strip(d2d.XYWH(r.L, r.T, r.W(), stripH), totalsOrBlank(m))
	in := c.card(d2d.Rect{L: r.L, T: r.T + stripH + gap, R: r.R, B: r.B}, "Uso por proyecto",
		strconv.Itoa(len(m.Projects))+" proyectos")
	if !c.needsHistory(m, in) {
		return
	}
	c.table(d2d.Rect{L: in.L, T: in.T - 6, R: in.R, B: in.B + 6}, table{
		cols: []column{
			{title: "Proyecto"}, {title: "Tokens", w: 72, right: true}, {title: "Cuota", w: 128},
			{title: "Sesiones", w: 60, right: true}, {title: "Prompts", w: 56, right: true},
			{title: "Modelo principal", w: 108}, {title: "Última actividad", w: 104, right: true},
		},
		rows:   len(m.Projects),
		rowH:   44,
		key:    "projects",
		offset: p.offset("projects"),
		cell: func(row, col int, cr d2d.Rect, _ bool) {
			s := &m.Projects[row]
			switch col {
			case 0:
				if s.Path == "" {
					c.left(s.Name, sansB(12.5), cr, th.text)
					break
				}
				c.left(s.Name, sansB(12.5), d2d.Rect{L: cr.L, T: cr.T + 6, R: cr.R, B: cr.T + 24}, th.text)
				c.left(s.Path, mono(10), d2d.Rect{L: cr.L, T: cr.T + 23, R: cr.R, B: cr.T + 38}, th.faint)
			case 1:
				c.right(s.Tokens, monoB(11.5), cr, th.text)
			case 2:
				c.ticks(d2d.Rect{L: cr.L, T: cr.T + 16, R: cr.R - 50, B: cr.B - 16}, s.Share, th.ink, th.cell)
				c.right(s.Pct, mono(11), cr, th.sub)
			case 3:
				c.right(s.Sessions, mono(11.5), cr, th.sub)
			case 4:
				c.right(s.Prompts, mono(11.5), cr, th.sub)
			case 5:
				c.left(s.Model, sans(12), cr, th.sub)
			case 6:
				c.right(s.Last, sans(12), cr, th.sub)
			}
		},
	})
}

func totalsOrBlank(m *vm.Model) []vm.Stat {
	if len(m.Totals) > 0 {
		return m.Totals
	}
	return []vm.Stat{{Label: "Tokens", Value: "—"}, {Label: "Prompts", Value: "—"}, {Label: "Sesiones", Value: "—"},
		{Label: "Respuestas", Value: "—"}, {Label: "Días activos", Value: "—"}}
}

// ---- Sesiones ----------------------------------------------------------------

func (p *panel) sessionsView(c *canvas, m *vm.Model, r d2d.Rect) {
	th := c.th
	c.strip(d2d.XYWH(r.L, r.T, r.W(), stripH), totalsOrBlank(m))
	in := c.card(d2d.Rect{L: r.L, T: r.T + stripH + gap, R: r.R, B: r.B}, "Sesiones",
		strconv.Itoa(len(m.Sessions))+" en el periodo · más recientes primero")
	if !c.needsHistory(m, in) {
		return
	}
	c.table(d2d.Rect{L: in.L, T: in.T - 6, R: in.R, B: in.B + 6}, table{
		cols: []column{
			{title: "Sesión"}, {title: "Proyecto", w: 110}, {title: "Modelo", w: 76},
			{title: "Actividad", w: 86}, {title: "Tiempo activo", w: 88, right: true},
			{title: "Prompts", w: 52, right: true}, {title: "Tokens", w: 108, right: true},
		},
		rows:   len(m.Sessions),
		rowH:   34,
		key:    "sessions",
		offset: p.offset("sessions"),
		cell: func(row, col int, cr d2d.Rect, _ bool) {
			s := &m.Sessions[row]
			switch col {
			case 0:
				tr := cr
				if s.Sub {
					// Sessions that delegated work to subagents carry a tag.
					tr.R -= 44
					w := c.textW(s.Title, sans(12.5))
					x := cr.L + w + 8
					if x > tr.R+6 {
						x = tr.R + 6
					}
					c.chip("SUB", x, cr.T+8, th.cell, th.sub)
				}
				fg := th.text
				if s.Auto {
					fg = th.faint
				}
				c.left(s.Title, sans(12.5), tr, fg)
			case 1:
				c.left(s.Project, sans(12), cr, th.sub)
			case 2:
				c.left(s.Model, sans(12), cr, th.sub)
			case 3:
				c.left(s.When, sans(12), cr, th.sub)
			case 4:
				c.right(s.Dur, mono(11.5), cr, th.sub)
			case 5:
				c.right(s.Prompts, mono(11.5), cr, th.sub)
			case 6:
				c.ticks(d2d.Rect{L: cr.L, T: cr.T + 12, R: cr.R - 66, B: cr.B - 12}, s.Share, th.ink, th.cell)
				c.right(s.Tokens, monoB(11.5), cr, th.text)
			}
		},
	})
}

// ---- Actividad ---------------------------------------------------------------

func (p *panel) activityView(c *canvas, m *vm.Model, r d2d.Rect) {
	th := c.th
	stats := m.Activity.Stats
	if len(stats) == 0 {
		stats = []vm.Stat{{Label: "Racha", Value: "—"}, {Label: "Días activos", Value: "—"},
			{Label: "Día pico", Value: "—"}, {Label: "Media diaria", Value: "—"}, {Label: "Hora pico", Value: "—"}}
	}
	c.strip(d2d.XYWH(r.L, r.T, r.W(), stripTallH), stats)

	// The hour grid takes the full width; the calendar and the kinds of token
	// share what is left under it.
	y := r.T + stripTallH + gap
	heatH := floor((r.B - y - gap) * 0.46)
	in := c.card(d2d.XYWH(r.L, y, r.W(), heatH), "Cuándo usas Claude", "día de la semana × hora · "+m.RangeLabel)
	if c.needsHistory(m, in) {
		c.round(in, 10, th.well)
		c.heat(in.Inset(12), &m.Activity)
	}

	y += heatH + gap
	calW := floor((r.W() - gap) * 0.54)
	in = c.card(d2d.Rect{L: r.L, T: y, R: r.L + calW, B: r.B}, "Calendario", strconv.Itoa(len(m.Activity.Days))+" días")
	if c.needsHistory(m, in) {
		c.round(in, 10, th.well)
		c.calendar(in.Inset(12), m.Activity.Days)
	}

	in = c.card(d2d.Rect{L: r.L + calW + gap, T: y, R: r.R, B: r.B}, "Tipos de token", m.RangeLabel)
	if c.needsHistory(m, in) && len(m.Activity.Kinds) > 0 {
		rowH := floor(in.H() / float32(len(m.Activity.Kinds)))
		if rowH > 50 {
			rowH = 50
		}
		for i, k := range m.Activity.Kinds {
			ky := in.T + float32(i)*rowH
			c.left(k.Name, sansB(12.5), d2d.XYWH(in.L, ky, in.W()-150, 18), th.text)
			c.right(k.Value, monoB(11.5), d2d.Rect{L: in.L, T: ky, R: in.R - 54, B: ky + 18}, th.text)
			c.right(k.Pct, mono(11), d2d.Rect{L: in.R - 52, T: ky, R: in.R, B: ky + 18}, th.sub)
			c.ticks(d2d.XYWH(in.L, ky+24, in.W(), 12), k.Frac, th.ink, th.cell)
		}
	}
}
