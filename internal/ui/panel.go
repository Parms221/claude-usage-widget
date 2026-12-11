//go:build windows

package ui

import (
	"log"
	"math"
	"time"

	"github.com/Parms221/claude-usage-widget/internal/d2d"
	"github.com/Parms221/claude-usage-widget/internal/winutil"
)

const (
	wmDispatch  = winutil.WMApp + 1
	wmNCHitTest = 0x0084
	htClient    = 1
	htCaption   = 2
)

// panel is the dashboard: a top-level popup that opens next to the pill. It
// is also the window that lives as long as the app does, so it is the one
// that receives broadcasts and the work queued from other goroutines.
type panel struct {
	u      *UI
	hwnd   uintptr
	surf   *winutil.Surface
	target *d2d.Target

	open     bool
	pinned   bool
	closedAt time.Time // when it last hid itself (see toggle)
	dirty    bool
	scale    float32 // device pixels per logical pixel

	view    int
	offsets map[string]*float32 // scroll position per table

	mx, my   float32 // cursor in logical pixels; negative when outside
	tracking bool
	hits     []hit
	areas    []scrollArea
	hand     bool
}

func (p *panel) create() error {
	p.offsets = map[string]*float32{}
	p.mx, p.my = -1, -1
	p.scale = 1
	hwnd, err := winutil.CreateWindow(p.u.title, winutil.StylePopup,
		winutil.ExToolWindow|winutil.ExTopmost, panelW, panelH, p.proc)
	if err != nil {
		return err
	}
	p.hwnd = hwnd
	winutil.SetRoundCorners(hwnd, true)
	if p.target, err = p.u.f.NewTarget(false); err != nil {
		return err
	}
	return nil
}

func (p *panel) offset(key string) *float32 {
	if o, ok := p.offsets[key]; ok {
		return o
	}
	o := new(float32)
	p.offsets[key] = o
	return o
}

func (p *panel) invalidate() {
	p.dirty = true
	if p.open {
		winutil.Invalidate(p.hwnd)
	}
}

func (p *panel) setView(v int) {
	p.view = v
	p.invalidate()
}

func (p *panel) togglePin() {
	p.pinned = !p.pinned
	p.invalidate()
}

// ---- open / close ------------------------------------------------------------

// toggle answers a click on the pill.
func (p *panel) toggle() {
	if p.open {
		p.hide()
		return
	}
	// If this same click already closed the panel by taking the focus away,
	// the intent was "close": do not bounce it back open.
	if time.Since(p.closedAt) < 300*time.Millisecond {
		return
	}
	p.show()
}

func (p *panel) show() {
	p.open = true
	p.u.open.Store(true)
	p.dirty = true
	p.place()
	winutil.Activate(p.hwnd)
	if cb := p.u.cb.OnPanelShown; cb != nil {
		cb()
	}
}

func (p *panel) hide() {
	if !p.open {
		return
	}
	p.open = false
	p.u.open.Store(false)
	p.closedAt = time.Now()
	p.mx, p.my = -1, -1
	winutil.Hide(p.hwnd)
}

// place sizes the panel for the monitor and opens it against the edge the
// pill is on: under a taskbar at the top, over one at the bottom.
func (p *panel) place() {
	anchor := p.u.pill.hwnd
	mon, work := winutil.MonitorRects(anchor)
	dpi := 96
	if anchor != 0 {
		dpi = winutil.DpiFor(anchor)
	}
	scale := float64(dpi) / 96
	if ForceScale > 0 {
		scale = ForceScale
	}
	margin := int(math.Round(10 * scale))
	w := int(math.Round(panelW * scale))
	h := int(math.Round(panelH * scale))
	if max := int(work.Width()) - 2*margin; w > max {
		w = max
	}
	if max := int(work.Height()) - 2*margin; h > max {
		h = max
	}

	x := int(work.Left) + margin
	top := false
	if anchor != 0 {
		pr := winutil.WindowRect(anchor)
		x = int(pr.Left)
		top = (pr.Top+pr.Bottom)/2 < (mon.Top+mon.Bottom)/2
	}
	if max := int(work.Right) - margin - w; x > max {
		x = max
	}
	if min := int(work.Left) + margin; x < min {
		x = min
	}
	y := int(work.Bottom) - margin - h
	if top {
		y = int(work.Top) + margin
	}
	p.scale = float32(scale)
	winutil.SetBounds(p.hwnd, x, y, w, h, true)
}

// ---- drawing -----------------------------------------------------------------

