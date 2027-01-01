// Command problem-replay — Settings → Problem motoru → "Dışa aktar" dosyasından
// motoru çevrimdışı yeniden koşar ve farkı yazar. Ağa ve depoya bağlanmaz.
//
//	go run ./cmd/problem-replay [-json] dosya.json.gz
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/problemexport"
	"github.com/cilcenk/coremetry/internal/problemreplay"
)

func main() {
	asJSON := flag.Bool("json", false, "sonucu JSON yaz")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "kullanım: problem-replay [-json] dosya.json.gz")
		os.Exit(2)
	}
	if err := run(flag.Arg(0), *asJSON, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(path string, asJSON bool, w io.Writer) error {
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	f, err := problemexport.Read(in)
	if err != nil {
		return err
	}
	res, err := problemreplay.Run(context.Background(), f)
	if err != nil {
		return err
	}
	if asJSON {
		e := json.NewEncoder(w)
		e.SetIndent("", "  ")
		return e.Encode(res)
	}
	return report(w, f, res)
}

func report(w io.Writer, f *problemexport.File, r problemreplay.Result) error {
	var b strings.Builder
	day := func(ns int64) string { return time.Unix(0, ns).UTC().Format("2006-01-02 15:04") }
	fmt.Fprintf(&b, "Dosya %s, %s – %s UTC. %d pencere koşuldu, %d pencerenin ölçümü yok.\n", f.Version, day(f.From), day(f.To), r.Windows, r.Skipped)
	for _, k := range slices.Sorted(maps.Keys(r.Truncated)) {
		fmt.Fprintf(&b, "Eksik: %s: %s\n", k, r.Truncated[k])
	}
	n := r.Count()
	for _, k := range []string{problemreplay.Same, problemreplay.Changed, problemreplay.Lost, problemreplay.New, problemreplay.NoInput} {
		fmt.Fprintf(&b, "%-22s %d\n", k, n[k])
	}
	for _, d := range r.Diffs {
		if d.Verdict == problemreplay.Same {
			continue
		}
		x := d.File
		if x == nil {
			x = d.Replay
		}
		fmt.Fprintf(&b, "\n%s  %s  %s  %s\n", d.Verdict, x.Priority, x.Start.Format("2006-01-02 15:04"), x.Title)
		for _, s := range d.Notes {
			fmt.Fprintf(&b, "    %s\n", s)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}
