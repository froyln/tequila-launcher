// Package lang shows the launcher in other languages. The English text in the
// code is what translations are looked up by, and what is shown without one.
package lang

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"
)

// Languages are the codes and own names of what the launcher speaks.
var Languages = [][2]string{{"en", "English"}, {"es", "Español"}, {"pt", "Português"}, {"zh", "简体中文"}, {"ja", "日本語"}}

//go:embed *.json
var files embed.FS

type catalog struct {
	code  string
	texts map[string]string
}

var current atomic.Pointer[catalog]

// Use changes the language. An unknown one is English.
func Use(code string) {
	c := &catalog{code: "en"}
	if code != "en" {
		if data, err := files.ReadFile(code + ".json"); err == nil && json.Unmarshal(data, &c.texts) == nil {
			c.code = code
		}
	}
	current.Store(c)
}

// Code is the language in use.
func Code() string {
	if c := current.Load(); c != nil {
		return c.code
	}
	return "en"
}

// Match is the code of the language for a locale such as "es_MX.UTF-8".
func Match(locale string) string {
	for _, l := range Languages {
		rest, ok := strings.CutPrefix(strings.ToLower(locale), l[0])
		if ok && (rest == "" || !unicode.IsLetter(rune(rest[0]))) {
			return l[0]
		}
	}
	return "en"
}

// T returns a text in the language in use. With values it is a format, as for
// fmt.Sprintf.
func T(text string, values ...any) string {
	if c := current.Load(); c != nil {
		if t := c.texts[text]; t != "" {
			text = t
		}
	}
	if len(values) == 0 {
		return text
	}
	return fmt.Sprintf(text, values...)
}

// All is T for several texts.
func All(texts ...string) []string {
	out := make([]string, len(texts))
	for i, t := range texts {
		out[i] = T(t)
	}
	return out
}

// Lower is for a text that goes on inside a sentence. Japanese has no small
// letters, and only uses capital ones in names.
func Lower(text string) string {
	if Code() == "ja" {
		return text
	}
	r, n := utf8.DecodeRuneInString(text)
	return string(unicode.ToLower(r)) + text[n:]
}

// Error is an error whose text is looked up when it is shown, for those that
// are made before the language is known.
type Error string

func (e Error) Error() string { return T(string(e)) }

// Plural is a number with a noun, which has to be regular in English.
func Plural(n int, noun string) string {
	switch n {
	case 0:
		return T("No " + noun + "s")
	case 1:
		return T("1 " + noun)
	}
	return T("%d "+noun+"s", n)
}

var long = []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}

// Date formats a time. The layout is translated too, and so are the names of
// months in it.
func Date(t time.Time, layout string) string {
	layout = T(layout)
	for _, month := range []struct{ token, name string }{{"January", long[t.Month()-1]}, {"Jan", long[t.Month()-1][:3] + "."}} {
		if before, after, ok := strings.Cut(layout, month.token); ok {
			return t.Format(before) + strings.TrimSuffix(T(month.name), ".") + t.Format(after)
		}
	}
	return t.Format(layout)
}
