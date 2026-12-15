//go:build windows

package overlay

import (
	"fmt"
	"sync"
	"syscall"
	"unsafe"
)

// State is what the main UI reports to the floating controller.
type State struct {
	Active   bool    `json:"active"`
	Kind     string  `json:"kind"`
	Title    string  `json:"title"`
	Artist   string  `json:"artist"`
	Subtitle string  `json:"subtitle"`
	Playing  bool    `json:"playing"`
	Position float64 `json:"position"`
	Duration float64 `json:"duration"`
}

// Controller owns the always-on-top floating playback window.
type Controller struct {
	mu        sync.Mutex
	state     State
	enabled   bool
	opacity   int // 20..100
	hwnd      uintptr
	visible   bool
	hover     bool
	suspended bool
	hot       int // hovered button index, -1 none
	dirty     bool
	onAction  func(string)

	winW, winH int32
	scale      float64

	btns [4]rect
}

type rect struct{ l, t, r, b int32 }

// New creates a controller. The window is created by Start.
func New() *Controller {
	return &Controller{enabled: true, opacity: 85, suspended: true, hot: -1}
}

// SetSuspended hides the panel without touching the user preference. It is used
// while the main window is visible: floating controls must never overlap it.
func (c *Controller) SetSuspended(on bool) {
	c.mu.Lock()
	c.suspended = on
	c.mu.Unlock()
	c.wake()
}

// SetEnabled shows or hides the floating window immediately.
func (c *Controller) SetEnabled(on bool) {
	c.mu.Lock()
	c.enabled = on
	c.mu.Unlock()
	c.wake()
}

// Enabled reports whether the floating window is allowed.
func (c *Controller) Enabled() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.enabled
}

// SetOpacity sets the resting alpha in percent (20..100).
func (c *Controller) SetOpacity(pct int) {
	if pct < 20 {
		pct = 20
	}
	if pct > 100 {
		pct = 100
	}
	c.mu.Lock()
	c.opacity = pct
	c.mu.Unlock()
	c.applyAlpha()
	c.wake()
}

// Opacity returns the configured alpha percentage.
func (c *Controller) Opacity() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.opacity
}

// SetOnAction registers the callback used for button presses.
func (c *Controller) SetOnAction(fn func(string)) {
	c.mu.Lock()
	c.onAction = fn
	c.mu.Unlock()
}

// SetState updates what the floating window shows.
func (c *Controller) SetState(st State) {
	c.mu.Lock()
	if st.Position < 0 {
		st.Position = 0
	}
	c.state = st
	c.dirty = true
	c.mu.Unlock()
	c.wake()
}

// State returns the last reported state.
func (c *Controller) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

func (c *Controller) wake() {
	c.mu.Lock()
	hwnd := c.hwnd
	c.mu.Unlock()
	if hwnd != 0 {
		procPostMessageW.Call(hwnd, wmOverlayUpdate, 0, 0)
	}
}

// Start creates the window and runs its message loop on a dedicated thread.
func (c *Controller) Start() error {
	ready := make(chan error, 1)
	go c.run(ready)
	return <-ready
}

