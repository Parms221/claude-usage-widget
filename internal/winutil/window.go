//go:build windows

package winutil

import (
	"errors"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procInvalidateRect      = user32.NewProc("InvalidateRect")
	procBeginPaint          = user32.NewProc("BeginPaint")
	procEndPaint            = user32.NewProc("EndPaint")
	procSetTimer            = user32.NewProc("SetTimer")
	procKillTimer           = user32.NewProc("KillTimer")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procScreenToClient      = user32.NewProc("ScreenToClient")
	procUpdateLayeredWindow = user32.NewProc("UpdateLayeredWindow")
	procIsWindowVisible     = user32.NewProc("IsWindowVisible")
	procIsWindow            = user32.NewProc("IsWindow")
	procMonitorFromWindow   = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW     = user32.NewProc("GetMonitorInfoW")
	procGetDC               = user32.NewProc("GetDC")
	procReleaseDC           = user32.NewProc("ReleaseDC")
	procCreateCompatibleDC  = gdi32.NewProc("CreateCompatibleDC")
	procCreateDIBSection    = gdi32.NewProc("CreateDIBSection")
	procSelectObject        = gdi32.NewProc("SelectObject")
	procDeleteObject        = gdi32.NewProc("DeleteObject")
	procDeleteDC            = gdi32.NewProc("DeleteDC")
	procBitBlt              = gdi32.NewProc("BitBlt")
	procGdiFlush            = gdi32.NewProc("GdiFlush")
)

// Window messages and related constants the UI deals with.
const (
	WMDestroy       = 0x0002
	WMSize          = 0x0005
	WMActivate      = 0x0006
	WMPaint         = 0x000F
	WMEraseBkgnd    = 0x0014
	WMSettingChange = 0x001A
	WMSetCursor     = 0x0020
	WMMouseActivate = 0x0021
	WMDisplayChange = 0x007E
	WMNCDestroy     = 0x0082
	WMKeyDown       = 0x0100
	WMTimer         = 0x0113
	WMMouseMove     = 0x0200
	WMLButtonDown   = 0x0201
	WMLButtonUp     = 0x0202
	WMLButtonDblClk = 0x0203
	WMRButtonUp     = 0x0205
	WMMouseWheel    = 0x020A
	WMMouseLeave    = 0x02A3
	WMDpiChanged    = 0x02E0
	WMApp           = 0x8000

	WAInactive   = 0
	MANoActivate = 3

	VKEscape = 0x1B
	VKF5     = 0x74

	// Window styles for CreateWindow.
	StylePopup      = wsPopup
	ExToolWindow    = wsExToolWindow
	ExTopmost       = wsExTopmost
	ExLayered       = wsExLayered
	ExNoActivate    = wsExNoActivate
	windowClassName = "ClaudeUsageWidget"
)

// WndProc handles a window message. Returning handled=false falls through to
// DefWindowProc.
type WndProc func(hwnd uintptr, msg uint32, wp, lp uintptr) (handled bool, result uintptr)

// All of this is touched on the UI thread only.
var (
	windowProcs     = map[uintptr]WndProc{}
	creatingProc    WndProc // owner of the window CreateWindowEx is building
	windowCallback  uintptr
	classRegistered bool
)

// ClassName is the window class shared by the widget windows; a second
// launch uses it to find the running instance.
func ClassName() string { return windowClassName }

func registerClass() error {
	if classRegistered {
		return nil
	}
	windowCallback = syscall.NewCallback(func(h, msg, wp, lp uintptr) uintptr {
		proc, ok := windowProcs[h]
		if !ok && creatingProc != nil {
			// Messages sent while CreateWindowEx is still running belong to
			// the window being created.
			proc, ok = creatingProc, true
			windowProcs[h] = proc
		}
		if ok {
			if uint32(msg) == WMNCDestroy {
				delete(windowProcs, h)
			}
			if handled, res := proc(h, uint32(msg), wp, lp); handled {
				return res
			}
		}
		r, _, _ := procDefWindowProcW.Call(h, msg, wp, lp)
		return r
	})
	hinst, _, _ := procGetModuleHandleW.Call(0)
	name, _ := windows.UTF16PtrFromString(windowClassName)
	arrow, _, _ := procLoadCursorW.Call(0, 32512 /* IDC_ARROW */)
	var wc struct {
		CbSize        uint32
		Style         uint32
		LpfnWndProc   uintptr
		CbClsExtra    int32
		CbWndExtra    int32
		HInstance     uintptr
		HIcon         uintptr
		HCursor       uintptr
		HbrBackground uintptr
		LpszMenuName  *uint16
		LpszClassName *uint16
		HIconSm       uintptr
	}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	wc.LpfnWndProc = windowCallback
	wc.HInstance = hinst
	wc.HCursor = arrow
	wc.LpszClassName = name
	if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return errors.New("RegisterClassEx: " + err.Error())
	}
	classRegistered = true
	return nil
}

