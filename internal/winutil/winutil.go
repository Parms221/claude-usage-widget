//go:build windows

// Package winutil contains the raw Win32 plumbing the widget needs: window
// creation and the message loop, GDI surfaces, DWM styling, taskbar geometry
// and parenting, autostart and theme detection.
package winutil

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")

	procSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware            = user32.NewProc("SetProcessDPIAware")
	procGetDpiForWindow               = user32.NewProc("GetDpiForWindow")
	procGetWindowLongPtrW             = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW             = user32.NewProc("SetWindowLongPtrW")
	procSetWindowPos                  = user32.NewProc("SetWindowPos")
	procDefWindowProcW                = user32.NewProc("DefWindowProcW")
	procSystemParametersInfoW         = user32.NewProc("SystemParametersInfoW")
	procSetForegroundWindow           = user32.NewProc("SetForegroundWindow")
	procShowWindow                    = user32.NewProc("ShowWindow")
	procDwmSetWindowAttribute         = dwmapi.NewProc("DwmSetWindowAttribute")
	procCreateMutexW                  = kernel32.NewProc("CreateMutexW")
	procGetWindowRect                 = user32.NewProc("GetWindowRect")
	procFindWindowW                   = user32.NewProc("FindWindowW")
	procSetParent                     = user32.NewProc("SetParent")
	procGetAncestor                   = user32.NewProc("GetAncestor")
	procPostMessageW                  = user32.NewProc("PostMessageW")
	procGetWindowThreadProcessId      = user32.NewProc("GetWindowThreadProcessId")
	procAllowSetForegroundWindow      = user32.NewProc("AllowSetForegroundWindow")
	procGetClientRect                 = user32.NewProc("GetClientRect")
	procRegisterWindowMessageW        = user32.NewProc("RegisterWindowMessageW")
	procRegisterClassExW              = user32.NewProc("RegisterClassExW")
	procCreateWindowExW               = user32.NewProc("CreateWindowExW")
	procDestroyWindow                 = user32.NewProc("DestroyWindow")
	procTrackMouseEvent               = user32.NewProc("TrackMouseEvent")
	procLoadCursorW                   = user32.NewProc("LoadCursorW")
	procSetCursor                     = user32.NewProc("SetCursor")
	procGetModuleHandleW              = kernel32.NewProc("GetModuleHandleW")
)

const (
	gwlStyle   = ^uintptr(15) // -16
	gwlExStyle = ^uintptr(19) // -20

	wsPopup       = 0x80000000
	wsChild       = 0x40000000
	wsVisible     = 0x10000000
	wsCaption     = 0x00C00000
	wsThickFrame  = 0x00040000
	wsSysMenu     = 0x00080000
	wsMinimizeBox = 0x00020000
	wsMaximizeBox = 0x00010000

	wsExToolWindow = 0x00000080
	wsExTopmost    = 0x00000008
	wsExAppWindow  = 0x00040000
	wsExLayered    = 0x00080000
	wsExNoActivate = 0x08000000

	swpNoSize       = 0x0001
	swpNoMove       = 0x0002
	swpNoZOrder     = 0x0004
	swpNoActivate   = 0x0010
	swpFrameChanged = 0x0020
	swpShowWindow   = 0x0040

	dwmwaDarkMode = 20
	dwmwaCorners  = 33
	dwmcpRound    = 2

	spiGetWorkArea = 0x0030
)

// Rect mirrors the Win32 RECT struct.
type Rect struct{ Left, Top, Right, Bottom int32 }

func (r Rect) Width() int32  { return r.Right - r.Left }
func (r Rect) Height() int32 { return r.Bottom - r.Top }

// SetDPIAware opts the process into per-monitor-v2 DPI awareness so window
// coordinates match physical pixels and the drawing stays crisp at any scale.
func SetDPIAware() {
	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 == -4
	r, _, _ := procSetProcessDpiAwarenessContext.Call(^uintptr(3))
	if r == 0 {
		_, _, _ = procSetProcessDPIAware.Call()
	}
}

