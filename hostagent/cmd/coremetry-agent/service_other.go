//go:build !windows

package main

import "errors"

var errWindowsOnly = errors.New("only supported on Windows")

func isService() bool { return false }

func runService(string) {}

func installService(string, string, Layout) error { return errWindowsOnly }

func fixedDrive(byte) bool { return false }

func uninstallService() ([]string, error) { return nil, errWindowsOnly }

func disableService() error { return errWindowsOnly }

func enableService() error { return errWindowsOnly }
