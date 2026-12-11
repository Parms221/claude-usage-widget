//go:build windows

package d2d

import (
	"fmt"
	"math"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Direct2D and DirectWrite are COM APIs: every object is a pointer to a
// vtable, and a method is "call slot N with the object as first argument".
// The slot numbers below follow the declaration order in d2d1.h / dwrite.h.
//
// Floats travel as their bit pattern in an integer argument. That is correct
// on windows/amd64: the Go runtime mirrors the four register arguments into
// XMM0–3, and the rest go on the stack where both kinds look the same.
// 8-byte structs passed by value (D2D1_POINT_2F) ride in one integer register,
// as the x64 calling convention says.

var (
	d2d1DLL   = windows.NewLazySystemDLL("d2d1.dll")
	dwriteDLL = windows.NewLazySystemDLL("dwrite.dll")

	procD2D1CreateFactory   = d2d1DLL.NewProc("D2D1CreateFactory")
	procDWriteCreateFactory = dwriteDLL.NewProc("DWriteCreateFactory")

	iidD2D1Factory   = windows.GUID{Data1: 0x06152247, Data2: 0x6f50, Data3: 0x465a, Data4: [8]byte{0x92, 0x45, 0x11, 0x8b, 0xfd, 0x3b, 0x60, 0x07}}
	iidDWriteFactory = windows.GUID{Data1: 0xb859ee5a, Data2: 0xd838, Data3: 0x4b5b, Data4: [8]byte{0xa2, 0xe8, 0x1a, 0xdc, 0x7d, 0x93, 0xdb, 0x48}}
)

// vtable slots.
const (
	slotRelease = 2

	// ID2D1Factory
	factCreatePathGeometry = 10
	factCreateDCTarget     = 16

	// ID2D1RenderTarget
	rtCreateSolidBrush  = 8
	rtFillRect          = 17
	rtDrawRoundRect     = 18
	rtFillRoundRect     = 19
	rtFillEllipse       = 21
	rtFillGeometry      = 23
	rtDrawText          = 27
	rtSetTransform      = 30
	rtSetTextAntialias  = 34
	rtPushClip          = 45
	rtPopClip           = 46
	rtClear             = 47
	rtBeginDraw         = 48
	rtEndDraw           = 49
	dcrtBindDC          = 57
	brushSetColor       = 8
	pathOpen            = 17
	sinkSetFillMode     = 3
	sinkBeginFigure     = 5
	sinkEndFigure       = 8
	sinkClose           = 9
	sinkAddLine         = 10
	sinkAddBezier       = 11
	dwGetSystemFonts    = 3
	dwCreateTextFormat  = 15
	dwCreateTextLayout  = 18
	dwCreateEllipsis    = 20
	fmtSetTextAlign     = 3
	fmtSetParaAlign     = 4
	fmtSetWrapping      = 5
	fmtSetTrimming      = 9
	layoutGetMetrics    = 60
	collectionFindFamil = 5
)

const (
	dxgiFormatBGRA8    = 87
	alphaPremultiplied = 1
	alphaIgnore        = 3
	errRecreateTarget  = 0x8899000C
	textAAClearType    = 1
	textAAGrayscale    = 2
	drawTextClip       = 0x2
	drawTextColorFont  = 0x4
	fillModeWinding    = 1
	figureEndClosed    = 1
	figureEndOpen      = 0
	wrapNone           = 1
	trimCharacter      = 1
	defaultLocale      = "es-ES"
	antialiasAliased   = 1
)

// Color is a D2D1_COLOR_F (straight alpha, components 0–1).
type Color struct{ R, G, B, A float32 }

// RGB builds an opaque color from a 0xRRGGBB value.
func RGB(hex uint32) Color { return RGBA(hex, 1) }

// RGBA builds a color from a 0xRRGGBB value and an opacity.
func RGBA(hex uint32, a float32) Color {
	return Color{
		R: float32(hex>>16&0xFF) / 255,
		G: float32(hex>>8&0xFF) / 255,
		B: float32(hex&0xFF) / 255,
		A: a,
	}
}

// Alpha returns c with its opacity multiplied by a.
func (c Color) Alpha(a float32) Color { c.A *= a; return c }

// Mix blends c towards o by t (0 = c, 1 = o).
func (c Color) Mix(o Color, t float32) Color {
	return Color{
		R: c.R + (o.R-c.R)*t,
		G: c.G + (o.G-c.G)*t,
		B: c.B + (o.B-c.B)*t,
		A: c.A + (o.A-c.A)*t,
	}
}

// Rect is a D2D1_RECT_F.
type Rect struct{ L, T, R, B float32 }

// XYWH builds a Rect from origin and size.
func XYWH(x, y, w, h float32) Rect { return Rect{x, y, x + w, y + h} }

func (r Rect) W() float32 { return r.R - r.L }
func (r Rect) H() float32 { return r.B - r.T }

// Inset shrinks the rectangle by d on every side.
func (r Rect) Inset(d float32) Rect { return Rect{r.L + d, r.T + d, r.R - d, r.B - d} }

// Contains reports whether the point lies inside r.
func (r Rect) Contains(x, y float32) bool {
	return x >= r.L && x < r.R && y >= r.T && y < r.B
}

type roundedRect struct {
	rect   Rect
	rx, ry float32
}

type ellipse struct {
	center Point
	rx, ry float32
}

type bezier struct{ p1, p2, p3 Point }

// Matrix is a D2D1_MATRIX_3X2_F.
type Matrix [6]float32

// Identity is the no-op transform.
var Identity = Matrix{1, 0, 0, 1, 0, 0}

// ScaleTranslate maps a point p to p*scale + (dx, dy).
func ScaleTranslate(scale, dx, dy float32) Matrix { return Matrix{scale, 0, 0, scale, dx, dy} }

func f32(f float32) uintptr { return uintptr(math.Float32bits(f)) }

func pt(p Point) uintptr {
	return uintptr(math.Float32bits(p.X)) | uintptr(math.Float32bits(p.Y))<<32
}

// call invokes vtable slot idx of the COM object obj. Pointer arguments are
// converted to uintptr at the call site; uintptrescapes keeps them alive
// (and off the movable stack) for the duration of the call.
//
//go:uintptrescapes
func call(obj uintptr, idx uintptr, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(unsafe.Pointer(obj))
	fn := *(*uintptr)(unsafe.Pointer(vtbl + idx*unsafe.Sizeof(uintptr(0))))
	var a [10]uintptr
	a[0] = obj
	n := copy(a[1:], args)
	r, _, _ := syscall.SyscallN(fn, a[:n+1]...)
	return r
}

func release(obj uintptr) {
	if obj != 0 {
		call(obj, slotRelease)
	}
}

func failed(hr uintptr) bool { return int32(hr) < 0 }

func hrErr(what string, hr uintptr) error {
	return fmt.Errorf("%s: HRESULT 0x%08X", what, uint32(hr))
}

// Factory owns the Direct2D and DirectWrite factories plus every
// device-independent resource (text formats, geometries, stroke styles).
type Factory struct {
	d2d, dw  uintptr
	fonts    uintptr // system font collection (lazy)
	formats  map[fontKey]uintptr
	ellipsis map[uintptr]uintptr // per text format
}

// NewFactory loads d2d1.dll / dwrite.dll and creates both factories.
func NewFactory() (*Factory, error) {
	if err := procD2D1CreateFactory.Find(); err != nil {
		return nil, err
	}
	if err := procDWriteCreateFactory.Find(); err != nil {
		return nil, err
	}
	f := &Factory{formats: map[fontKey]uintptr{}, ellipsis: map[uintptr]uintptr{}}
	hr, _, _ := procD2D1CreateFactory.Call(0, /* single threaded */
		uintptr(unsafe.Pointer(&iidD2D1Factory)), 0, uintptr(unsafe.Pointer(&f.d2d)))
	if failed(hr) {
		return nil, hrErr("D2D1CreateFactory", hr)
	}
	hr, _, _ = procDWriteCreateFactory.Call(0, /* shared */
		uintptr(unsafe.Pointer(&iidDWriteFactory)), uintptr(unsafe.Pointer(&f.dw)))
	if failed(hr) {
		return nil, hrErr("DWriteCreateFactory", hr)
	}
	return f, nil
}

// HasFont reports whether a font family is installed.
func (f *Factory) HasFont(family string) bool {
	if f.fonts == 0 {
		if failed(call(f.dw, dwGetSystemFonts, uintptr(unsafe.Pointer(&f.fonts)), 0)) || f.fonts == 0 {
			return false
		}
	}
	name, err := windows.UTF16PtrFromString(family)
	if err != nil {
		return false
	}
	var index uint32
	var exists int32
	hr := call(f.fonts, collectionFindFamil, uintptr(unsafe.Pointer(name)),
		uintptr(unsafe.Pointer(&index)), uintptr(unsafe.Pointer(&exists)))
	return !failed(hr) && exists != 0
}

// Font describes a text style; sizes are in pixels of the target.
type Font struct {
	Family string
	Size   float32
	Weight int // 400 regular, 600 semibold, 700 bold
}

type fontKey struct {
	family string
	size   int32 // 1/16 px
	weight int
}

func (f *Factory) format(font Font) uintptr {
	if font.Weight == 0 {
		font.Weight = 400
	}
	key := fontKey{font.Family, int32(font.Size * 16), font.Weight}
	if tf, ok := f.formats[key]; ok {
		return tf
	}
	family, _ := windows.UTF16PtrFromString(font.Family)
	locale, _ := windows.UTF16PtrFromString(defaultLocale)
	var tf uintptr
	hr := call(f.dw, dwCreateTextFormat,
		uintptr(unsafe.Pointer(family)), 0,
		uintptr(font.Weight), 0 /* normal style */, 5, /* normal stretch */
		f32(font.Size), uintptr(unsafe.Pointer(locale)), uintptr(unsafe.Pointer(&tf)))
	if failed(hr) {
		tf = 0
	} else {
		call(tf, fmtSetWrapping, wrapNone)
	}
	f.formats[key] = tf
	return tf
}

// Measure returns the size of s set in font on a single line.
func (f *Factory) Measure(s string, font Font) (w, h float32) {
	tf := f.format(font)
	if tf == 0 || s == "" {
		return 0, 0
	}
	u := utf16of(s)
	call(tf, fmtSetTextAlign, 0)
	call(tf, fmtSetParaAlign, 0)
	f.setTrim(tf, false)
	var layout uintptr
	hr := call(f.dw, dwCreateTextLayout, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)),
		tf, f32(100000), f32(100000), uintptr(unsafe.Pointer(&layout)))
	if failed(hr) || layout == 0 {
		return 0, 0
	}
	defer release(layout)
	var m struct {
		left, top, width, widthTrailing, height, layoutW, layoutH float32
		maxBidi, lines                                            uint32
	}
	call(layout, layoutGetMetrics, uintptr(unsafe.Pointer(&m)))
	return m.widthTrailing, m.height
}

