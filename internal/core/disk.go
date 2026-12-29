package core

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/froyln/tequila-launcher/internal/lang"
)

// Room fails if the disk of a folder, which may not exist yet, cannot hold so
// many more bytes. If the disk does not tell, there is no error.
func Room(folder string, need int64) error {
	for {
		if _, err := os.Stat(folder); err == nil || filepath.Dir(folder) == folder {
			break
		}
		folder = filepath.Dir(folder)
	}
	if free := FreeBytes(folder); free >= 0 && need > free {
		return fmt.Errorf(lang.T("the disk is too full. This needs %.1f GB, and %.1f GB are free"), float64(need)/1e9, float64(free)/1e9)
	}
	return nil
}
