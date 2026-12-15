//go:build !windows

package main

import "errors"

var errWindowsOnly = errors.New("only supported on Windows")

func isService() bool { return false }

func runService(string) {}

func installService(string, string) error { return errWindowsOnly }

func uninstallService() error { return errWindowsOnly }