const (
	wmOverlayUpdate = 0x800A
	wmTimerID       = 1
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procRegisterClassExW        = user32.NewProc("RegisterClassExW")
	procCreateWindowExW         = user32.NewProc("CreateWindowExW")
	procDefWindowProcW          = user32.NewProc("DefWindowProcW")
	procDestroyWindow           = user32.NewProc("DestroyWindow")
	procShowWindow              = user32.NewProc("ShowWindow")
	procUpdateWindow            = user32.NewProc("UpdateWindow")
	procInvalidateRect          = user32.NewProc("InvalidateRect")
	procGetMessageW             = user32.NewProc("GetMessageW")
	procTranslateMessage        = user32.NewProc("TranslateMessage")
	procDispatchMessageW        = user32.NewProc("DispatchMessageW")
	procPostQuitMessage         = user32.NewProc("PostQuitMessage")
	procPostMessageW            = user32.NewProc("PostMessageW")
	procSetTimer                = user32.NewProc("SetTimer")
	procSetLayeredWindowAttribs = user32.NewProc("SetLayeredWindowAttributes")
	procSetWindowRgn            = user32.NewProc("SetWindowRgn")
	procRoundRect               = gdi32.NewProc("RoundRect")
	procBeginPaint              = user32.NewProc("BeginPaint")
	procEndPaint                = user32.NewProc("EndPaint")
	procGetClientRect           = user32.NewProc("GetClientRect")
	procDrawTextW               = user32.NewProc("DrawTextW")
	procFillRect                = user32.NewProc("FillRect")
	procCreateFontW             = gdi32.NewProc("CreateFontW")
	procSelectObject            = gdi32.NewProc("SelectObject")
	procDeleteObject            = gdi32.NewProc("DeleteObject")
	procCreateSolidBrush        = gdi32.NewProc("CreateSolidBrush")
	procSetTextColor            = gdi32.NewProc("SetTextColor")
	procSetBkMode               = gdi32.NewProc("SetBkMode")
	procCreateRoundRectRgn      = gdi32.NewProc("CreateRoundRectRgn")
	procCreateCompatibleDC      = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap  = gdi32.NewProc("CreateCompatibleBitmap")
	procBitBlt                  = gdi32.NewProc("BitBlt")
	procReleaseCapture          = user32.NewProc("ReleaseCapture")
	procSendMessageW            = user32.NewProc("SendMessageW")
	procTrackMouseEvent         = user32.NewProc("TrackMouseEvent")
	procSystemParametersInfoW   = user32.NewProc("SystemParametersInfoW")
	procGetDpiForWindow         = user32.NewProc("GetDpiForWindow")
	procSetCursorPos            = user32.NewProc("SetCursorPos")
	procGetCursorPos            = user32.NewProc("GetCursorPos")
	procGetWindowRect           = user32.NewProc("GetWindowRect")
	procLoadCursorW             = user32.NewProc("LoadCursorW")
	procGetModuleHandleW        = kernel32.NewProc("GetModuleHandleW")
	procGetStockObject          = gdi32.NewProc("GetStockObject")
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      struct{ x, y int32 }
}

type paintStruct struct {
	hdc         uintptr
	fErase      int32
	rcPaint     rect
	fRestore    int32
	fIncUpdate  int32
	rgbReserved [32]byte
}

type trackMouseEvent struct {
	cbSize      uint32
	dwFlags     uint32
	hwndTrack   uintptr
	dwHoverTime uint32
}

func (c *Controller) run(ready chan error) {
	// A window and its message loop must stay on one OS thread.
	runtimeLockOSThread()
	defer runtimeUnlockOSThread()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := syscall.UTF16PtrFromString("LuminaOverlay")
	cursor, _, _ := procLoadCursorW.Call(0, 32512) // IDC_ARROW

	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   syscall.NewCallback(c.wndProc),
		hInstance:     hInst,
		hCursor:       cursor,
		lpszClassName: className,
	}
	if atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		ready <- fmt.Errorf("register overlay class: %v", err)
		return
	}

	dpi := c.dpi()
	c.scale = float64(dpi) / 96.0
	if c.scale < 1 {
		c.scale = 1
	}
	c.winW = int32(460 * c.scale)
	c.winH = int32(112 * c.scale)

	// Bottom-right of the work area, above the taskbar.
	var wa rect
	procSystemParametersInfoW.Call(0x0030, 0, uintptr(unsafe.Pointer(&wa)), 0)
	x := wa.r - c.winW - int32(24*c.scale)
	y := wa.b - c.winH - int32(24*c.scale)
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}

	exStyle := uintptr(0x00000008 | 0x00000080 | 0x00080000 | 0x02000000) // TOPMOST | TOOLWINDOW | LAYERED | NOACTIVATE
	hwnd, _, err := procCreateWindowExW.Call(
		exStyle, uintptr(unsafe.Pointer(className)), 0,
		0x80000000, // WS_POPUP
		uintptr(x), uintptr(y), uintptr(c.winW), uintptr(c.winH),
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		ready <- fmt.Errorf("create overlay window: %v", err)
		return
	}
	c.mu.Lock()
	c.hwnd = hwnd
	c.mu.Unlock()

	rgn, _, _ := procCreateRoundRectRgn.Call(0, 0, uintptr(c.winW)+1, uintptr(c.winH)+1, uintptr(int32(20*c.scale)), uintptr(int32(20*c.scale)))
	procSetWindowRgn.Call(hwnd, rgn, 1)
	c.applyAlpha()
	procSetTimer.Call(hwnd, wmTimerID, 250, 0)

	ready <- nil

	var m msg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func (c *Controller) dpi() uint32 {
	hdc, _, _ := user32.NewProc("GetDC").Call(0)
	defer user32.NewProc("ReleaseDC").Call(0, hdc)
	// LOGPIXELSY = 90
	dpi, _, _ := gdi32.NewProc("GetDeviceCaps").Call(hdc, 90)
	if dpi < 96 {
		return 96
	}
	return uint32(dpi)
}

