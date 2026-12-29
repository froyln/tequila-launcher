package launch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/froyln/tequila-launcher/internal/lang"
)

// FindJava returns the program of a Java that the user has chosen, which can be
// the program itself or the folder of the installation.
func FindJava(path string) (string, error) {
	path = strings.Trim(strings.TrimSpace(path), `"`)
	if !filepath.IsAbs(path) {
		return "", errors.New(lang.T("the path to Java has to be a full one"))
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf(lang.T("there is no Java at %s"), path)
	}
	if !info.IsDir() {
		if runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
			return "", fmt.Errorf(lang.T("%s is not a program"), filepath.Base(path))
		}
		return path, nil
	}
	program := "java"
	if runtime.GOOS == "windows" {
		program = "javaw.exe"
	}
	for _, sub := range []string{"", "bin", filepath.Join("Contents", "Home", "bin"), filepath.Join("jre", "bin")} {
		full := filepath.Join(path, sub, program)
		if info, err := os.Stat(full); err == nil && !info.IsDir() {
			return full, nil
		}
	}
	return "", fmt.Errorf(lang.T("the folder %s has no Java in it"), filepath.Base(path))
}

// ownJava checks the Java that the user has chosen for an instance. One that is
// too old would end with a message that few people understand.
func ownJava(ctx context.Context, path, game string, need int) (string, error) {
	program, err := FindJava(path)
	if err != nil {
		return "", err
	}
	ask := program
	if dir, name := filepath.Split(program); strings.EqualFold(name, "javaw.exe") {
		ask = filepath.Join(dir, "java.exe") // the other one does not write anything
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ask, "-version")
	hideWindow(cmd)
	out, err := cmd.CombinedOutput()
	if errors.Is(ctx.Err(), context.Canceled) {
		return "", ctx.Err()
	}
	if err != nil {
		return "", fmt.Errorf(lang.T("the Java you chose does not start: %w"), err)
	}
	if have := javaNumber(string(out)); have > 0 && have < need {
		return "", fmt.Errorf(lang.T("Minecraft %s needs Java %d or newer, and the one you chose is Java %d"), game, need, have)
	}
	return program, nil
}

var javaVersion = regexp.MustCompile(`version "(?:1\.)?(\d+)`)

// javaNumber finds the main version in what "java -version" writes, or zero.
// Java 8 calls itself 1.8.
func javaNumber(out string) int {
	if m := javaVersion.FindStringSubmatch(out); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 0
}

// words splits options as a terminal does. Quotes keep spaces, and backslashes
// mean nothing, as they are part of paths on Windows.
func words(s string) (list []string) {
	var word strings.Builder
	quote, begun := rune(0), false
	for _, r := range s {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && (r == '"' || r == '\''):
			quote, begun = r, true
		case quote == 0 && (r == ' ' || r == '\t' || r == '\n' || r == '\r'):
			if begun {
				list = append(list, word.String())
				word.Reset()
				begun = false
			}
		default:
			word.WriteRune(r)
			begun = true
		}
	}
	if begun {
		list = append(list, word.String())
	}
	return list
}
