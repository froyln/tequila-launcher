// Package sqlite reads tables from SQLite databases. It cannot search or
// write, takes no locks, and leaves the files as they are. That is enough for
// small tables of other programs, at a fraction of the size of SQLite itself.
//
// The format is described at https://www.sqlite.org/fileformat2.html.
package sqlite

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"

	"github.com/froyln/tequila-launcher/internal/lang"
)

var errBroken error = lang.Error("the database is damaged, or was changed while it was read")

// DB is an open database.
type DB struct {
	f        *os.File
	page     int // size of one
	usable   int // the part of a page that has data
	count    uint32
	newer    map[uint32][]byte // pages from the log that are not in the file yet
	overflow int               // bytes that rows may still take, against circles
}

// maxLog and maxRows keep a damaged file from using up the memory.
const (
	maxLog  = 256 << 20
	maxRows = 64 << 20
)

// Open opens a database together with its log, where a program that is running
// or has crashed leaves its latest changes.
func Open(name string) (*DB, error) {
	newer, page, count, err := readLog(name + "-wal")
	if err != nil {
		return nil, err
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	d := &DB{f: f, newer: newer}
	head := make([]byte, 100)
	if _, err = f.ReadAt(head, 0); err == nil {
		if first := newer[1]; first != nil {
			head = first
		}
		d.page, d.count = int(binary.BigEndian.Uint16(head[16:])), binary.BigEndian.Uint32(head[28:])
		if d.page == 1 {
			d.page = 1 << 16
		}
		if count > 0 {
			d.count = count
		}
		d.usable = d.page - int(head[20])
		switch encoding := binary.BigEndian.Uint32(head[56:]); {
		case string(head[:16]) != "SQLite format 3\x00", d.page < 512, d.page&(d.page-1) != 0, d.usable < 480, newer != nil && page != d.page:
			err = errBroken
		case encoding > 1:
			err = errors.New("the database does not use UTF-8")
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return d, nil
}

// Close closes the file.
func (d *DB) Close() error { return d.f.Close() }

// readLog returns the pages of all finished changes in a log, and how many
// pages the database has after them.
func readLog(name string) (pages map[uint32][]byte, size int, count uint32, err error) {
	info, err := os.Stat(name)
	if errors.Is(err, os.ErrNotExist) || err == nil && info.Size() < 32 {
		return nil, 0, 0, nil
	}
	if err != nil {
		return nil, 0, 0, err
	}
	if info.Size() > maxLog {
		return nil, 0, 0, errors.New("the log of the database is too large")
	}
	data, err := os.ReadFile(name)
	if err != nil {
		return nil, 0, 0, err
	}
	if len(data) < 32 {
		return nil, 0, 0, nil
	}
	var order binary.ByteOrder = binary.LittleEndian
	switch binary.BigEndian.Uint32(data) {
	case 0x377f0682:
	case 0x377f0683:
		order = binary.BigEndian
	default:
		return nil, 0, 0, nil // SQLite ignores such a log, too
	}
	size = int(binary.BigEndian.Uint32(data[8:]))
	if size < 512 || size > 1<<16 || size&(size-1) != 0 {
		return nil, 0, 0, nil
	}
	var a, b uint32
	sum := func(data []byte) {
		for ; len(data) >= 8; data = data[8:] {
			a += order.Uint32(data) + b
			b += order.Uint32(data[4:]) + a
		}
	}
	matches := func(at []byte) bool { return a == binary.BigEndian.Uint32(at) && b == binary.BigEndian.Uint32(at[4:]) }
	head := data[:32]
	if sum(head[:24]); !matches(head[24:]) {
		return nil, 0, 0, nil
	}
	pages, waiting := map[uint32][]byte{}, map[uint32][]byte{}
	// Behind the end there can be frames of an earlier log.
	for data = data[32:]; len(data) >= 24+size; data = data[24+size:] {
		frame, body := data[:24], data[24:24+size]
		if string(frame[8:16]) != string(head[16:24]) {
			break
		}
		sum(frame[:8])
		if sum(body); !matches(frame[16:]) {
			break
		}
		waiting[binary.BigEndian.Uint32(frame)] = body
		if n := binary.BigEndian.Uint32(frame[4:]); n > 0 { // the change is complete
			count = n
			for at, body := range waiting {
				pages[at] = body
			}
			clear(waiting)
		}
	}
	if count == 0 {
		return nil, 0, 0, nil
	}
	return pages, size, count, nil
}

func (d *DB) read(n uint32) ([]byte, error) {
	if n == 0 || n > d.count && d.count > 0 {
		return nil, errBroken
	}
	if p := d.newer[n]; p != nil {
		return p, nil
	}
	p := make([]byte, d.page)
	if _, err := d.f.ReadAt(p, int64(n-1)*int64(d.page)); err != nil {
		if errors.Is(err, io.EOF) {
			err = errBroken
		}
		return nil, err
	}
	return p, nil
}

// Row has the values of a row by the names of their columns: nil, int64,
// float64, string or []byte. Columns that were added later can be missing, and
// one that is an INTEGER PRIMARY KEY is always nil. SQLite keeps 5.0 as 5.
type Row map[string]any

// Text returns a text, or an empty one if there is none.
func (r Row) Text(column string) string { s, _ := r[column].(string); return s }

// Int returns a whole number, or 0 if there is none.
func (r Row) Int(column string) int64 { n, _ := r[column].(int64); return n }

// ErrNoTable means that the database has no table of that name.
var ErrNoTable = errors.New("there is no such table")

// Rows returns all rows of a table.
func (d *DB) Rows(table string) ([]Row, error) {
	tables, err := d.rows(1, []string{"type", "name", "tbl_name", "rootpage", "sql"})
	if err != nil {
		return nil, err
	}
	for _, t := range tables {
		if t.Text("type") == "table" && t.Text("name") == table {
			root := t.Int("rootpage")
			if root < 1 || root > math.MaxUint32 {
				return nil, errBroken
			}
			return d.rows(uint32(root), columns(t.Text("sql")))
		}
	}
	return nil, fmt.Errorf("%w: %s", ErrNoTable, table)
}

func (d *DB) rows(root uint32, names []string) ([]Row, error) {
	var list []Row
	d.overflow = maxRows
	seen := map[uint32]bool{}
	var visit func(n uint32) error
	visit = func(n uint32) error {
		if seen[n] {
			return errBroken
		}
		seen[n] = true
		p, err := d.read(n)
		if err != nil {
			return err
		}
		head := 0
		if n == 1 {
			head = 100 // behind the header of the file
		}
		kind, cells := p[head], int(binary.BigEndian.Uint16(p[head+3:]))
		start := head + 8
		if kind == 5 {
			start += 4
		}
		if kind != 5 && kind != 13 || start+2*cells > d.usable {
			return errBroken
		}
		for i := range cells {
			at := int(binary.BigEndian.Uint16(p[start+2*i:]))
			if at < start || at+4 > d.usable {
				return errBroken
			}
			if kind == 5 { // it only leads to others
				if err := visit(binary.BigEndian.Uint32(p[at:])); err != nil {
					return err
				}
				continue
			}
			record, err := d.record(p[at:d.usable])
			if err != nil {
				return err
			}
			values, err := decode(record)
			if err != nil {
				return err
			}
			row := Row{}
			for i, v := range values {
				if i < len(names) {
					row[names[i]] = v
				}
			}
			list = append(list, row)
		}
		if kind == 5 {
			return visit(binary.BigEndian.Uint32(p[head+8:]))
		}
		return nil
	}
	return list, visit(root)
}

// record collects the bytes of a row, which go on in other pages if there are
// many.
func (d *DB) record(cell []byte) ([]byte, error) {
	size, n := varint(cell)
	_, m := varint(cell[n:]) // the number of the row
	cell = cell[n+m:]
	if n == 0 || m == 0 || size > uint64(d.overflow) {
		return nil, errBroken
	}
	d.overflow -= int(size)
	total, here := int(size), int(size)
	if most := d.usable - 35; total > most {
		least := (d.usable-12)*32/255 - 23
		here = least + (total-least)%(d.usable-4)
		if here > most {
			here = least
		}
	}
	if here > len(cell) || total > here && here+4 > len(cell) {
		return nil, errBroken
	}
	if total == here {
		return cell[:here], nil
	}
	record := append(make([]byte, 0, total), cell[:here]...)
	for next := binary.BigEndian.Uint32(cell[here:]); len(record) < total; {
		p, err := d.read(next)
		if err != nil {
			return nil, err
		}
		record = append(record, p[4:4+min(total-len(record), d.usable-4)]...)
		next = binary.BigEndian.Uint32(p)
	}
	return record, nil
}

// varint reads a number of 1 to 9 bytes. The length is 0 if it is cut short.
func varint(b []byte) (v uint64, length int) {
	for i := range min(len(b), 9) {
		if i == 8 {
			return v<<8 | uint64(b[i]), 9
		}
		v = v<<7 | uint64(b[i]&0x7f)
		if b[i] < 0x80 {
			return v, i + 1
		}
	}
	return 0, 0
}

func decode(record []byte) ([]any, error) {
	size, n := varint(record)
	if n == 0 || size < uint64(n) || size > uint64(len(record)) {
		return nil, errBroken
	}
	kinds, body := record[n:size], record[size:]
	var values []any
	for len(kinds) > 0 {
		kind, n := varint(kinds)
		if n == 0 {
			return nil, errBroken
		}
		kinds = kinds[n:]
		var length uint64
		switch {
		case kind <= 4:
			length = kind
		case kind == 5:
			length = 6
		case kind == 6, kind == 7:
			length = 8
		case kind >= 12:
			length = (kind - 12) / 2
		}
		if length > uint64(len(body)) {
			return nil, errBroken
		}
		data := body[:length]
		body = body[length:]
		switch {
		case kind == 0, kind == 10, kind == 11:
			values = append(values, nil)
		case kind == 7:
			values = append(values, math.Float64frombits(binary.BigEndian.Uint64(data)))
		case kind == 8, kind == 9:
			values = append(values, int64(kind-8))
		case kind < 7:
			v := int64(int8(data[0]))
			for _, b := range data[1:] {
				v = v<<8 | int64(b)
			}
			values = append(values, v)
		case kind%2 == 0:
			values = append(values, data)
		default:
			values = append(values, string(data))
		}
	}
	return values, nil
}

// columns finds the names of the columns in the command that made a table.
func columns(sql string) []string {
	var names []string
	var part strings.Builder // of one column, without what is in parentheses
	depth := 0
	end := func() {
		def := strings.TrimSpace(part.String())
		part.Reset()
		if def == "" {
			return
		}
		if closing := strings.IndexByte("\"`'[", def[0]); closing >= 0 {
			name, _, _ := strings.Cut(def[1:], "\"`']"[closing:closing+1])
			names = append(names, name)
			return
		}
		name := strings.Fields(def)[0]
		switch strings.ToUpper(name) {
		case "PRIMARY", "UNIQUE", "CHECK", "FOREIGN", "CONSTRAINT":
		default:
			names = append(names, name)
		}
	}
	for i := 0; i < len(sql); i++ {
		rest := sql[i:]
		skip := func(until string, from int) string { // up to and with the end
			if n := strings.Index(rest[from:], until); n >= 0 {
				return rest[:from+n+len(until)]
			}
			return rest
		}
		var whole string // something in which signs have no meaning
		switch c := sql[i]; {
		case strings.HasPrefix(rest, "--"):
			i += len(skip("\n", 0)) - 1
			part.WriteByte(' ')
			continue
		case strings.HasPrefix(rest, "/*"):
			i += len(skip("*/", 2)) - 1
			part.WriteByte(' ')
			continue
		case c == '\'' || c == '"' || c == '`':
			whole = skip(string(c), 1)
		case c == '[':
			whole = skip("]", 1)
		case c == '(':
			if depth++; depth == 1 {
				part.Reset()
			} else {
				part.WriteByte(' ')
			}
			continue
		case c == ')':
			if depth--; depth == 0 {
				end()
				return names
			}
			continue
		case c == ',' && depth == 1:
			end()
			continue
		default:
			whole = rest[:1]
		}
		if depth <= 1 {
			part.WriteString(whole)
		}
		i += len(whole) - 1
	}
	return names
}
