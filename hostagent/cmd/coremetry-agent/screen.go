package main

import (
	"io"
	"os"
	"unicode/utf8"
)

// screen is where the Turkish texts go. Go hands a real console UTF-16, so
// every letter is right there. Redirected output ("> file", "| more") is read
// back by PowerShell and cmd in the code page of the console, not as UTF-8:
// then the text is written in that code page (screen_windows.go).
func screen(f *os.File) io.Writer {
	if isConsole(f) {
		return f
	}
	if enc := consoleEncoder(); enc != nil {
		return &encoded{w: f, enc: enc}
	}
	return f
}

// encoded translates what is written; a letter that is cut in two by the
// writer waits for its other half.
type encoded struct {
	w    io.Writer
	enc  func(string) ([]byte, error)
	rest []byte
}

func (e *encoded) Write(p []byte) (int, error) {
	b := append(e.rest, p...)
	n := len(b)
	for i := 1; i < utf8.UTFMax && i <= len(b); i++ {
		if c := b[len(b)-i]; utf8.RuneStart(c) {
			if !utf8.FullRune(b[len(b)-i:]) {
				n = len(b) - i
			}
			break
		}
	}
	e.rest = append([]byte{}, b[n:]...)
	if n == 0 {
		return len(p), nil
	}
	out, err := e.enc(string(b[:n]))
	if err != nil {
		out = b[:n]
	}
	if _, err := e.w.Write(out); err != nil {
		return 0, err
	}
	return len(p), nil
}
