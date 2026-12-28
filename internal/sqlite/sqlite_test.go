package sqlite

import (
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestColumns(t *testing.T) {
	got := columns(`CREATE TABLE "a (b" (id INTEGER NOT NULL CHECK (id = 0), -- one, (two
		"x, y" TEXT DEFAULT ',)', /* no, */ [c d] JSONB, ` + "`e`" + ` NUMERIC(10, 2), late INT, PRIMARY KEY (id, late), CHECK (id IN (0, 1)))`)
	if want := []string{"id", "x, y", "c d", "e", "late"}; !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

// TestRows reads a database made by SQLite. Its latest changes are only in the
// log.
func TestRows(t *testing.T) {
	d, err := Open("testdata/some.db")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	rows, err := d.Rows("odd one")
	if err != nil || len(rows) != 291 {
		t.Fatalf("%d rows, %v", len(rows), err)
	}
	if r := rows[10]; r["a, b"] != "new" || r.Int("c d") != 5 || r["e"] != nil || r.Int("late") != 5 {
		t.Errorf("a changed row is %v", r)
	}
	if _, there := rows[0]["late"]; there {
		t.Error("a row from before the column was added has it")
	}
	last := rows[290]
	if data, _ := last["e"].([]byte); last.Text("a, b") != strings.Repeat("ü", 3000) || last["c d"] != -2.5 || len(data) != 2048 || data[2047] != 255 || last.Int("late") != -70000 {
		t.Errorf("a long row is wrong")
	}
	rows, err = d.Rows("other")
	var numbers []int64
	for _, r := range rows {
		numbers = append(numbers, r.Int("x"))
	}
	if want := []int64{0, 1, -1, 127, -129, 40000, -9000000, 1 << 33, -1 << 47, 1 << 62}; err != nil || !slices.Equal(numbers, want) {
		t.Errorf("numbers %v, %v", numbers, err)
	}
	if _, err := d.Rows("missing"); !errors.Is(err, ErrNoTable) {
		t.Error(err)
	}
}

// TestLog checks that a log counts only as far as it is complete.
func TestLog(t *testing.T) {
	db, _ := os.ReadFile("testdata/some.db")
	log, err := os.ReadFile("testdata/some.db-wal")
	if err != nil {
		t.Fatal(err)
	}
	for name, log := range map[string][]byte{"cut": log[:len(log)-1], "none": nil, "other": append([]byte{1}, log[1:]...)} {
		file := filepath.Join(t.TempDir(), "x.db")
		if err := errors.Join(os.WriteFile(file, db, 0o600), os.WriteFile(file+"-wal", log, 0o600)); err != nil {
			t.Fatal(err)
		}
		d, err := Open(file)
		if err != nil {
			t.Fatal(name, err)
		}
		if rows, err := d.Rows("odd one"); err != nil || len(rows) != 300 {
			t.Errorf("%s: %d rows, %v", name, len(rows), err)
		}
		d.Close()
	}
}

// TestDamage checks that a broken file cannot do more than give an error.
func TestDamage(t *testing.T) {
	db, err := os.ReadFile("testdata/some.db")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "x.db")
	r := rand.New(rand.NewPCG(1, 2))
	for range 5000 {
		bad := slices.Clone(db)
		for range 1 + r.IntN(8) {
			at := r.IntN(len(bad))
			if r.IntN(2) == 0 { // the start of a page matters most
				at = at/512*512 + r.IntN(16)
			}
			bad[at] = byte(r.Uint32())
		}
		if err := os.WriteFile(file, bad[:len(bad)-r.IntN(2)*r.IntN(len(bad))], 0o600); err != nil {
			t.Fatal(err)
		}
		d, err := Open(file)
		if err != nil {
			continue
		}
		d.Rows("odd one")
		d.Rows("other")
		d.Close()
	}
}