// setTrim toggles end-of-line ellipsis on a text format.
func (f *Factory) setTrim(tf uintptr, on bool) {
	trim := struct{ granularity, delimiter, count uint32 }{}
	var sign uintptr
	if on {
		trim.granularity = trimCharacter
		sign = f.ellipsis[tf]
		if sign == 0 {
			call(f.dw, dwCreateEllipsis, tf, uintptr(unsafe.Pointer(&sign)))
			f.ellipsis[tf] = sign
		}
	}
	call(tf, fmtSetTrimming, uintptr(unsafe.Pointer(&trim)), sign)
}

func utf16of(s string) []uint16 {
	u, err := windows.UTF16FromString(s)
	if err != nil || len(u) == 0 {
		return []uint16{0}
	}
	return u[:len(u)-1] // drop the terminator: lengths are passed explicitly
}

// Geometry is a device-independent filled shape.
type Geometry struct{ g uintptr }

// NewPath builds a geometry from SVG path data.
func (f *Factory) NewPath(svg string) (*Geometry, error) {
	segs, err := ParseSVGPath(svg)
	if err != nil {
		return nil, err
	}
	var g, sink uintptr
	if hr := call(f.d2d, factCreatePathGeometry, uintptr(unsafe.Pointer(&g))); failed(hr) {
		return nil, hrErr("CreatePathGeometry", hr)
	}
	if hr := call(g, pathOpen, uintptr(unsafe.Pointer(&sink))); failed(hr) {
		release(g)
		return nil, hrErr("PathGeometry.Open", hr)
	}
	call(sink, sinkSetFillMode, fillModeWinding)
	open := false
	for i := range segs {
		s := &segs[i]
		switch s.Kind {
		case 'M':
			if open {
				call(sink, sinkEndFigure, figureEndOpen)
			}
			call(sink, sinkBeginFigure, pt(s.P), 0 /* filled */)
			open = true
		case 'L':
			if open {
				call(sink, sinkAddLine, pt(s.P))
			}
		case 'C':
			if open {
				b := bezier{s.P1, s.P2, s.P}
				call(sink, sinkAddBezier, uintptr(unsafe.Pointer(&b)))
			}
		case 'Z':
			if open {
				call(sink, sinkEndFigure, figureEndClosed)
				open = false
			}
		}
	}
	if open {
		call(sink, sinkEndFigure, figureEndOpen)
	}
	hr := call(sink, sinkClose)
	release(sink)
	if failed(hr) {
		release(g)
		return nil, hrErr("GeometrySink.Close", hr)
	}
	return &Geometry{g: g}, nil
}