// DpiFor returns the DPI of the monitor the window lives on (96 = 100%).
func DpiFor(hwnd uintptr) int {
	if err := procGetDpiForWindow.Find(); err == nil {
		if dpi, _, _ := procGetDpiForWindow.Call(hwnd); dpi != 0 {
			return int(dpi)
		}
	}
	return 96
}

// EnsureSingleInstance returns false when another copy already holds the mutex.
func EnsureSingleInstance(name string) bool {
	n, _ := windows.UTF16PtrFromString("Local\\" + name)
	h, _, lastErr := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(n)))
	if h == 0 {
		return true // could not create: fail open
	}
	if errno, ok := lastErr.(syscall.Errno); ok && errno == windows.ERROR_ALREADY_EXISTS {
		return false
	}
	return true
}

// ---- window styling ------------------------------------------------------------

// SetRoundCorners toggles the Win11 rounded window corners. Rounded corners
// also bring the standard flyout shadow; DONOTROUND removes both, which is
// what the flat pill wants.
func SetRoundCorners(hwnd uintptr, round bool) {
	pref := int32(1) // DWMWCP_DONOTROUND
	if round {
		pref = dwmcpRound
	}
	_, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaCorners,
		uintptr(unsafe.Pointer(&pref)), unsafe.Sizeof(pref))
}

// SetDarkFrame hints DWM about the theme so backdrop tinting matches.
func SetDarkFrame(hwnd uintptr, dark bool) {
	v := int32(0)
	if dark {
		v = 1
	}
	_, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaDarkMode,
		uintptr(unsafe.Pointer(&v)), unsafe.Sizeof(v))
}

// SetBounds moves/resizes the window keeping it in the topmost band.
func SetBounds(hwnd uintptr, x, y, w, h int, activate bool) {
	flags := uintptr(swpShowWindow)
	if !activate {
		flags |= swpNoActivate
	}
	hwndTopmost := ^uintptr(0) // -1
	_, _, _ = procSetWindowPos.Call(hwnd, hwndTopmost, uintptr(x), uintptr(y), uintptr(w), uintptr(h), flags)
}

// Hide hides the window (SW_HIDE). If it was foreground, Windows hands
// activation to the next window naturally.
func Hide(hwnd uintptr) {
	_, _, _ = procShowWindow.Call(hwnd, 0)
}

// Activate brings the window to the foreground (used when the panel expands so
// that clicking elsewhere deactivates it and we can auto-collapse).
func Activate(hwnd uintptr) {
	_, _, _ = procSetForegroundWindow.Call(hwnd)
}

// ---- geometry ------------------------------------------------------------------

// WorkArea returns the primary monitor work area (desktop minus taskbar).
func WorkArea() Rect {
	var rc Rect
	_, _, _ = procSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&rc)), 0)
	return rc
}

// ---- taskbar integration -------------------------------------------------------------
//
// The pill lives INSIDE the taskbar as a child of Shell_TrayWnd (the approach
// tools like TrafficMonitor use). That removes the whole topmost arms race:
// the pill cannot be covered by the taskbar it belongs to, and when the shell
// hides the taskbar for full-screen apps the pill disappears with it.

// FindTaskbar returns the Shell_TrayWnd handle, or 0.
func FindTaskbar() uintptr {
	cls, _ := windows.UTF16PtrFromString("Shell_TrayWnd")
	h, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(cls)), 0)
	return h
}

func registerMessage(name string) uint32 {
	s, _ := windows.UTF16PtrFromString(name)
	m, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(s)))
	return uint32(m)
}

// TaskbarCreatedMessage returns the broadcast message id Explorer sends to
// top-level windows after it (re)creates the taskbar.
func TaskbarCreatedMessage() uint32 { return registerMessage("TaskbarCreated") }

// ActivateMessage is what a second launch of the exe posts to the running
// instance: the user starting it again usually means "I can't see it".
func ActivateMessage() uint32 { return registerMessage("ClaudeUsageWidget.Activate") }

