// Command agentzip writes the archive the Coremetry image carries: one entry,
// coremetry-agent.exe, compressed once at build time (Dockerfile).
// internal/opamp/agentpkg of the main module copies that entry into every
// package. The same executable gives the same archive.
//
//	agentzip <coremetry-agent.exe> <archive.zip>
package main

import (
	"archive/zip"
	"compress/flate"
	"fmt"
	"io"
	"os"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: agentzip <coremetry-agent.exe> <archive.zip>")
		os.Exit(2)
	}
	if err := pack(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, "agentzip:", err)
		os.Exit(1)
	}
}

func pack(exe, archive string) error {
	in, err := os.Open(exe)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.Create(archive)
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()
	z := zip.NewWriter(out)
	z.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(w, flate.BestCompression)
	})
	w, err := z.Create("coremetry-agent.exe")
	if err != nil {
		return err
	}
	if _, err := io.Copy(w, in); err != nil {
		return err
	}
	if err := z.Close(); err != nil {
		return err
	}
	return out.Close()
}
