// Command theme-index checks a folder of themes and prints the index.json that
// the launcher reads to list them. The repository of the themes uses it.
package main

import (
	"fmt"
	"os"

	"github.com/froyln/tequila-launcher/internal/themes"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: theme-index <folder of themes>")
		os.Exit(2)
	}
	data, err := themes.Index(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Stdout.Write(data)
}
