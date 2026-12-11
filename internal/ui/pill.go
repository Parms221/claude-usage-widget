//go:build windows

package ui

import (
	"fmt"
	"log"
	"math"
	"strconv"

	"github.com/Parms221/claude-usage-widget/internal/d2d"
	"github.com/Parms221/claude-usage-widget/internal/vm"
	"github.com/Parms221/claude-usage-widget/internal/winutil"
)

const (
	pillHoverTimer = 1
	// While the cursor is over the pill its position is re-checked this
	// often, in case the "mouse left" notification never arrives.
	pillHoverCheckMs = 400
)

// pill is the widget in the taskbar: a child window of Shell_TrayWnd drawn
// with per-pixel alpha, so it has no background of its own — whatever the
// taskbar looks like (color, transparency, theme) simply shows through.
//
// Being a child of the taskbar it cannot be covered by it, hides with it
// when a full-screen app runs and needs no topmost tricks. The price is that
// Explorer owns its fate: the parenting can fail or be undone while the shell
// starts, and the window dies when Explorer restarts. So the attachment is
// re-verified periodically and the pill is rebuilt when needed; until it
// holds, the pill floats next to the taskbar.
type pill struct {
	u      *UI
	hwnd   uintptr
	surf   *winutil.Surface
	target *d2d.Target

	attached   bool
	attachNote string // last logged attach outcome (retries log changes only)
	dead       bool   // destroyed along with the taskbar
	destroying bool   // being destroyed by us, not by Explorer

	hover, pressed bool
}

func (p *pill) create() error {
	var err error
	if p.target == nil {
		if p.target, err = p.u.f.NewTarget(true); err != nil {
			return err
		}
	}
	hwnd, err := winutil.CreateWindow(p.u.title+" · pastilla", winutil.StylePopup,
		winutil.ExToolWindow|winutil.ExNoActivate|winutil.ExTopmost, 10, 10, p.proc)
	if err != nil {
		return err
	}
	p.hwnd = hwnd
	p.dead, p.attached = false, false
	p.hover, p.pressed = false, false
	if p.u.cfg.OverlayTaskbar {
		p.tryAttach()
	}
	// A window that is layered *before* it becomes a child of the taskbar is
	// never composed there; it must turn layered once it is already inside.
	winutil.AddExStyle(hwnd, winutil.ExLayered)
	p.refresh()
	return nil
}

func (p *pill) destroy() {
	if p.hwnd == 0 {
		return
	}
	p.destroying = true
	winutil.DestroyWindow(p.hwnd)
	p.destroying = false
	p.hwnd = 0
	p.attached = false
}

// rebuild replaces the window with a fresh one (attached again if possible).
func (p *pill) rebuild() {
	p.destroy()
	if err := p.create(); err != nil {
		p.note(fmt.Sprintf("no se pudo crear la pastilla: %v", err))
	}
}

func (p *pill) tryAttach() {
	tb := winutil.FindTaskbar()
	if tb == 0 {
		p.note("taskbar no encontrado; pastilla en modo flotante")
		return
	}
	if err := winutil.AttachToTaskbar(p.hwnd, tb); err != nil {
		p.note(fmt.Sprintf("no se pudo integrar la pastilla al taskbar (%v); modo flotante, se reintentará", err))
		return
	}
	p.attached = true
	p.note("pastilla integrada al taskbar")
}

// note logs attach outcomes only when they change: the retries must not
// flood the log while the shell is unavailable.
func (p *pill) note(msg string) {
	if msg != p.attachNote {
		p.attachNote = msg
		log.Printf("ui: %s", msg)
	}
}

// ensureAttached verifies that the pill really lives inside the taskbar and
// rebuilds it when it does not (never attached, orphaned, or destroyed).
func (p *pill) ensureAttached() {
	if !p.u.cfg.OverlayTaskbar {
		if p.dead || p.hwnd == 0 {
			p.rebuild()
		}
		return
	}
	tb := winutil.FindTaskbar()
	if !p.dead && p.hwnd != 0 && p.attached && tb != 0 && winutil.ParentOf(p.hwnd) == tb {
		return
	}
	if p.attached && !p.dead {
		log.Printf("ui: la pastilla quedó fuera del taskbar (padre %#x, taskbar %#x); reintegrando",
			winutil.ParentOf(p.hwnd), tb)
		p.attachNote = "" // log the outcome of the repair
	}
	p.rebuild()
}

// ---- layout and drawing ------------------------------------------------------