// CreateWindow creates a hidden top-level window whose messages go to proc.
// Must be called on the UI thread (the one that runs RunLoop).
func CreateWindow(title string, style, exStyle uint32, w, h int, proc WndProc) (uintptr, error) {
	if err := registerClass(); err != nil {
		return 0, err
	}
	hinst, _, _ := procGetModuleHandleW.Call(0)
	cls, _ := windows.UTF16PtrFromString(windowClassName)
	ttl, _ := windows.UTF16PtrFromString(title)
	creatingProc = proc
	hwnd, _, err := procCreateWindowExW.Call(
		uintptr(exStyle),
		uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(ttl)),
		uintptr(style),
		0, 0, uintptr(w), uintptr(h),
		0, 0, hinst, 0)
	creatingProc = nil
	if hwnd == 0 {
		return 0, errors.New("CreateWindowEx: " + err.Error())
	}
	windowProcs[hwnd] = proc
	return hwnd, nil
}

// DestroyWindow destroys hwnd (no-op for 0).
func DestroyWindow(hwnd uintptr) {
	if hwnd != 0 {
		_, _, _ = procDestroyWindow.Call(hwnd)
	}
}

// IsWindow reports whether hwnd still names a live window.
func IsWindow(hwnd uintptr) bool {
	r, _, _ := procIsWindow.Call(hwnd)
	return r != 0
}

// RunLoop pumps messages for every window of this thread until PostQuit.
func RunLoop() {
	var msg struct {
		Hwnd    uintptr
		Message uint32
		WParam  uintptr
		LParam  uintptr
		Time    uint32
		X, Y    int32
		Private uint32
	}
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

// PostQuit ends RunLoop. Call it on the UI thread.
func PostQuit() { _, _, _ = procPostQuitMessage.Call(0) }

// PostMessage queues a message for hwnd from any thread.
func PostMessage(hwnd uintptr, msg uint32, wp, lp uintptr) bool {
	r, _, _ := procPostMessageW.Call(hwnd, uintptr(msg), wp, lp)
	return r != 0
}

// Invalidate asks for a WM_PAINT.
func Invalidate(hwnd uintptr) { _, _, _ = procInvalidateRect.Call(hwnd, 0, 0) }

// SetTimer starts (or restarts) a WM_TIMER with the given id.
func SetTimer(hwnd, id uintptr, ms int) { _, _, _ = procSetTimer.Call(hwnd, id, uintptr(ms), 0) }

// KillTimer stops a timer started with SetTimer.
func KillTimer(hwnd, id uintptr) { _, _, _ = procKillTimer.Call(hwnd, id) }

// TrackLeave requests one WM_MOUSELEAVE when the cursor leaves hwnd.
func TrackLeave(hwnd uintptr) {
	var tme struct {
		CbSize      uint32
		DwFlags     uint32
		HwndTrack   uintptr
		DwHoverTime uint32
	}
	tme.CbSize = uint32(unsafe.Sizeof(tme))
	tme.DwFlags = 0x0002 // TME_LEAVE
	tme.HwndTrack = hwnd
	_, _, _ = procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
}

// CursorPos returns the cursor position in screen pixels.
func CursorPos() (x, y int) {
	var p struct{ X, Y int32 }
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	return int(p.X), int(p.Y)
}

// CursorIn reports whether the cursor is over hwnd's screen rectangle.
func CursorIn(hwnd uintptr) bool {
	x, y := CursorPos()
	r := WindowRect(hwnd)
	return int32(x) >= r.Left && int32(x) < r.Right && int32(y) >= r.Top && int32(y) < r.Bottom
}

// SetHandCursor shows the link cursor (answering WM_SETCURSOR).
func SetHandCursor() {
	cur, _, _ := procLoadCursorW.Call(0, 32649 /* IDC_HAND */)
	_, _, _ = procSetCursor.Call(cur)
}

// SetArrowCursor shows the standard arrow.
func SetArrowCursor() {
	cur, _, _ := procLoadCursorW.Call(0, 32512 /* IDC_ARROW */)
	_, _, _ = procSetCursor.Call(cur)
}

// PointFromLParam unpacks the client coordinates of a mouse message.
func PointFromLParam(lp uintptr) (x, y int) {
	return int(int16(lp & 0xFFFF)), int(int16((lp >> 16) & 0xFFFF))
}

// WheelDelta unpacks the rotation of a WM_MOUSEWHEEL (120 per notch).
func WheelDelta(wp uintptr) int { return int(int16((wp >> 16) & 0xFFFF)) }

// IsVisible reports whether the window (and its ancestors) are shown.
func IsVisible(hwnd uintptr) bool {
	r, _, _ := procIsWindowVisible.Call(hwnd)
	return r != 0
}

// MonitorRects returns the full and work-area rectangles of the monitor that
// shows hwnd (the primary monitor for hwnd == 0).
func MonitorRects(hwnd uintptr) (monitor, work Rect) {
	mon, _, _ := procMonitorFromWindow.Call(hwnd, 1 /* MONITOR_DEFAULTTOPRIMARY */)
	var mi struct {
		CbSize  uint32
		Monitor Rect
		Work    Rect
		Flags   uint32
	}
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	if r, _, _ := procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi))); r == 0 {
		wa := WorkArea()
		return wa, wa
	}
	return mi.Monitor, mi.Work
}

