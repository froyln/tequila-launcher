package soft

import (
	"errors"
	"image"
	"os"
	"unsafe"

	"gioui.org/app"
	"golang.org/x/sys/windows"
)

var (
	user32            = windows.NewLazySystemDLL("user32.dll")
	gdi32             = windows.NewLazySystemDLL("gdi32.dll")
	dwmapi            = windows.NewLazySystemDLL("dwmapi.dll")
	dwmFlush          = dwmapi.NewProc("DwmFlush")
	dwmSetAttribute   = dwmapi.NewProc("DwmSetWindowAttribute")
	getDC             = user32.NewProc("GetDC")
	postMessage       = user32.NewProc("PostMessageW")
	getUpdateRect     = user32.NewProc("GetUpdateRect")
	getDeviceCaps     = gdi32.NewProc("GetDeviceCaps")
	setDIBitsToDevice = gdi32.NewProc("SetDIBitsToDevice")
)

const (
	vRefresh   = 116 // for GetDeviceCaps
	ncActivate = 0x86
)

// bitmapInfo is BITMAPINFOHEADER.
type bitmapInfo struct {
	size              uint32
	width, height     int32
	planes, bitCount  uint16
	compression, span uint32
	perMetre          [2]int32
	colours           [2]uint32
}

// Available reports if a window can do without a graphics card, and if the
// system leaves the title bar to the program. Gio draws the window if TEQUILA_GPU is set.
func Available() (ok, bare bool) { return os.Getenv("TEQUILA_GPU") == "", false }

// win32 is a window with one sheet, which the system copies.
type win32 struct {
	window uintptr
	dc     uintptr // belongs to the window, and goes with it
	canvas Canvas
	memory uintptr // not of Go, as it would collect garbage less often with this much in use
	size   int
	rate   float64
	pace   pace
}

func open(e app.ViewEvent) (surface, error) {
	v, ok := e.(app.Win32ViewEvent)
	if !ok {
		return nil, errors.ErrUnsupported
	}
	dc, _, err := getDC.Call(v.HWND)
	if dc == 0 {
		return nil, err
	}
	darkTitle(v.HWND)
	rate, _, _ := getDeviceCaps.Call(dc, vRefresh)
	return &win32{window: v.HWND, dc: dc, rate: float64(rate), canvas: Canvas{Swap: true}}, nil
}

// darkTitle makes the title bar of a window dark, like what is below it. An
// old Windows that cannot do so leaves it as it is.
func darkTitle(window uintptr) {
	on := int32(1)
	for _, name := range []uintptr{20, 19} { // DWMWA_USE_IMMERSIVE_DARK_MODE, and what it was before Windows 10 2004
		if failed, _, _ := dwmSetAttribute.Call(window, name, uintptr(unsafe.Pointer(&on)), unsafe.Sizeof(on)); failed == 0 {
			// The window is on screen already, and Windows 10 only paints the bar
			// again when the focus changes. Waiting for an answer would block both.
			postMessage.Call(window, ncActivate, 0, 0)
			postMessage.Call(window, ncActivate, 1, 0)
			return
		}
	}
}

// begin works as Gio waits for the frame while the system wants it painted.
func (w *win32) begin() []image.Rectangle {
	var r windows.Rect
	if some, _, _ := getUpdateRect.Call(w.window, uintptr(unsafe.Pointer(&r)), 0); some == 0 {
		return nil
	}
	return []image.Rectangle{image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom))}
}

func (w *win32) show(p *Painter, areas []image.Rectangle, size image.Point, _ float32) error {
	if window := (image.Rectangle{Max: size}); w.canvas.Rect != window {
		need := size.X * size.Y * 4
		if need > w.size {
			w.rest()
			// Room for a window that grows.
			m, err := windows.VirtualAlloc(0, uintptr(need+need/2), windows.MEM_RESERVE|windows.MEM_COMMIT, windows.PAGE_READWRITE)
			if err != nil {
				return err
			}
			w.memory, w.size = m, need+need/2
		}
		w.canvas.Rect, w.canvas.Stride = window, size.X*4
		w.canvas.Pix = unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&w.memory))), need)
		areas = []image.Rectangle{window}
	}
	p.Paint(&w.canvas, areas)
	for _, r := range areas {
		// Each area is a picture of its own that begins with its first row, as the
		// system counts rows from below. A negative height puts the first one on top.
		info := bitmapInfo{size: uint32(unsafe.Sizeof(bitmapInfo{})), width: int32(size.X), height: -int32(r.Dy()), planes: 1, bitCount: 32}
		setDIBitsToDevice.Call(w.dc, uintptr(r.Min.X), uintptr(r.Min.Y), uintptr(r.Dx()), uintptr(r.Dy()),
			uintptr(r.Min.X), 0, 0, uintptr(r.Dy()),
			uintptr(unsafe.Pointer(&w.canvas.Pix[r.Min.Y*w.canvas.Stride])), uintptr(unsafe.Pointer(&info)), 0)
	}
	return nil
}

func (w *win32) end() {
	// This waits for the screen. Where it does not, as in Wine, the pace does.
	if dwmFlush.Find() == nil {
		dwmFlush.Call()
	}
	w.pace.wait(w.rate * 1.25)
}

func (w *win32) rest() {
	if w.memory != 0 {
		windows.VirtualFree(w.memory, 0, windows.MEM_RELEASE)
	}
	w.memory, w.size, w.canvas.Pix, w.canvas.Rect = 0, 0, nil, image.Rectangle{}
}

func (w *win32) close() { w.rest() }