// pillLayout is the pill's content, measured in logical pixels.
type pillLayout struct {
	w, h        float32
	pct, left   string
	pctW, leftW float32
	bar         bool
}

const (
	pillPad  = 10
	pillIcon = 16
	pillBarW = 30
)

func (p *pill) layout(m *vm.Model, scale float32, height float32) pillLayout {
	l := pillLayout{h: height, pct: "—"}
	f := p.u.f
	fonts := &p.u.fonts
	measure := func(s string, size float32, weight int) float32 {
		w, _ := f.Measure(s, d2d.Font{Family: fonts.sans, Size: size * scale, Weight: weight})
		return float32(math.Ceil(float64(w/scale))) + 1
	}
	if m.Pill.Has {
		l.pct = strconv.Itoa(m.Pill.Pct) + " %"
		l.bar = true
		l.left = m.Pill.Left
		if !m.Pill.Live {
			l.left = ""
		}
	}
	l.pctW = measure(l.pct, 12.5, 600)
	l.w = pillPad + pillIcon + 8 + l.pctW + pillPad
	if l.bar {
		l.w += 8 + pillBarW
	}
	if l.left != "" {
		l.leftW = measure(l.left, 12, 400)
		l.w += 8 + l.leftW
	}
	return l
}

// refresh lays the pill out for the current model, moves it into place and
// redraws it. Called whenever the model, the theme or the screen changes.
func (p *pill) refresh() {
	if p.dead || p.hwnd == 0 {
		return
	}
	u := p.u
	scale := float32(winutil.DpiFor(p.hwnd)) / 96
	if ForceScale > 0 {
		scale = float32(ForceScale)
	}
	px := func(v float32) int { return int(math.Round(float64(v * scale))) }

	// Height: the taskbar's, minus the margin its own buttons keep.
	height := float32(40)
	var tb uintptr
	var client winutil.Rect
	if p.attached {
		tb = winutil.FindTaskbar()
		client = winutil.ClientRect(tb)
		if h := float32(client.Height())/scale - 8; h >= 24 && h < height {
			height = h
		}
	}
	l := p.layout(u.model, scale, height)
	w, h := px(l.w), px(l.h)
	margin := px(float32(u.cfg.MarginX))

	if p.attached {
		winutil.SetChildBounds(p.hwnd, margin, (int(client.Height())-h)/2, w, h)
	} else {
		// Floating fallback: just inside the work area, on the taskbar's side.
		mon, work := winutil.MonitorRects(0)
		y := int(work.Bottom) - h - px(6)
		if work.Top > mon.Top {
			y = int(work.Top) + px(6)
		}
		winutil.SetBounds(p.hwnd, int(work.Left)+margin, y, w, h, false)
	}
	p.draw(l, scale, w, h)
}