func (c *Controller) wndProc(hwnd uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	switch msg {
	case 0x000F: // WM_PAINT
		c.onPaint(hwnd)
		return 0
	case 0x0113: // WM_TIMER
		c.onTimer(hwnd)
		return 0
	case wmOverlayUpdate:
		c.onTimer(hwnd)
		return 0
	case 0x0200: // WM_MOUSEMOVE
		c.onMouseMove(hwnd, lparam)
		return 0
	case 0x02A3: // WM_MOUSELEAVE
		c.mu.Lock()
		c.hover = false
		c.hot = -1
		c.dirty = true
		c.mu.Unlock()
		c.applyAlpha()
		procInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case 0x0201: // WM_LBUTTONDOWN
		return c.onLButtonDown(hwnd, lparam)
	case 0x0002: // WM_DESTROY
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wparam, lparam)
	return r
}

func (c *Controller) targetAlpha() byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	base := float64(c.opacity) / 100 * 255
	if c.hover {
		base *= 0.45
		if base < 70 {
			base = 70
		}
	}
	return byte(base)
}

func (c *Controller) applyAlpha() {
	c.mu.Lock()
	hwnd := c.hwnd
	c.mu.Unlock()
	if hwnd == 0 {
		return
	}
	procSetLayeredWindowAttribs.Call(hwnd, 0, uintptr(c.targetAlpha()), 0x00000002) // LWA_ALPHA
}

func (c *Controller) shouldShow() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.enabled && !c.suspended && c.state.Active
}

func (c *Controller) onTimer(hwnd uintptr) {
	want := c.shouldShow()
	c.mu.Lock()
	visible := c.visible
	dirty := c.dirty
	c.mu.Unlock()
	if want != visible {
		c.mu.Lock()
		c.visible = want
		c.mu.Unlock()
		if want {
			procShowWindow.Call(hwnd, 4)                                               // SW_SHOWNOACTIVATE
			user32.NewProc("SetWindowPos").Call(hwnd, ^uintptr(0), 0, 0, 0, 0, 0x0013) // TOPMOST, no move/size/activate
			c.applyAlpha()
		} else {
			procShowWindow.Call(hwnd, 0) // SW_HIDE
		}
		dirty = true
	}
	if dirty {
		c.mu.Lock()
		c.dirty = false
		c.mu.Unlock()
		procInvalidateRect.Call(hwnd, 0, 0)
	}
}

func (c *Controller) layout() (buttons [4]rect, icon, titleR, subR, timeR, barR rect) {
	s := c.scale
	w := c.winW
	h := c.winH
	pad := int32(14 * s)
	iconSize := int32(42 * s)
	icon = rect{pad, (h - iconSize) / 2, pad + iconSize, (h + iconSize) / 2}
	btnSize := int32(28 * s)
	gap := int32(4 * s)
	bx := w - pad - (btnSize*4 + gap*3)
	by := (h - btnSize) / 2
	for i := 0; i < 4; i++ {
		x := bx + int32(i)*(btnSize+gap)
		buttons[i] = rect{x, by, x + btnSize, by + btnSize}
	}
	textX := icon.r + int32(12*s)
	textR := buttons[0].l - int32(10*s)
	titleR = rect{textX, int32(14 * s), textR, int32(34 * s)}
	subR = rect{textX, int32(35 * s), textR, int32(72 * s)}
	timeR = rect{textX, h - int32(30*s), textR, h - int32(14*s)}
	barR = rect{pad, h - int32(10*s), w - pad, h - int32(7*s)}
	return
}

