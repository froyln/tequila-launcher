// Command tequila-launcher is a lightweight Minecraft launcher.
package main

import (
	"fmt"
	"os"

	"gioui.org/app"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/ui"
)

func main() {
	go func() {
		dir, err := core.DefaultDir()
		if err == nil {
			err = ui.Run(dir)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "tequila-launcher:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}()
	app.Main() // some systems require the main goroutine for windows
}
