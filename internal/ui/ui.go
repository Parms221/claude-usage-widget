//go:build windows

// Package ui draws the widget natively: plain Win32 windows painted with
// Direct2D and DirectWrite, no browser engine involved.
//
// There are two windows. The pill lives inside the taskbar and shows the
// current session at a glance; clicking it opens the panel, a dashboard with
// the plan limits and the local usage broken down by model, project, session
// and time. Everything is immediate mode: a frame is drawn from the current
// vm.Model and the cursor position, and input is resolved against what the
// last frame registered.
package ui

import (
	"sync"
	"sync/atomic"

	"github.com/Parms221/claude-usage-widget/internal/config"
	"github.com/Parms221/claude-usage-widget/internal/d2d"
	"github.com/Parms221/claude-usage-widget/internal/vm"
	"github.com/Parms221/claude-usage-widget/internal/winutil"
)

// ForceScale, when positive, replaces the scale the monitor asks for (1 is
// 100 %). It exists to check the layout at other scales without changing the
// display settings; set it before New.
var ForceScale float64

// Callbacks lets main react to UI events. All of them are invoked on the UI
// thread; long work must be pushed to another goroutine by the receiver.
type Callbacks struct {
	OnRefresh      func()
	OnQuit         func()
	OnSetTheme     func(mode string)
	OnSetAutostart func(enable bool)
	OnSetRange     func(days int)
	// OnPanelShown fires every time the dashboard opens.
	OnPanelShown func()
	// OnEnvChanged fires for OS theme / display / DPI changes so the app can
	// rebuild and re-push the model.
	OnEnvChanged func()
}

// UI owns both windows. Its methods are safe to call from any goroutine;
// everything else in the package runs on the UI thread.
type UI struct {
	cfg   *config.Config
	cb    Callbacks
	title string

	f     *d2d.Factory
	fonts fontSet
	logo  *d2d.Geometry

	model *vm.Model // UI thread only
	pill  pill
	panel panel

	taskbarMsg  uint32
	activateMsg uint32 // posted by a second launch of the exe

	mu    sync.Mutex
	queue []func()
	open  atomic.Bool // mirrors panel.open for other goroutines
}

// windowTitle is the title of the dashboard window of an instance; a second
// launch finds the running one by it.
func windowTitle(id string) string {
	if id == "" {
		return "Claude Usage"
	}
	return "Claude Usage (" + id + ")"
}

// New creates the windows on the calling thread, which must then call Run.
// id tells instances apart when more than one runs (development, demo).
func New(cfg *config.Config, cb Callbacks, id string) (*UI, error) {
	f, err := d2d.NewFactory()
	if err != nil {
		return nil, err
	}
	u := &UI{
		cfg:         cfg,
		cb:          cb,
		title:       windowTitle(id),
		f:           f,
		fonts:       pickFonts(f),
		taskbarMsg:  winutil.TaskbarCreatedMessage(),
		activateMsg: winutil.ActivateMessage(),
	}
	if u.logo, err = f.NewPath(sparkPath); err != nil {
		return nil, err
	}
	// Something to draw until main pushes the first real model.
	u.model = vm.Build(vm.Inputs{Status: "loading", ThemeMode: cfg.Theme, LightOS: winutil.AppsUseLightTheme(), RangeDays: cfg.RangeDays})

	u.panel.u, u.pill.u = u, u
	if err := u.panel.create(); err != nil {
		return nil, err
	}
	winutil.SetDarkFrame(u.panel.hwnd, u.model.Dark)
	if err := u.pill.create(); err != nil {
		return nil, err
	}
	return u, nil
}

// NotifyRunning asks an already running instance to re-check its pill and
// open the dashboard. Called by a second launch, which would otherwise exit
// silently and look like "the app doesn't start".
func NotifyRunning(id string) bool {
	return winutil.NotifyRunningInstance(winutil.ClassName(), windowTitle(id), winutil.ActivateMessage())
}

// Run pumps the message loop until Quit.
func (u *UI) Run() { winutil.RunLoop() }

// dispatch runs fn on the UI thread.
func (u *UI) dispatch(fn func()) {
	u.mu.Lock()
	u.queue = append(u.queue, fn)
	u.mu.Unlock()
	winutil.PostMessage(u.panel.hwnd, wmDispatch, 0, 0)
}

func (u *UI) drain() {
	u.mu.Lock()
	q := u.queue
	u.queue = nil
	u.mu.Unlock()
	for _, fn := range q {
		fn()
	}
}

// Quit closes both windows and ends Run.
func (u *UI) Quit() {
	u.dispatch(func() {
		u.pill.destroy()
		winutil.DestroyWindow(u.panel.hwnd)
		winutil.PostQuit()
	})
}

// Push replaces the model both windows draw.
func (u *UI) Push(m *vm.Model) {
	if m == nil {
		return
	}
	u.dispatch(func() {
		if m.Dark != u.model.Dark {
			winutil.SetDarkFrame(u.panel.hwnd, m.Dark)
		}
		u.model = m
		u.pill.checkHover()
		u.pill.refresh()
		u.panel.invalidate()
	})
}

// EnsureAttached re-verifies that the pill still lives inside the taskbar
// and repairs it when it does not. Cheap: a FindWindow and a GetAncestor.
func (u *UI) EnsureAttached() {
	u.dispatch(func() {
		u.pill.ensureAttached()
		u.pill.checkHover()
	})
}

// PanelOpen reports whether the dashboard is on screen.
func (u *UI) PanelOpen() bool { return u.open.Load() }

// OpenPanel shows the dashboard, optionally on a given view (by name).
func (u *UI) OpenPanel(view string) {
	u.dispatch(func() {
		for i, v := range views {
			if v.name == view {
				u.panel.view = i
			}
		}
		u.panel.pinned = true // opened by hand: do not close on the first click elsewhere
		u.panel.show()
	})
}
