//go:build !windows

package main

import "os"

func isConsole(*os.File) bool { return false }

func consoleEncoder() func(string) ([]byte, error) { return nil }