// Target is a GDI-bound Direct2D render target: it draws into whatever
// device context it is bound to (a memory DIB here).
type Target struct {
	f             *Factory
	rt            uintptr
	brush         uintptr
	premultiplied bool

	// Argument scratch space. The COM calls receive pointers to these, so
	// they must not live on a goroutine stack that can move mid-call.
	color  Color
	rect   Rect
	rrect  roundedRect
	circle ellipse
	matrix Matrix
}

// renderSoftware is D2D1_RENDER_TARGET_TYPE_SOFTWARE. The frames end up in a
// GDI bitmap anyway, and they are small and drawn only when something changes;
// rasterizing them on the CPU spares the process a Direct3D device and the
// tens of megabytes of GPU driver that come with it.
const renderSoftware = 1

// NewTarget creates a DC render target. With premultiplied=true the surface
// keeps per-pixel alpha (for layered windows) and text uses grayscale
// antialiasing; otherwise the surface is opaque and text can use ClearType.
func (f *Factory) NewTarget(premultiplied bool) (*Target, error) {
	alpha := uint32(alphaIgnore)
	if premultiplied {
		alpha = alphaPremultiplied
	}
	props := struct {
		kind         uint32
		format       uint32
		alpha        uint32
		dpiX, dpiY   float32
		usage, level uint32
	}{renderSoftware, dxgiFormatBGRA8, alpha, 96, 96, 0, 0}
	t := &Target{f: f, premultiplied: premultiplied}
	hr := call(f.d2d, factCreateDCTarget, uintptr(unsafe.Pointer(&props)), uintptr(unsafe.Pointer(&t.rt)))
	if failed(hr) {
		return nil, hrErr("CreateDCRenderTarget", hr)
	}
	t.color = Color{1, 1, 1, 1}
	hr = call(t.rt, rtCreateSolidBrush, uintptr(unsafe.Pointer(&t.color)), 0, uintptr(unsafe.Pointer(&t.brush)))
	if failed(hr) {
		release(t.rt)
		return nil, hrErr("CreateSolidColorBrush", hr)
	}
	return t, nil
}

