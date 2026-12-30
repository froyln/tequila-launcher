package ui

import (
	"errors"
	"image"
	"testing"
)

func TestPictureRetry(t *testing.T) {
	s := newScreen(t, 1)
	c, loads := &s.app.web, 0
	get := func() *picture {
		p := c.get("x", false, func() (image.Image, error) {
			if loads++; loads == 1 {
				return nil, errors.New("no network")
			}
			return image.NewRGBA(image.Rect(0, 0, 1, 1)), nil
		})
		s.app.work.Wait()
		s.frame()
		return p
	}
	get()
	c.forget(false) // still on screen
	if get(); loads != 1 || !c.bad("x") {
		t.Fatalf("asked %d times in a row", loads)
	}
	s.frame()
	s.frame()
	c.forget(false)
	get()
	if get() == nil || loads != 2 {
		t.Errorf("no picture after %d tries", loads)
	}
}
