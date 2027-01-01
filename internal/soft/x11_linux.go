package soft

/*
#cgo pkg-config: x11
#cgo LDFLAGS: -ldl
#include <dlfcn.h>
#include <stdlib.h>
#include <sys/ipc.h>
#include <sys/shm.h>
#include <X11/Xlib.h>
#include <X11/Xutil.h>

// What is needed of the libraries Xext and Xrandr. They are only loaded if they
// are there, so that building and running do not depend on them.

typedef struct {
	unsigned long seg;
	int id;
	char *pixels;
	Bool read_only;
} shm_info;

typedef struct {
	unsigned long id;
	unsigned int width, height;
	unsigned long clock;
	unsigned int h_start, h_end, h_total, h_skew, v_start, v_end, v_total;
	char *name;
	unsigned int name_length;
	unsigned long flags;
} rr_mode;

typedef struct {
	Time at, config_at;
	int crtcs;
	unsigned long *crtc;
	int outputs;
	unsigned long *output;
	int modes;
	rr_mode *mode;
} rr_screen;

typedef struct {
	Time at;
	int x, y;
	unsigned int width, height;
	unsigned long mode;
} rr_crtc;

static Bool (*shm_query)(Display *);
static Bool (*shm_attach)(Display *, shm_info *);
static Bool (*shm_detach)(Display *, shm_info *);
static Bool (*shm_put)(Display *, Drawable, GC, XImage *, int, int, int, int, unsigned, unsigned, Bool);
static XImage *(*shm_image)(Display *, Visual *, unsigned, int, char *, shm_info *, unsigned, unsigned);

typedef struct {
	Display *d;
	Window w;
	GC gc;
	Visual *visual;
	int depth;
	int shared; // the system can read our memory
	double rate;
	XImage *image;
	shm_info shm;
	size_t size;
	int lost; // of areas
	XRectangle area[16];
} x11;

static Display *ours;
static int failed;
static int (*others)(Display *, XErrorEvent *);

// on_error keeps an error of ours, such as that the window is gone, from ending
// the program, which is what Xlib does.
static int on_error(Display *d, XErrorEvent *e) {
	if (d != ours) return others(d, e);
	failed = 1;
	return 0;
}

// usable reports if pixels have the order that Painter draws, with blue or red first.
static int usable(Display *d, Visual *v, int depth, int *blue_first) {
	*blue_first = v->red_mask == 0xff0000 && v->blue_mask == 0xff;
	int red_first = v->blue_mask == 0xff0000 && v->red_mask == 0xff;
	return v->class == TrueColor && (depth == 24 || depth == 32) && v->green_mask == 0xff00 &&
		(*blue_first || red_first) && ImageByteOrder(d) == LSBFirst;
}

static int probe_x11(void) {
	Display *d = XOpenDisplay(NULL);
	if (!d) return 0;
	int s = DefaultScreen(d), blue;
	int ok = usable(d, DefaultVisual(d, s), DefaultDepth(d, s), &blue);
	XCloseDisplay(d);
	return ok;
}

// rate_of finds how many frames the quickest screen shows in a second.
static double rate_of(Display *d) {
	void *lib = dlopen("libXrandr.so.2", RTLD_LAZY);
	if (!lib) return 0;
	Bool (*query)(Display *, int *, int *) = dlsym(lib, "XRRQueryExtension");
	rr_screen *(*screen)(Display *, Window) = dlsym(lib, "XRRGetScreenResourcesCurrent");
	void (*free_screen)(rr_screen *) = dlsym(lib, "XRRFreeScreenResources");
	rr_crtc *(*crtc)(Display *, rr_screen *, unsigned long) = dlsym(lib, "XRRGetCrtcInfo");
	void (*free_crtc)(rr_crtc *) = dlsym(lib, "XRRFreeCrtcInfo");
	int event, error;
	double best = 0;
	if (query && screen && free_screen && crtc && free_crtc && query(d, &event, &error)) {
		rr_screen *s = screen(d, DefaultRootWindow(d));
		for (int i = 0; s && i < s->crtcs; i++) {
			rr_crtc *c = crtc(d, s, s->crtc[i]);
			for (int k = 0; c && k < s->modes; k++) {
				rr_mode *m = &s->mode[k];
				if (m->id == c->mode && m->h_total && m->v_total) {
					double rate = (double)m->clock / m->h_total / m->v_total;
					if (rate > best) best = rate;
				}
			}
			if (c) free_crtc(c);
		}
		if (s) free_screen(s);
	}
	// The library stays, as it has told Xlib to call it when the display closes.
	return best;
}

static int load_shm(Display *d) {
	void *lib = dlopen("libXext.so.6", RTLD_LAZY);
	if (!lib) return 0;
	shm_query = dlsym(lib, "XShmQueryExtension");
	shm_attach = dlsym(lib, "XShmAttach");
	shm_detach = dlsym(lib, "XShmDetach");
	shm_put = dlsym(lib, "XShmPutImage");
	shm_image = dlsym(lib, "XShmCreateImage");
	return shm_query && shm_attach && shm_detach && shm_put && shm_image && shm_query(d);
}

// open_x11 uses a connection of its own. Gio reads the events of the other, and
// closes it before we hear of it.
static x11 *open_x11(Display *gio, Window win, int *blue_first) {
	Display *d = XOpenDisplay(DisplayString(gio));
	if (!d) return NULL;
	XSync(gio, False); // the window has to be there
	ours = d;
	others = XSetErrorHandler(on_error);
	XWindowAttributes a;
	if (!XGetWindowAttributes(d, win, &a) || !usable(d, a.visual, a.depth, blue_first)) {
		XCloseDisplay(d);
		return NULL;
	}
	x11 *x = calloc(1, sizeof *x);
	x->d = d;
	x->w = win;
	x->visual = a.visual;
	x->depth = a.depth;
	x->gc = XCreateGC(d, win, 0, NULL);
	x->shared = load_shm(d);
	x->rate = rate_of(d);
	XSelectInput(d, win, ExposureMask);
	return x;
}

static void drop_image(x11 *x) {
	if (!x->image) return;
	if (x->shared) {
		shm_detach(x->d, &x->shm);
		XSync(x->d, False);
		shmdt(x->shm.pixels);
	} else {
		free(x->image->data);
	}
	x->image->data = NULL;
	XDestroyImage(x->image);
	x->image = NULL;
}

static void close_x11(x11 *x) {
	drop_image(x);
	XFreeGC(x->d, x->gc);
	XCloseDisplay(x->d);
	free(x);
}

// share has the system read memory of ours. It cannot if it is another computer.
static int share(x11 *x, size_t size) {
	x->shm.id = shmget(IPC_PRIVATE, size, IPC_CREAT | 0600);
	if (x->shm.id < 0) return 0;
	x->shm.read_only = True;
	x->shm.pixels = shmat(x->shm.id, NULL, 0);
	int ok = x->shm.pixels != (char *)-1;
	if (ok) {
		failed = 0;
		ok = shm_attach(x->d, &x->shm);
		XSync(x->d, False);
		if (!ok || failed) {
			shmdt(x->shm.pixels);
			ok = 0;
		}
	}
	shmctl(x->shm.id, IPC_RMID, NULL); // once neither uses it
	return ok;
}

// fit makes an image w by h large. Memory is only taken once it is drawn on, so
// there is room for a window that grows.
static int fit(x11 *x, int w, int h) {
	size_t need = (size_t)w * h * 4;
	if (x->image && x->size >= need) {
		x->image->width = w;
		x->image->height = h;
		x->image->bytes_per_line = w * 4;
		return 1;
	}
	drop_image(x);
	x->size = need + need / 2;
	if (x->shared && !share(x, x->size)) x->shared = 0;
	if (x->shared) {
		x->image = shm_image(x->d, x->visual, x->depth, ZPixmap, x->shm.pixels, &x->shm, w, h);
	} else {
		char *p = malloc(x->size);
		if (p) x->image = XCreateImage(x->d, x->visual, x->depth, ZPixmap, 0, p, w, h, 32, w * 4);
	}
	return x->image != NULL;
}

static void put(x11 *x, int l, int t, int w, int h) {
	if (x->shared) shm_put(x->d, x->w, x->gc, x->image, l, t, l, t, w, h, False);
	else XPutImage(x->d, x->w, x->gc, x->image, l, t, l, t, w, h);
}

// sync waits until the system has read the last frame, and notes what it lost since.
static void sync_x11(x11 *x) {
	XSync(x->d, False);
	x->lost = 0;
	while (XPending(x->d)) {
		XEvent e;
		XNextEvent(x->d, &e);
		if (e.type != Expose) continue;
		XRectangle r = {e.xexpose.x, e.xexpose.y, e.xexpose.width, e.xexpose.height};
		if (x->lost == 16) {
			x->area[0] = (XRectangle){0, 0, 32767, 32767};
			x->lost = 1;
		}
		x->area[x->lost++] = r;
	}
}
*/
import "C"

