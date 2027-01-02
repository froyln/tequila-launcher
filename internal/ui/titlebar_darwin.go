package ui

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit

#import <AppKit/AppKit.h>

static void darken(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		if (@available(macOS 10.14, *)) {
			[NSApplication sharedApplication].appearance = [NSAppearance appearanceNamed:NSAppearanceNameDarkAqua];
		}
	});
}
*/
import "C"

// The title bar is dark like what is below it, also when the system is light.
// This happens as soon as Gio has the program running.
func init() { C.darken() }
