package ui

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	"gioui.org/op/paint"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/froyln/tequila-launcher/internal/web"
)

const (
	iconPixels   = 96
	maxIcons     = 96 // about 3.5 MB of pixels
	maxIconBytes = 2 << 20
	maxIconSide  = 2048
)

// iconCache loads project icons while they are visible and keeps the most
// recently used ones.
type iconCache struct {
	app     *App
	icons   map[string]*cachedIcon
	frame   int
	loading int
}

type cachedIcon struct {
	img   paint.ImageOp
	ready bool
	used  int // last frame that drew it
}

func (c *iconCache) nextFrame() { c.frame++ }

// get returns the icon at url, or false while it is not available.
func (c *iconCache) get(url string) (paint.ImageOp, bool) {
	if url == "" {
		return paint.ImageOp{}, false
	}
	if ic := c.icons[url]; ic != nil {
		ic.used = c.frame
		return ic.img, ic.ready
	}
	if c.loading >= 6 {
		return paint.ImageOp{}, false // asked again when a load finishes
	}
	if c.icons == nil {
		c.icons = map[string]*cachedIcon{}
	}
	for len(c.icons) >= maxIcons {
		c.evict()
	}
	ic := &cachedIcon{used: c.frame}
	c.icons[url] = ic
	c.loading++
	c.app.async(func() func() {
		img, err := fetchIcon(url)
		return func() {
			c.loading--
			if err != nil { // the placeholder stays

				return
			}
			ic.img, ic.ready = paint.NewImageOp(img), true
		}
	})
	return paint.ImageOp{}, false
}

func (c *iconCache) evict() {
	var oldest string
	for url, ic := range c.icons {
		if oldest == "" || ic.used < c.icons[oldest].used {
			oldest = url
		}
	}
	delete(c.icons, oldest)
}

func fetchIcon(url string) (image.Image, error) {
	data, err := web.Get(context.Background(), url, maxIconBytes)
	if err != nil {
		return nil, err
	}
	// Check the size first: a small file can claim to be an enormous picture.
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxIconSide || cfg.Height > maxIconSide {
		return nil, errors.New("icon has an unreasonable size")
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	dst := image.NewRGBA(image.Rect(0, 0, iconPixels, iconPixels))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	return dst, nil
}