import (
	"errors"
	"image"
	"unsafe"

	"gioui.org/app"
)

func usableX11() bool { return C.probe_x11() != 0 }

// x11 is a window with one sheet, which the system copies.
type x11 struct {
	memory *C.x11
	canvas Canvas
	pace   pace
}

func openX11(e app.X11ViewEvent) (surface, error) {
	var blueFirst C.int
	x := C.open_x11((*C.Display)(e.Display), C.Window(e.Window), &blueFirst)
	if x == nil {
		return nil, errors.New("the system does not take pictures from memory")
	}
	return &x11{memory: x, canvas: Canvas{Swap: blueFirst != 0}}, nil
}

func (x *x11) begin() []image.Rectangle {
	C.sync_x11(x.memory)
	lost := make([]image.Rectangle, x.memory.lost)
	for i := range lost {
		r := x.memory.area[i]
		lost[i] = image.Rect(int(r.x), int(r.y), int(r.x)+int(r.width), int(r.y)+int(r.height))
	}
	return lost
}

func (x *x11) show(p *Painter, areas []image.Rectangle, size image.Point, _ float32) error {
	if window := (image.Rectangle{Max: size}); x.canvas.Rect != window {
		if C.fit(x.memory, C.int(size.X), C.int(size.Y)) == 0 {
			return errors.New("no memory for the window")
		}
		x.canvas.Rect, x.canvas.Stride = window, size.X*4
		x.canvas.Pix = unsafe.Slice((*byte)(unsafe.Pointer(x.memory.image.data)), size.X*size.Y*4)
		areas = []image.Rectangle{window}
	}
	p.Paint(&x.canvas, areas)
	for _, r := range areas {
		C.put(x.memory, C.int(r.Min.X), C.int(r.Min.Y), C.int(r.Dx()), C.int(r.Dy()))
	}
	return nil
}

func (x *x11) end() {
	C.XFlush(x.memory.d)
	x.pace.wait(float64(x.memory.rate))
}

func (x *x11) rest() {
	C.drop_image(x.memory)
	x.canvas.Rect = image.Rectangle{}
}

func (x *x11) close() { C.close_x11(x.memory) }
