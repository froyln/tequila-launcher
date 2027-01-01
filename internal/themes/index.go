package themes

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Index makes index.json for a store from its folder of themes, and fails when
// one of them would not work in the launcher. It is for the store's own checks.
func Index(folder string) ([]byte, error) {
	type entry struct {
		Theme json.RawMessage   `json:"theme"`
		Files map[string]string `json:"files"`
	}
	index := struct {
		Themes []entry `json:"themes"`
	}{Themes: []entry{}}
	folders, err := os.ReadDir(folder)
	if err != nil {
		return nil, err
	}
	for _, f := range folders {
		at := filepath.Join(folder, f.Name())
		text, err := readSome(filepath.Join(at, file), maxText)
		if err != nil {
			return nil, err
		}
		t, err := Parse(text)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Name(), err)
		}
		if t.ID != f.Name() {
			return nil, fmt.Errorf("%s: its id is %q, which has to be the name of the folder", f.Name(), t.ID)
		}
		if t.Author == "" {
			return nil, fmt.Errorf("%s: it has no author", f.Name())
		}
		e := entry{text, map[string]string{}}
		have, err := os.ReadDir(at)
		if err != nil {
			return nil, err
		}
		for _, h := range have {
			data := text
			if h.Name() != file {
				if t.Background == nil || h.Name() != t.Background.Picture || !h.Type().IsRegular() {
					return nil, fmt.Errorf("%s: %s is not part of the theme", f.Name(), h.Name())
				}
				if data, err = readSome(filepath.Join(at, h.Name()), maxPicture); err == nil {
					err = checkPicture(data)
				}
				if err != nil {
					return nil, fmt.Errorf("%s: %w", f.Name(), err)
				}
			}
			sum := sha256.Sum256(data)
			e.Files[h.Name()] = hex.EncodeToString(sum[:])
		}
		if t.Background != nil && e.Files[t.Background.Picture] == "" {
			return nil, fmt.Errorf("%s: %s is missing", f.Name(), t.Background.Picture)
		}
		index.Themes = append(index.Themes, e)
	}
	data, err := json.MarshalIndent(index, "", " ")
	return append(data, '\n'), err
}