// Release frees the target and its device resources.
func (t *Target) Release() {
	release(t.brush)
	release(t.rt)
	t.brush, t.rt = 0, 0
}

// Begin binds the target to hdc (w×h pixels) and opens a frame.
func (t *Target) Begin(hdc uintptr, w, h int) error {
	rc := struct{ l, t, r, b int32 }{0, 0, int32(w), int32(h)}
	if hr := call(t.rt, dcrtBindDC, hdc, uintptr(unsafe.Pointer(&rc))); failed(hr) {
		return hrErr("BindDC", hr)
	}
	call(t.rt, rtBeginDraw)
	t.setTransform(Identity)
	mode := uintptr(textAAClearType)
	if t.premultiplied {
		mode = textAAGrayscale
	}
	call(t.rt, rtSetTextAntialias, mode)
	return nil
}

// End closes the frame. recreate=true means the device was lost and the
// target must be rebuilt before drawing again.
func (t *Target) End() (recreate bool, err error) {
	hr := call(t.rt, rtEndDraw, 0, 0)
	if uint32(hr) == errRecreateTarget {
		return true, nil
	}
	if failed(hr) {
		return false, hrErr("EndDraw", hr)
	}
	return false, nil
}

func (t *Target) use(c Color) uintptr {
	t.color = c
	call(t.brush, brushSetColor, uintptr(unsafe.Pointer(&t.color)))
	return t.brush
}

