package soft

/*
#cgo pkg-config: wayland-client
#define _GNU_SOURCE
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <unistd.h>
#include <wayland-client.h>

typedef struct {
	struct wl_shm *shm;
	int decorated; // the system can draw the title bar
	int rgb;       // red can come first
} globals;

typedef struct {
	struct wl_shm_pool *pool;
	struct wl_buffer *buffer;
	void *pixels;
	size_t size;
	int busy; // the system may still read it
} sheet;

static void on_format(void *data, struct wl_shm *shm, uint32_t format) {
	if (format == WL_SHM_FORMAT_XBGR8888) ((globals *)data)->rgb = 1;
}
static const struct wl_shm_listener shm_listener = {.format = on_format};

static void on_global(void *data, struct wl_registry *reg, uint32_t name, const char *what, uint32_t version) {
	globals *g = data;
	if (!strcmp(what, "wl_shm") && !g->shm) {
		g->shm = wl_registry_bind(reg, name, &wl_shm_interface, 1);
		wl_shm_add_listener(g->shm, &shm_listener, g);
	} else if (!strcmp(what, "zxdg_decoration_manager_v1")) {
		g->decorated = 1;
	}
}
static void on_gone(void *data, struct wl_registry *reg, uint32_t name) {}
static const struct wl_registry_listener registry_listener = {on_global, on_gone};

// find_globals asks in a queue of its own, as Gio reads the usual one.
static struct wl_event_queue *find_globals(struct wl_display *d, globals *g) {
	struct wl_event_queue *q = wl_display_create_queue(d);
	struct wl_display *w = wl_proxy_create_wrapper(d);
	if (!q || !w) return NULL;
	wl_proxy_set_queue((struct wl_proxy *)w, q);
	struct wl_registry *reg = wl_display_get_registry(w);
	wl_proxy_wrapper_destroy(w);
	wl_registry_add_listener(reg, &registry_listener, g);
	int failed = wl_display_roundtrip_queue(d, q) < 0 || wl_display_roundtrip_queue(d, q) < 0;
	wl_registry_destroy(reg);
	if (failed || !g->shm) {
		if (g->shm) wl_shm_destroy(g->shm);
		g->shm = NULL;
		wl_event_queue_destroy(q);
		return NULL;
	}
	return q;
}

static void on_awake(void *data, struct wl_callback *c, uint32_t serial) { wl_callback_destroy(c); }
static const struct wl_callback_listener awake_listener = {on_awake};

// wake has the system send something. Waiting for our own answers may have read
// events that Gio, which knows nothing of it, would still wait for.
static void wake(struct wl_display *d) { wl_callback_add_listener(wl_display_sync(d), &awake_listener, NULL); }

// probe reports if the system takes pictures and draws title bars.
static int probe(void) {
	struct wl_display *d = wl_display_connect(NULL);
	if (!d) return 0;
	globals g = {0};
	struct wl_event_queue *q = find_globals(d, &g);
	int ok = q && g.decorated;
	if (q) {
		wl_shm_destroy(g.shm);
		wl_event_queue_destroy(q);
	}
	wl_display_disconnect(d);
	return ok;
}

static void on_release(void *data, struct wl_buffer *b) { ((sheet *)data)->busy = 0; }
static const struct wl_buffer_listener buffer_listener = {on_release};

// cut_sheet makes a sheet w by h large, if its memory is enough for that.
static void cut_sheet(globals *g, sheet *s, int w, int h) {
	if (s->buffer) wl_buffer_destroy(s->buffer);
	s->buffer = wl_shm_pool_create_buffer(s->pool, 0, w, h, w * 4, g->rgb ? WL_SHM_FORMAT_XBGR8888 : WL_SHM_FORMAT_XRGB8888);
	wl_buffer_add_listener(s->buffer, &buffer_listener, s);
}

static sheet *new_sheet(globals *g, size_t size) {
	int fd = memfd_create("window", MFD_CLOEXEC);
	if (fd < 0) return NULL;
	void *p = MAP_FAILED;
	if (!ftruncate(fd, size)) p = mmap(NULL, size, PROT_READ | PROT_WRITE, MAP_SHARED, fd, 0);
	if (p == MAP_FAILED) {
		close(fd);
		return NULL;
	}
	sheet *s = calloc(1, sizeof *s);
	s->pool = wl_shm_create_pool(g->shm, fd, size);
	s->pixels = p;
	s->size = size;
	close(fd);
	return s;
}

static void free_sheet(sheet *s) {
	wl_buffer_destroy(s->buffer);
	wl_shm_pool_destroy(s->pool);
	munmap(s->pixels, s->size);
	free(s);
}
*/
import "C"

import (
	"errors"
	"image"
	"os"
	"sync"
	"unsafe"

	"gioui.org/app"
	"gioui.org/op"
)

// Available reports if a window can do without a graphics card. Otherwise Gio
// draws it: in X11, where the system leaves title bars to the program, as GNOME
// does, and if TEQUILA_GPU is set. WAYLAND_SOCKET can only be connected to once.
func Available() bool {
	return os.Getenv("TEQUILA_GPU") == "" && os.Getenv("WAYLAND_SOCKET") == "" && C.probe() != 0
}

// Window shows what a Painter draws.
type Window struct {
	mu      sync.Mutex
	painter Painter
	display *C.struct_wl_display
	surface *C.struct_wl_surface
	queue   *C.struct_wl_event_queue
	globals *C.globals
	sheets  []*sheet
}