// SystemUsesLightTheme reads the "Windows mode" setting, the one the taskbar
// follows (apps follow AppsUseLightTheme instead).
func SystemUsesLightTheme() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("SystemUsesLightTheme")
	if err != nil {
		return false
	}
	return v == 1
}

// ---- GDI surface -----------------------------------------------------------------

// Surface is an off-screen 32-bit bitmap with its own device context. The
// renderer draws into DC; the result is then blitted to a window or handed
// to a layered window with per-pixel alpha.
type Surface struct {
	DC   uintptr
	W, H int

	bmp, old uintptr
}

// NewSurface allocates a w×h top-down BGRA bitmap.
func NewSurface(w, h int) (*Surface, error) {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	screen, _, _ := procGetDC.Call(0)
	dc, _, _ := procCreateCompatibleDC.Call(screen)
	_, _, _ = procReleaseDC.Call(0, screen)
	if dc == 0 {
		return nil, errors.New("CreateCompatibleDC falló")
	}
	var bmi struct {
		Size          uint32
		Width         int32
		Height        int32
		Planes        uint16
		BitCount      uint16
		Compression   uint32
		SizeImage     uint32
		XPelsPerMeter int32
		YPelsPerMeter int32
		ClrUsed       uint32
		ClrImportant  uint32
		Colors        [4]byte
	}
	bmi.Size = 40
	bmi.Width = int32(w)
	bmi.Height = -int32(h) // top-down
	bmi.Planes = 1
	bmi.BitCount = 32
	var bits uintptr
	bmp, _, _ := procCreateDIBSection.Call(dc, uintptr(unsafe.Pointer(&bmi)), 0,
		uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 {
		_, _, _ = procDeleteDC.Call(dc)
		return nil, errors.New("CreateDIBSection falló")
	}
	old, _, _ := procSelectObject.Call(dc, bmp)
	return &Surface{DC: dc, W: w, H: h, bmp: bmp, old: old}, nil
}

// Free releases the bitmap and its DC.
func (s *Surface) Free() {
	if s == nil || s.DC == 0 {
		return
	}
	_, _, _ = procSelectObject.Call(s.DC, s.old)
	_, _, _ = procDeleteObject.Call(s.bmp)
	_, _, _ = procDeleteDC.Call(s.DC)
	s.DC, s.bmp = 0, 0
}

// Paint answers WM_PAINT by copying the surface to the window.
func (s *Surface) Paint(hwnd uintptr) {
	var ps struct {
		Hdc      uintptr
		Erase    int32
		Paint    Rect
		Restore  int32
		IncUpd   int32
		Reserved [36]byte
	}
	hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if hdc != 0 {
		_, _, _ = procBitBlt.Call(hdc, 0, 0, uintptr(s.W), uintptr(s.H), s.DC, 0, 0, 0x00CC0020 /* SRCCOPY */)
	}
	_, _, _ = procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
}

// Validate answers WM_PAINT without drawing (nothing to show yet).
func Validate(hwnd uintptr) {
	var ps struct {
		Hdc      uintptr
		Erase    int32
		Paint    Rect
		Restore  int32
		IncUpd   int32
		Reserved [36]byte
	}
	_, _, _ = procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	_, _, _ = procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
}

// PresentLayered makes the surface the content of a layered window, honoring
// the per-pixel alpha (premultiplied BGRA).
func (s *Surface) PresentLayered(hwnd uintptr) error {
	_, _, _ = procGdiFlush.Call()
	size := struct{ W, H int32 }{int32(s.W), int32(s.H)}
	var src struct{ X, Y int32 }
	blend := [4]byte{0 /* AC_SRC_OVER */, 0, 255, 1 /* AC_SRC_ALPHA */}
	r, _, err := procUpdateLayeredWindow.Call(hwnd, 0, 0,
		uintptr(unsafe.Pointer(&size)), s.DC, uintptr(unsafe.Pointer(&src)), 0,
		uintptr(unsafe.Pointer(&blend)), 0x2 /* ULW_ALPHA */)
	if r == 0 {
		return errors.New("UpdateLayeredWindow: " + err.Error())
	}
	return nil
}

// AddExStyle sets extra extended style bits on a window.
func AddExStyle(hwnd uintptr, bits uint32) {
	ex, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyle)
	_, _, _ = procSetWindowLongPtrW.Call(hwnd, gwlExStyle, ex|uintptr(bits))
}