func (c *Controller) onPaint(hwnd uintptr) {
	var ps paintStruct
	hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	defer procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))

	var cr rect
	procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cr)))
	w := cr.r
	h := cr.b
	if w <= 0 || h <= 0 {
		return
	}

	memDC, _, _ := procCreateCompatibleDC.Call(hdc)
	memBmp, _, _ := procCreateCompatibleBitmap.Call(hdc, uintptr(w), uintptr(h))
	oldBmp, _, _ := procSelectObject.Call(memDC, memBmp)
	defer func() {
		procSelectObject.Call(memDC, oldBmp)
		procDeleteObject.Call(memBmp)
		procDeleteObject.Call(memDC)
	}()

	c.mu.Lock()
	st := c.state
	hot := c.hot
	c.mu.Unlock()

	s := c.scale
	// Background card.
	bg, _, _ := procCreateSolidBrush.Call(rgb(28, 28, 32))
	procFillRect.Call(memDC, uintptr(unsafe.Pointer(&rect{0, 0, w, h})), bg)
	procDeleteObject.Call(bg)

	buttons, icon, titleR, subR, timeR, barR := c.layout()

	// Icon tile.
	tile, _, _ := procCreateSolidBrush.Call(rgb(52, 52, 58))
	oldBrush, _, _ := procSelectObject.Call(memDC, tile)
	nullPen, _, _ := procGetStockObject.Call(8) // NULL_PEN
	oldPen, _, _ := procSelectObject.Call(memDC, nullPen)
	procCreateRoundRectRgn.Call(0, 0, 0, 0, 0, 0) // no-op guard for unused proc
	procRoundRect.Call(memDC, uintptr(icon.l), uintptr(icon.t), uintptr(icon.r), uintptr(icon.b), uintptr(int32(10*s)), uintptr(int32(10*s)))
	procSelectObject.Call(memDC, oldPen)
	procSelectObject.Call(memDC, oldBrush)
	procDeleteObject.Call(tile)

	// Glyph inside the tile.
	glyph := "\uE8D6" // music note
	if st.Kind == "video" {
		glyph = "\uE714" // video
	}
	iconFont := createFont(int32(18*s), 600, "Segoe MDL2 Assets")
	oldFont, _, _ := procSelectObject.Call(memDC, iconFont)
	procSetTextColor.Call(memDC, rgb(10, 132, 255))
	procSetBkMode.Call(memDC, 1)                // TRANSPARENT
	drawText(memDC, glyph, icon, 0x0024|0x0001) // CENTER | VCenter
	procSelectObject.Call(memDC, oldFont)
	procDeleteObject.Call(iconFont)

	// Title.
	title := st.Title
	if title == "" {
		title = "Lumina"
	}
	titleFont := createFont(int32(14*s), 600, "Segoe UI Semibold")
	oldFont, _, _ = procSelectObject.Call(memDC, titleFont)
	procSetTextColor.Call(memDC, rgb(245, 245, 247))
	drawText(memDC, title, titleR, 0x0020|0x0004|0x8000|0x0800)
	procSelectObject.Call(memDC, oldFont)
	procDeleteObject.Call(titleFont)

	// Subtitle (or artist).
	line := st.Subtitle
	if line == "" {
		line = st.Artist
	}
	if line != "" {
		subFont := createFont(int32(12*s), 400, "Segoe UI")
		oldFont, _, _ = procSelectObject.Call(memDC, subFont)
		procSetTextColor.Call(memDC, rgb(196, 196, 202))
		drawText(memDC, line, subR, 0x0010|0x0800|0x8000)
		procSelectObject.Call(memDC, oldFont)
		procDeleteObject.Call(subFont)
	}

	// Time.
	timeFont := createFont(int32(10.5*s), 400, "Segoe UI")
	oldFont, _, _ = procSelectObject.Call(memDC, timeFont)
	procSetTextColor.Call(memDC, rgb(150, 150, 158))
	drawText(memDC, fmt.Sprintf("%s / %s", clock(st.Position), clock(st.Duration)), timeR, 0x0020|0x0004|0x0800)
	procSelectObject.Call(memDC, oldFont)
	procDeleteObject.Call(timeFont)

	// Progress bar.
	track, _, _ := procCreateSolidBrush.Call(rgb(58, 58, 64))
	procFillRect.Call(memDC, uintptr(unsafe.Pointer(&barR)), track)
	procDeleteObject.Call(track)
	if st.Duration > 0 {
		pct := st.Position / st.Duration
		if pct > 1 {
			pct = 1
		}
		if pct < 0 {
			pct = 0
		}
		w2 := barR.l + int32(float64(barR.r-barR.l)*pct)
		fill, _, _ := procCreateSolidBrush.Call(rgb(10, 132, 255))
		procFillRect.Call(memDC, uintptr(unsafe.Pointer(&rect{barR.l, barR.t, w2, barR.b})), fill)
		procDeleteObject.Call(fill)
	}

	// Buttons.
	glyphs := [4]string{"\uE892", "\uE768", "\uE893", "\uE711"}
	if st.Playing {
		glyphs[1] = "\uE769"
	}
	btnFont := createFont(int32(14*s), 400, "Segoe MDL2 Assets")
	for i := 0; i < 4; i++ {
		if hot == i {
			hb, _, _ := procCreateSolidBrush.Call(rgb(52, 52, 58))
			procFillRect.Call(memDC, uintptr(unsafe.Pointer(&buttons[i])), hb)
			procDeleteObject.Call(hb)
		}
		oldFont, _, _ = procSelectObject.Call(memDC, btnFont)
		if i == 3 {
			procSetTextColor.Call(memDC, rgb(160, 160, 166))
		} else {
			procSetTextColor.Call(memDC, rgb(235, 235, 240))
		}
		drawText(memDC, glyphs[i], buttons[i], 0x0024|0x0001)
		procSelectObject.Call(memDC, oldFont)
	}
	procDeleteObject.Call(btnFont)

	procBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), memDC, 0, 0, 0x00CC0020) // SRCCOPY
}