// sheet is memory that the system shows.
type sheet struct {
	memory *C.sheet
	canvas Canvas
	old    []image.Rectangle // what changed since it was drawn
}

// Attach begins to draw in the window of e.
func (w *Window) Attach(e app.ViewEvent) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	v, ok := e.(app.WaylandViewEvent)
	if !ok {
		return errors.New("the window is not a Wayland window")
	}
	if v.Surface == nil { // closed, and nothing of the system may be used any more
		w.display, w.surface, w.queue, w.globals, w.sheets = nil, nil, nil, nil, nil
		return nil
	}
	g := (*C.globals)(C.calloc(1, C.sizeof_globals))
	d := (*C.struct_wl_display)(v.Display)
	q := C.find_globals(d, g)
	if q == nil {
		C.free(unsafe.Pointer(g))
		return errors.New("the system does not take pictures from memory")
	}
	C.wake(d)
	w.display, w.surface, w.queue, w.globals = d, (*C.struct_wl_surface)(v.Surface), q, g
	return nil
}

// Close ends drawing. It has to come before the window closes, as Gio only
// tells of that when the connection to the system is gone.
func (w *Window) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.queue == nil {
		return
	}
	w.drop(true)
	C.wl_shm_destroy(w.globals.shm)
	C.wl_event_queue_destroy(w.queue)
	C.free(unsafe.Pointer(w.globals))
	w.display, w.surface, w.queue, w.globals = nil, nil, nil, nil
}

// drop frees sheets that the system has read, or all of them.
func (w *Window) drop(all bool) {
	kept := w.sheets[:0]
	for _, s := range w.sheets {
		if s.memory.busy != 0 && !all {
			kept = append(kept, s)
			continue
		}
		C.free_sheet(s.memory)
	}
	clear(w.sheets[len(kept):])
	w.sheets = kept
}

// Rest frees what a window that stays as it is does not need.
func (w *Window) Rest() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.queue == nil {
		return
	}
	C.wl_display_dispatch_queue_pending(w.display, w.queue)
	w.drop(false)
	w.painter.Forget()
}

// Frame draws operations and shows them. perDp is how many pixels a unit of
// Gio has.
func (w *Window) Frame(o *op.Ops, size image.Point, perDp float32) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.queue == nil || size.X <= 0 || size.Y <= 0 {
		return nil
	}
	C.wl_display_dispatch_queue_pending(w.display, w.queue)
	areas := w.painter.Frame(o, size)
	if len(areas) > 0 {
		if err := w.show(areas, size, int(perDp)); err != nil {
			return err
		}
	}
	// Gio waits for this to draw the next frame, even if nothing changed.
	C.wl_surface_commit(w.surface)
	return nil
}

func (w *Window) show(areas []image.Rectangle, size image.Point, scales int) error {
	window := image.Rectangle{Max: size}
	bytes := size.X * size.Y * 4
	var s, last, other *sheet
	for _, v := range w.sheets {
		switch {
		case v.canvas.Rect == window:
			if len(v.old) == 0 {
				last = v
			}
			if v.memory.busy == 0 && (s == nil || len(v.old) == 0) {
				s = v
			}
		case v.memory.busy == 0 && int(v.memory.size) >= bytes:
			other = v
		}
	}
	if s == nil {
		if s = other; s == nil {
			w.drop(false) // too small by now
			// Memory is only taken once it is drawn on, so this leaves room for a
			// window that grows.
			c := C.new_sheet(w.globals, C.size_t(bytes+bytes/2))
			if c == nil {
				return errors.New("no memory for the window")
			}
			s = &sheet{memory: c}
			w.sheets = append(w.sheets, s)
		}
		C.cut_sheet(w.globals, s.memory, C.int(size.X), C.int(size.Y))
		s.old = []image.Rectangle{window}
		s.canvas = Canvas{
			Pix: unsafe.Slice((*byte)(s.memory.pixels), bytes), Stride: size.X * 4, Rect: window, Swap: w.globals.rgb == 0,
		}
	}
	// What an older sheet lacks is in the last one, other than what is new.
	if last == nil {
		areas = []image.Rectangle{window}
	} else if s != last {
		for _, r := range s.old {
			r = r.Intersect(window)
			for y := r.Min.Y; y < r.Max.Y; y++ {
				copy(s.canvas.row(y, r.Min.X, r.Max.X), last.canvas.row(y, r.Min.X, r.Max.X))
			}
		}
	}
	w.painter.Paint(&s.canvas, areas)
	for _, v := range w.sheets {
		if v != s {
			for _, r := range areas {
				v.old = join(v.old, r)
			}
		}
	}
	s.old, s.memory.busy = nil, 1
	C.wl_surface_attach(w.surface, s.memory.buffer, 0, 0)
	// Gio's version of the protocol wants these without the scale of the window,
	// which it does not tell. It is a whole number and not above scales.
	for _, r := range areas {
		for k := 1; k <= max(scales, 1); k++ {
			C.wl_surface_damage(w.surface, C.int32_t(r.Min.X/k), C.int32_t(r.Min.Y/k), C.int32_t((r.Dx()+k-1)/k+1), C.int32_t((r.Dy()+k-1)/k+1))
		}
	}
	return nil
}