func (p *panel) render() {
	rc := winutil.ClientRect(p.hwnd)
	w, h := int(rc.Width()), int(rc.Height())
	if w < 1 || h < 1 {
		return
	}
	if p.surf == nil || p.surf.W != w || p.surf.H != h {
		p.surf.Free()
		var err error
		if p.surf, err = winutil.NewSurface(w, h); err != nil {
			p.surf = nil
			log.Printf("ui: superficie del panel: %v", err)
			return
		}
	}
	m := p.u.model
	c := &canvas{
		t: p.target, f: p.u.f, th: themeFor(m.Dark), fonts: &p.u.fonts, logo: p.u.logo,
		s: p.scale, w: float32(w) / p.scale, h: float32(h) / p.scale,
		mx: p.mx, my: p.my,
	}
	if err := p.target.Begin(p.surf.DC, w, h); err != nil {
		log.Printf("ui: %v", err)
		return
	}
	p.draw(c, m)
	recreate, err := p.target.End()
	if err != nil {
		log.Printf("ui: %v", err)
	}
	if recreate {
		p.target.Release()
		if p.target, err = p.u.f.NewTarget(false); err != nil {
			log.Printf("ui: recreando el destino de dibujo: %v", err)
		}
	}
	p.hits, p.areas, p.hand = c.hits, c.areas, c.hand
	p.dirty = false
}

func (p *panel) paint() {
	if p.dirty || p.surf == nil {
		p.render()
	}
	if p.surf == nil {
		winutil.Validate(p.hwnd)
		return
	}
	p.surf.Paint(p.hwnd)
}

// ---- input -------------------------------------------------------------------

func (p *panel) logical(x, y int) (float32, float32) {
	return float32(x) / p.scale, float32(y) / p.scale
}

func (p *panel) hitAt(x, y float32) *hit {
	// Later widgets are drawn on top: search from the end.
	for i := len(p.hits) - 1; i >= 0; i-- {
		if p.hits[i].r.Contains(x, y) {
			return &p.hits[i]
		}
	}
	return nil
}

func (p *panel) proc(hwnd uintptr, msg uint32, wp, lp uintptr) (bool, uintptr) {
	u := p.u
	switch msg {
	case wmDispatch:
		u.drain()
		return true, 0

	case winutil.WMPaint:
		p.paint()
		return true, 0
	case winutil.WMEraseBkgnd:
		return true, 1

	case winutil.WMMouseMove:
		x, y := winutil.PointFromLParam(lp)
		p.mx, p.my = p.logical(x, y)
		if !p.tracking {
			p.tracking = true
			winutil.TrackLeave(hwnd)
		}
		p.invalidate()
		return true, 0
	case winutil.WMMouseLeave:
		p.tracking = false
		p.mx, p.my = -1, -1
		p.invalidate()
		return true, 0
	case winutil.WMLButtonUp:
		x, y := winutil.PointFromLParam(lp)
		lx, ly := p.logical(x, y)
		if h := p.hitAt(lx, ly); h != nil && h.fn != nil {
			h.fn()
			p.invalidate()
		}
		return true, 0
	case winutil.WMMouseWheel:
		// The wheel reports screen coordinates, and scrolls what is under them.
		wr := winutil.WindowRect(hwnd)
		sx, sy := winutil.PointFromLParam(lp)
		lx, ly := p.logical(sx-int(wr.Left), sy-int(wr.Top))
		delta := float32(winutil.WheelDelta(wp)) / 120
		for i := len(p.areas) - 1; i >= 0; i-- {
			if a := p.areas[i]; a.r.Contains(lx, ly) {
				o := p.offset(a.key)
				*o -= delta * 68
				if *o < 0 {
					*o = 0
				}
				if *o > a.max {
					*o = a.max
				}
				p.invalidate()
				break
			}
		}
		return true, 0
	case winutil.WMSetCursor:
		if lp&0xFFFF == htClient {
			if p.hand {
				winutil.SetHandCursor()
			} else {
				winutil.SetArrowCursor()
			}
			return true, 1
		}
	case wmNCHitTest:
		// A pinned panel can be dragged by its top bar.
		if p.pinned {
			wr := winutil.WindowRect(hwnd)
			x, y := winutil.PointFromLParam(lp)
			lx, ly := p.logical(x-int(wr.Left), y-int(wr.Top))
			if ly < topH && lx > sideW && p.hitAt(lx, ly) == nil {
				return true, htCaption
			}
		}

	case winutil.WMKeyDown:
		switch wp {
		case winutil.VKEscape:
			p.hide()
		case winutil.VKF5:
			if u.cb.OnRefresh != nil {
				u.cb.OnRefresh()
			}
		}
		return true, 0

	case winutil.WMActivate:
		if wp&0xFFFF == winutil.WAInactive && p.open && !p.pinned {
			// Clicking anywhere else closes it, like the system flyouts.
			p.hide()
		}

	case winutil.WMSettingChange, winutil.WMDisplayChange, winutil.WMDpiChanged:
		// Theme, resolution, scale or taskbar position changed.
		if u.cb.OnEnvChanged != nil {
			u.cb.OnEnvChanged()
		}
		u.pill.refresh()
		if p.open && !p.pinned {
			p.place()
		}
		p.invalidate()

	case u.taskbarMsg:
		if u.taskbarMsg != 0 {
			log.Printf("ui: TaskbarCreated recibido")
			u.pill.rebuild()
		}
	case u.activateMsg:
		if u.activateMsg != 0 {
			log.Printf("ui: otra ejecución pidió mostrar el widget")
			u.pill.ensureAttached()
			if !p.open {
				p.show()
			}
		}
	}
	return false, 0
}