func (c *Controller) onMouseMove(hwnd uintptr, lparam uintptr) {
	x := int32(int16(lparam & 0xFFFF))
	y := int32(int16((lparam >> 16) & 0xFFFF))
	buttons, _, _, _, _, _ := c.layout()
	hot := -1
	for i := 0; i < 4; i++ {
		if x >= buttons[i].l && x <= buttons[i].r && y >= buttons[i].t && y <= buttons[i].b {
			hot = i
			break
		}
	}
	c.mu.Lock()
	wasHover := c.hover
	oldHot := c.hot
	c.hover = true
	c.hot = hot
	c.mu.Unlock()
	if !wasHover {
		tme := trackMouseEvent{cbSize: uint32(unsafe.Sizeof(trackMouseEvent{})), dwFlags: 0x00000002, hwndTrack: hwnd, dwHoverTime: 0xFFFFFFFF}
		procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
		c.applyAlpha()
	}
	if oldHot != hot {
		procInvalidateRect.Call(hwnd, 0, 0)
	}
}

func (c *Controller) onLButtonDown(hwnd uintptr, lparam uintptr) uintptr {
	x := int32(int16(lparam & 0xFFFF))
	y := int32(int16((lparam >> 16) & 0xFFFF))
	buttons, _, _, _, _, _ := c.layout()
	action := ""
	for i := 0; i < 4; i++ {
		if x >= buttons[i].l && x <= buttons[i].r && y >= buttons[i].t && y <= buttons[i].b {
			switch i {
			case 0:
				action = "prev"
			case 1:
				action = "toggle"
			case 2:
				action = "next"
			case 3:
				action = "close"
			}
			break
		}
	}
	if action == "" {
		// Let Windows drag the frameless window.
		procReleaseCapture.Call()
		procSendMessageW.Call(hwnd, 0x00A1, 2, 0) // WM_NCLBUTTONDOWN, HTCAPTION
		return 0
	}
	c.mu.Lock()
	fn := c.onAction
	c.mu.Unlock()
	if fn != nil {
		fn(action)
	}
	return 0
}

func rgb(r, g, b byte) uintptr {
	return uintptr(uint32(r) | uint32(g)<<8 | uint32(b)<<16)
}

func createFont(height int32, weight int32, face string) uintptr {
	name, _ := syscall.UTF16PtrFromString(face)
	h, _, _ := procCreateFontW.Call(
		uintptr(-height), 0, 0, 0, uintptr(weight), 0, 0, 0,
		1, 0, 0, 5, 0, uintptr(unsafe.Pointer(name)),
	)
	return h
}

func drawText(hdc uintptr, s string, r rect, flags uintptr) {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		return
	}
	rr := r
	procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(p)), ^uintptr(0), uintptr(unsafe.Pointer(&rr)), flags)
}

func clock(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	t := int(sec + 0.5)
	h := t / 3600
	m := (t % 3600) / 60
	s := t % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}