func (t *Target) setTransform(m Matrix) {
	t.matrix = m
	call(t.rt, rtSetTransform, uintptr(unsafe.Pointer(&t.matrix)))
}

// Clear fills the whole surface (use a zero Color for full transparency).
func (t *Target) Clear(c Color) {
	t.color = c
	call(t.rt, rtClear, uintptr(unsafe.Pointer(&t.color)))
}

// FillRect paints an axis-aligned rectangle.
func (t *Target) FillRect(r Rect, c Color) {
	brush := t.use(c)
	t.rect = r
	call(t.rt, rtFillRect, uintptr(unsafe.Pointer(&t.rect)), brush)
}

// FillRoundRect paints a rectangle with rounded corners.
func (t *Target) FillRoundRect(r Rect, radius float32, c Color) {
	if radius <= 0 {
		t.FillRect(r, c)
		return
	}
	brush := t.use(c)
	t.rrect = roundedRect{r, radius, radius}
	call(t.rt, rtFillRoundRect, uintptr(unsafe.Pointer(&t.rrect)), brush)
}

// StrokeRoundRect outlines a rounded rectangle.
func (t *Target) StrokeRoundRect(r Rect, radius, width float32, c Color) {
	brush := t.use(c)
	t.rrect = roundedRect{r, radius, radius}
	call(t.rt, rtDrawRoundRect, uintptr(unsafe.Pointer(&t.rrect)), brush, f32(width), 0)
}

// FillCircle paints a disc.
func (t *Target) FillCircle(cx, cy, radius float32, c Color) {
	brush := t.use(c)
	t.circle = ellipse{Point{cx, cy}, radius, radius}
	call(t.rt, rtFillEllipse, uintptr(unsafe.Pointer(&t.circle)), brush)
}

// FillPath paints g scaled by scale with its origin at (x, y).
func (t *Target) FillPath(g *Geometry, x, y, scale float32, c Color) {
	if g == nil {
		return
	}
	t.setTransform(ScaleTranslate(scale, x, y))
	call(t.rt, rtFillGeometry, g.g, t.use(c), 0)
	t.setTransform(Identity)
}

// PushClip restricts drawing to r until PopClip.
func (t *Target) PushClip(r Rect) {
	t.rect = r
	call(t.rt, rtPushClip, uintptr(unsafe.Pointer(&t.rect)), antialiasAliased)
}

// PopClip removes the last clip.
func (t *Target) PopClip() { call(t.rt, rtPopClip) }

// Horizontal and vertical text alignment.
const (
	AlignStart  = 0
	AlignEnd    = 1
	AlignCenter = 2
)

// Text draws one line of text inside r. Text that does not fit is cut with
// an ellipsis.
func (t *Target) Text(s string, font Font, r Rect, c Color, halign, valign int) {
	if s == "" || r.R <= r.L {
		return
	}
	tf := t.f.format(font)
	if tf == 0 {
		return
	}
	u := utf16of(s)
	call(tf, fmtSetTextAlign, uintptr(halign))
	call(tf, fmtSetParaAlign, uintptr(valign))
	t.f.setTrim(tf, true)
	brush := t.use(c)
	t.rect = r
	call(t.rt, rtDrawText, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), tf,
		uintptr(unsafe.Pointer(&t.rect)), brush, drawTextClip|drawTextColorFont, 0)
}
