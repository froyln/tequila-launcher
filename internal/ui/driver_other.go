//go:build !linux

package ui

func oneDriver() (undo func()) { return func() {} }