// NotifyRunningInstance posts msg to the top-level window with the given
// class and title, and lets its process take the foreground (only the
// process the user just launched holds that right). Reports whether the
// window was found.
func NotifyRunningInstance(class, title string, msg uint32) bool {
	c, _ := windows.UTF16PtrFromString(class)
	t, _ := windows.UTF16PtrFromString(title)
	h, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(t)))
	if h == 0 {
		return false
	}
	var pid uint32
	_, _, _ = procGetWindowThreadProcessId.Call(h, uintptr(unsafe.Pointer(&pid)))
	_, _, _ = procAllowSetForegroundWindow.Call(uintptr(pid))
	r, _, _ := procPostMessageW.Call(h, uintptr(msg), 0, 0)
	return r != 0
}

// AttachToTaskbar turns the window into a WS_CHILD of the taskbar and reports
// whether it really got there. SetParent into Explorer's window can fail (or
// be undone) while the shell is still starting after logon, and a window left
// with WS_CHILD under the desktop is an orphan: drawn at the screen's top-left
// corner, behind every other window. On failure the window goes back to being
// a plain top-level popup so the caller can float it and retry later.
func AttachToTaskbar(hwnd, taskbar uintptr) error {
	style, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlStyle)
	style &^= uintptr(wsPopup | wsCaption | wsThickFrame | wsSysMenu)
	style |= uintptr(wsChild | wsVisible)
	_, _, _ = procSetWindowLongPtrW.Call(hwnd, gwlStyle, style)

	ex, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyle)
	ex &^= uintptr(wsExTopmost | wsExAppWindow)
	_, _, _ = procSetWindowLongPtrW.Call(hwnd, gwlExStyle, ex)

	r, _, err := procSetParent.Call(hwnd, taskbar)
	if ParentOf(hwnd) != taskbar {
		detach(hwnd)
		if r == 0 {
			return errors.New("SetParent: " + err.Error())
		}
		return errors.New("SetParent no tuvo efecto")
	}
	_, _, _ = procSetWindowPos.Call(hwnd, 0 /* HWND_TOP */, 0, 0, 0, 0,
		swpNoMove|swpNoSize|swpNoActivate|swpFrameChanged)
	return nil
}

// detach turns hwnd back into a top-level popup. SetParent keeps WS_CHILD
// when the new parent is the desktop, so the style is fixed by hand.
func detach(hwnd uintptr) {
	_, _, _ = procSetParent.Call(hwnd, 0)
	style, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlStyle)
	style = style&^uintptr(wsChild) | uintptr(wsPopup)
	_, _, _ = procSetWindowLongPtrW.Call(hwnd, gwlStyle, style)
	_, _, _ = procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0,
		swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged)
}

// ParentOf returns hwnd's real parent (GA_PARENT): the desktop window for a
// top-level window, never its owner.
func ParentOf(hwnd uintptr) uintptr {
	p, _, _ := procGetAncestor.Call(hwnd, 1 /* GA_PARENT */)
	return p
}

// SetChildBounds positions a child window (client coordinates of its parent)
// and keeps it above its siblings.
func SetChildBounds(hwnd uintptr, x, y, w, h int) {
	_, _, _ = procSetWindowPos.Call(hwnd, 0 /* HWND_TOP */, uintptr(x), uintptr(y),
		uintptr(w), uintptr(h), swpNoActivate|swpShowWindow)
}

// ClientRect returns the client-area rectangle of hwnd (origin 0,0).
func ClientRect(hwnd uintptr) Rect {
	var rc Rect
	_, _, _ = procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	return rc
}

// WindowRect returns the screen rectangle of hwnd.
func WindowRect(hwnd uintptr) Rect {
	var rc Rect
	_, _, _ = procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	return rc
}

// ---- shell / registry helpers ------------------------------------------------------

