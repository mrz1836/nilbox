package pane

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/semver"
)

// MinVersion is the oldest Pane that has every command the client uses.
const MinVersion = "2.4.221"

// plistLimit caps the bytes read of Pane's Info.plist.
const plistLimit = 256 << 10

// versionKey is the Info.plist key that holds the app's version.
const versionKey = "CFBundleShortVersionString"

// App is an installed Pane.
type App struct {
	// Path is the Pane.app folder.
	Path string

	// Version is the version Info.plist names.
	Version semver.Version
}

// AppDirs returns the folders Pane.app is looked for in, in order: /Applications, then
// ~/Applications.
func AppDirs(home string) []string {
	return []string{"/Applications", filepath.Join(home, "Applications")}
}

// Locate finds Pane.app, a folder, in the first of dirs that has one, and reads its version.
// It returns ErrNotInstalled when none does. A Pane older than MinVersion comes back with a
// TooOldError and the App filled in. A Pane.app whose Info.plist can't be read, is binary, or
// has no version gives an error wrapping ErrUnreadable.
func Locate(dirs ...string) (App, error) {
	for _, dir := range dirs {
		path := filepath.Join(dir, "Pane.app")

		info, err := os.Stat(path)
		if err != nil || !info.IsDir() {
			continue
		}

		app, err := read(path)
		if err != nil && !errors.Is(err, ErrTooOld) {
			err = fmt.Errorf("%w: %w", ErrAppUnreadable, err)
		}

		return app, err
	}

	return App{}, ErrNotInstalled
}

// read reads the version of the Pane.app at path.
func read(path string) (App, error) {
	data, err := paths.ReadHead(filepath.Join(path, "Contents", "Info.plist"), plistLimit)
	if err != nil {
		return App{}, fmt.Errorf("%w: Pane's Info.plist: %w", ErrUnreadable, err)
	}

	raw, err := plistVersion(data)
	if err != nil {
		return App{}, err
	}

	v, ok := semver.Parse(raw)
	if !ok {
		return App{}, fmt.Errorf("%w: Pane's version %q is not a version", ErrUnreadable, raw)
	}

	app := App{Path: path, Version: v}

	if c, ok := semver.Compare(raw, MinVersion); ok && c < 0 {
		return app, TooOldError{Have: raw}
	}

	return app, nil
}

// plistVersion walks an XML property list for the top-level CFBundleShortVersionString.
func plistVersion(data []byte) (string, error) {
	if bytes.HasPrefix(data, []byte("bplist")) {
		return "", fmt.Errorf("%w: Pane's Info.plist is a binary property list", ErrUnreadable)
	}

	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false

	var w plistWalk

	for {
		tok, err := dec.RawToken()
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			return "", fmt.Errorf("%w: Pane's Info.plist: %w", ErrUnreadable, err)
		}

		if v, found := w.step(tok); found {
			return v, nil
		}
	}

	return "", fmt.Errorf("%w: Pane's Info.plist has no %s", ErrUnreadable, versionKey)
}

// plistWalk follows a property list's elements to the string after the version's key.
type plistWalk struct {
	depth   int // plist is 1, its dict 2, and a top-level key or value 3
	inKey   bool
	wantStr bool
	text    []byte
}

// step takes the next token, and returns the version once it has been read.
func (w *plistWalk) step(tok xml.Token) (string, bool) {
	switch t := tok.(type) {
	case xml.StartElement:
		w.depth++
		w.text = w.text[:0]
		w.inKey = w.depth == 3 && t.Name.Local == "key"
		w.wantStr = w.wantStr && w.depth == 3 && t.Name.Local == "string"
	case xml.CharData:
		w.text = append(w.text, t...)
	case xml.EndElement:
		defer func() { w.depth-- }()

		return w.end(t.Name.Local)
	}

	return "", false
}

// end takes the end of an element, and returns the version when it closes the string after
// the version's key.
func (w *plistWalk) end(name string) (string, bool) {
	text := string(bytes.TrimSpace(w.text))

	switch {
	case w.inKey && name == "key":
		w.wantStr = text == versionKey
		w.inKey = false
	case w.wantStr && w.depth == 3 && name == "string":
		w.wantStr = false

		return text, text != ""
	}

	return "", false
}

// shimPath is where the runpane shim is, or will be once Pane has started.
func shimPath(home string) string {
	return filepath.Join(home, ".pane", "bin", "runpane")
}

// Shim returns the path of the runpane shim Pane writes under home on every start. A missing
// one gives ErrNeverStarted, and one that isn't a regular, executable file ErrNotInstalled.
func Shim(home string) (string, error) {
	path := shimPath(home)

	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", ErrNeverStarted
	}

	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrNotInstalled, err)
	}

	if !execpath.Executable(info.Mode()) {
		return "", fmt.Errorf("%w: %s is not an executable file", ErrNotInstalled, path)
	}

	return path, nil
}
