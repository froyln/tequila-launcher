// Command tequila-launcher is a lightweight Minecraft launcher.
package main

import (
	"fmt"
	"os"

	"gioui.org/app"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/ui"
	"github.com/froyln/tequila-launcher/internal/web"
)

func main() {
	// An update asks the new program this, to see that it starts here.
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println(web.Version)
		return
	}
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
