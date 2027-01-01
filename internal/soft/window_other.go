//go:build !linux && !windows

// Package soft draws the window without a graphics card, in Linux and Windows.
package soft

import (
	"errors"
	"image"

	"gioui.org/app"
	"gioui.org/op"
)

// Available is false where Gio draws the window.
func Available() (ok, bare bool) { return false, false }

// Window does nothing here.
type Window struct{}

func (*Window) Attach(app.ViewEvent) error                { return errors.ErrUnsupported }
func (*Window) Close()                                    {}
func (*Window) Rest()                                     {}
func (*Window) Frame(*op.Ops, image.Point, float32) error { return nil }
