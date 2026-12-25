//go:build windows

package main

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// isConsole — a person can read this, or type into it.
func isConsole(f *os.File) bool {
	var mode uint32
	return windows.GetConsoleMode(windows.Handle(f.Fd()), &mode) == nil
}

// consoleEncoder — nil when there is no console (a deployment tool reads the
// output: UTF-8) or its code page is UTF-8.
func consoleEncoder() func(string) ([]byte, error) {
	const utf8Page = 65001
	cp, err := windows.GetConsoleOutputCP()
	if err != nil || cp == 0 || cp == utf8Page {
		return nil
	}
	return func(s string) ([]byte, error) { return toCodePage(cp, s) }
}

var procWideCharToMultiByte = windows.NewLazySystemDLL("kernel32.dll").NewProc("WideCharToMultiByte")

// toCodePage — letters the page lacks become similar ones (ş → s).
func toCodePage(cp uint32, s string) ([]byte, error) {
	if s == "" {
		return nil, nil
	}
	u, err := windows.UTF16FromString(s)
	if err != nil {
		return nil, err
	}
	u = u[:len(u)-1]
	out := make([]byte, 4*len(u))
	n, _, e := procWideCharToMultiByte.Call(uintptr(cp), 0, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)),
		uintptr(unsafe.Pointer(&out[0])), uintptr(len(out)), 0, 0)
	if n == 0 {
		return nil, fmt.Errorf("code page %d: %w", cp, e)
	}
	return out[:n], nil
}