func (p *pill) draw(l pillLayout, scale float32, w, h int) {
	if p.surf == nil || p.surf.W != w || p.surf.H != h {
		p.surf.Free()
		var err error
		if p.surf, err = winutil.NewSurface(w, h); err != nil {
			p.surf = nil
			log.Printf("ui: superficie de la pastilla: %v", err)
			return
		}
	}
	t := p.target
	if err := t.Begin(p.surf.DC, w, h); err != nil {
		log.Printf("ui: %v", err)
		return
	}
	m := p.u.model
	// The pill sits on the taskbar, which follows the "Windows mode" theme.
	fg := d2d.RGB(0xFFFFFF)
	if winutil.SystemUsesLightTheme() {
		fg = d2d.RGB(0x000000)
	}
	s := func(v float32) float32 { return float32(math.Round(float64(v * scale))) }

	t.Clear(d2d.Color{})
	// Fully transparent pixels do not receive the mouse: an imperceptible
	// alpha over the whole rectangle makes all of it clickable.
	t.FillRect(d2d.XYWH(0, 0, float32(w), float32(h)), d2d.Color{A: 1.0 / 255})
	switch {
	case p.pressed:
		t.FillRoundRect(d2d.XYWH(0, 0, float32(w), float32(h)), s(6), fg.Alpha(0.06))
	case p.hover:
		t.FillRoundRect(d2d.XYWH(0, 0, float32(w), float32(h)), s(6), fg.Alpha(0.10))
	}

	x := float32(pillPad)
	mid := l.h / 2
	t.FillPath(p.u.logo, s(x), s(mid-pillIcon/2), scale*pillIcon/24, d2d.RGB(claudeOrange))
	x += pillIcon + 8

	sansFont := p.u.fonts.sans
	rect := func(x, w float32) d2d.Rect { return d2d.Rect{L: s(x), T: 0, R: s(x + w), B: float32(h)} }
	pct := fg.Alpha(0.96)
	if !m.Pill.Has {
		pct = fg.Alpha(0.55)
	}
	t.Text(l.pct, d2d.Font{Family: sansFont, Size: 12.5 * scale, Weight: 600}, rect(x, l.pctW), pct, d2d.AlignStart, d2d.AlignCenter)
	x += l.pctW

	if l.bar {
		x += 8
		fill := d2d.RGB(claudeOrange)
		switch m.Pill.Level {
		case vm.LevelWarn:
			fill = d2d.RGB(0xE5A83B)
		case vm.LevelCritical:
			fill = d2d.RGB(0xF0605D)
		}
		track := d2d.Rect{L: s(x), T: s(mid - 2), R: s(x + pillBarW), B: s(mid + 2)}
		t.FillRoundRect(track, s(2), fg.Alpha(0.2))
		if fw := float32(m.Pill.Frac) * track.W(); fw > 0 {
			if min := s(3); fw < min {
				fw = min
			}
			t.FillRoundRect(d2d.Rect{L: track.L, T: track.T, R: track.L + fw, B: track.B}, s(2), fill)
		}
		x += pillBarW
	}
	if l.left != "" {
		x += 8
		t.Text(l.left, d2d.Font{Family: sansFont, Size: 12 * scale, Weight: 400}, rect(x, l.leftW), fg.Alpha(0.7), d2d.AlignStart, d2d.AlignCenter)
	}

	recreate, err := t.End()
	if err != nil {
		log.Printf("ui: %v", err)
	}
	if recreate {
		t.Release()
		if p.target, err = p.u.f.NewTarget(true); err != nil {
			log.Printf("ui: recreando el destino de dibujo: %v", err)
		}
		return
	}
	if err := p.surf.PresentLayered(p.hwnd); err != nil {
		p.note(fmt.Sprintf("no se pudo presentar la pastilla: %v", err))
	}
}

// ---- input -------------------------------------------------------------------

func (p *pill) setHover(on bool) {
	if p.hover == on && (on || !p.pressed) {
		return
	}
	p.hover = on
	if on {
		winutil.TrackLeave(p.hwnd)
		winutil.SetTimer(p.hwnd, pillHoverTimer, pillHoverCheckMs)
	} else {
		p.pressed = false
		winutil.KillTimer(p.hwnd, pillHoverTimer)
	}
	p.refresh()
}

// checkHover clears a hover state the cursor is no longer backing. The leave
// notification can get lost when the taskbar hides or another window takes
// the screen, which would otherwise leave the pill highlighted for good.
func (p *pill) checkHover() {
	if (p.hover || p.pressed) && p.hwnd != 0 && !p.dead &&
		!(winutil.IsVisible(p.hwnd) && winutil.CursorIn(p.hwnd)) {
		p.setHover(false)
	}
}

func (p *pill) proc(hwnd uintptr, msg uint32, wp, lp uintptr) (bool, uintptr) {
	switch msg {
	case winutil.WMEraseBkgnd:
		return true, 1
	case winutil.WMPaint:
		winutil.Validate(hwnd) // the content is pushed with UpdateLayeredWindow
		return true, 0
	case winutil.WMMouseActivate:
		return true, winutil.MANoActivate

	case winutil.WMMouseMove:
		if hwnd == p.hwnd {
			p.setHover(true)
		}
		return true, 0
	case winutil.WMMouseLeave:
		if hwnd == p.hwnd {
			p.setHover(false)
		}
		return true, 0
	case winutil.WMTimer:
		if hwnd == p.hwnd && wp == pillHoverTimer {
			p.checkHover()
		}
		return true, 0
	case winutil.WMLButtonDown, winutil.WMLButtonDblClk:
		if hwnd == p.hwnd {
			p.pressed = true
			p.refresh()
		}
		return true, 0
	case winutil.WMLButtonUp:
		if hwnd == p.hwnd {
			p.pressed = false
			p.refresh()
			p.u.panel.toggle()
		}
		return true, 0

	case winutil.WMDestroy:
		if hwnd == p.hwnd && !p.destroying {
			// Explorer is going away and takes the pill with it; the
			// TaskbarCreated broadcast (or the next check) brings it back.
			p.dead, p.attached, p.hwnd = true, false, 0
			p.hover, p.pressed = false, false
			log.Printf("ui: pastilla destruida junto con el taskbar")
		}
	}
	return false, 0
}