// OpenURL opens the URL in the default browser.
func OpenURL(url string) {
	u, _ := windows.UTF16PtrFromString(url)
	verb, _ := windows.UTF16PtrFromString("open")
	_ = windows.ShellExecute(0, verb, u, nil, nil, windows.SW_SHOWNORMAL)
}

// AppsUseLightTheme reads the Windows personalization setting.
func AppsUseLightTheme() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("AppsUseLightTheme")
	if err != nil {
		return false
	}
	return v == 1
}

const autostartKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// SetAutostart registers/unregisters the current executable in HKCU\...\Run.
func SetAutostart(name string, enable bool) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, autostartKey, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !enable {
		err := k.DeleteValue(name)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return k.SetStringValue(name, `"`+exe+`"`)
}

// IsAutostartEnabled reports whether the Run entry exists.
func IsAutostartEnabled(name string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, autostartKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue(name)
	return err == nil
}

// ---- logon scheduled task ------------------------------------------------------
//
// The HKCU Run key is unreliable for freshly built unsigned executables
// (SmartScreen/Defender can silently skip them at logon). A per-user
// scheduled task with a short delay is the robust way to autostart, and the
// delay also dodges the "taskbar not created yet" race.

func hiddenCmd(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	return cmd
}

func xmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")
	return r.Replace(s)
}

// CreateLogonTask registers (or replaces) a scheduled task that starts exe
// 10 seconds after the current user logs on.
func CreateLogonTask(name, exe, tmpDir string) error {
	user := os.Getenv("USERDOMAIN") + `\` + os.Getenv("USERNAME")
	xml := `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>Inicia el widget de uso de Claude al iniciar sesión.</Description>
  </RegistrationInfo>
  <Triggers>
    <LogonTrigger>
      <Enabled>true</Enabled>
      <UserId>` + xmlEscape(user) + `</UserId>
      <Delay>PT10S</Delay>
    </LogonTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">
      <UserId>` + xmlEscape(user) + `</UserId>
      <LogonType>InteractiveToken</LogonType>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <StartWhenAvailable>true</StartWhenAvailable>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <Enabled>true</Enabled>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>` + xmlEscape(exe) + `</Command>
    </Exec>
  </Actions>
</Task>`

	path := filepath.Join(tmpDir, "logon-task.xml")
	if err := writeUTF16File(path, xml); err != nil {
		return err
	}
	defer os.Remove(path)
	out, err := hiddenCmd("schtasks", "/Create", "/TN", name, "/XML", path, "/F").CombinedOutput()
	if err != nil {
		return errors.New("schtasks: " + strings.TrimSpace(string(out)))
	}
	return nil
}

// DeleteLogonTask removes the task; a missing task is not an error.
func DeleteLogonTask(name string) error {
	out, err := hiddenCmd("schtasks", "/Delete", "/TN", name, "/F").CombinedOutput()
	if err == nil {
		return nil
	}
	msg := strings.ToLower(string(out))
	if strings.Contains(msg, "cannot find") || strings.Contains(msg, "no encuentra") ||
		strings.Contains(msg, "no existe") {
		return nil
	}
	return errors.New("schtasks: " + strings.TrimSpace(string(out)))
}

// LogonTaskExists reports whether the scheduled task is registered.
func LogonTaskExists(name string) bool {
	return hiddenCmd("schtasks", "/Query", "/TN", name).Run() == nil
}

func writeUTF16File(path, s string) error {
	u := utf16.Encode([]rune(s))
	buf := make([]byte, 0, 2+len(u)*2)
	buf = append(buf, 0xFF, 0xFE) // UTF-16LE BOM
	for _, c := range u {
		buf = append(buf, byte(c), byte(c>>8))
	}
	return os.WriteFile(path, buf, 0o644)
}

// MsgBox shows a native message box (the app has no console to print to).
func MsgBox(title, text string) {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(text)
	_, _ = windows.MessageBox(0, m, t, windows.MB_OK|windows.MB_ICONWARNING)
}
