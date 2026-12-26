//go:build !windows

package main

import (
	"errors"

	"github.com/cilcenk/coremetry/hostagent/internal/setup"
)

var errWindowsOnly = errors.New("only supported on Windows")

func isService() bool { return false }

func runService(string) {}

func installService(string, string, Layout) error { return errWindowsOnly }

func fixedDrive(byte) bool { return false }

func installedAgent() (*agentInfo, error) { return nil, nil }

func uninstallService(func() error) ([]string, error) { return nil, errWindowsOnly }

func disableService(func() error) error { return errWindowsOnly }

func enableService() error { return errWindowsOnly }

// setupHost lets the package flow run elsewhere as far as its first question.
type setupHost struct{}

func newSetupHost(string, string, string) setup.Host { return setupHost{} }

func (setupHost) Admin() bool                                       { return true }
func (setupHost) Installed() (*setup.Installed, error)              { return nil, errWindowsOnly }
func (setupHost) Name() string                                      { return "" }
func (setupHost) InstallDir() (string, error)                       { return "", errWindowsOnly }
func (setupHost) Protect(string) error                              { return errWindowsOnly }
func (setupHost) Install(string) (string, error)                    { return "", errWindowsOnly }
func (setupHost) Remove() error                                     { return errWindowsOnly }
func (setupHost) Start() error                                      { return errWindowsOnly }
func (setupHost) Stop() error                                       { return errWindowsOnly }
func (setupHost) Running() bool                                     { return false }
func (setupHost) Swap(string, string) (func() error, func(), error) { return nil, nil, errWindowsOnly }
