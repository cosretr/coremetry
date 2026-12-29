package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/svctrace"
	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

// serviceEngine is what the commands use of *svctrace.Engine.
type serviceEngine interface {
	Look(context.Context) (svctrace.Report, error)
	Retry(context.Context, []string) (svctrace.Report, error)
	TakeBackAll(context.Context) ([]string, []svctrace.Left, error)
}

const noServices = "Bu işletim sisteminde Windows servisi yok."

// serviceText is one service's state for the screen.
func serviceText(s svctrace.Status) string {
	out := string(s.State)
	switch {
	case s.State == tracing.NotTraced && s.Reason.None() && !s.Selected:
		out = "seçilmedi"
	case s.State == tracing.Blocked && !s.Selected:
		out = "seçilmedi, izlenemez"
	case s.State == tracing.Blocked:
		out = "izlenemez"
	}
	if !s.Reason.None() {
		out += ": " + s.Reason.Text
	}
	return out
}

// listServices is "services".
func listServices(ctx context.Context, eng serviceEngine, out io.Writer) error {
	rep, err := eng.Look(ctx)
	if errors.Is(err, svctrace.ErrUnsupported) {
		fmt.Fprintln(out, noServices)
		return nil
	}
	if err != nil {
		return fmt.Errorf("servisler okunamadı: %w", err)
	}
	if len(rep.Services) == 0 {
		fmt.Fprintln(out, "Bu sunucuda çalışan Java ya da .NET servisi yok.")
	} else {
		w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "  Servis\tDurum\tTür\tCoremetry'deki adı\tİzleme")
		for _, s := range rep.Services {
			name := s.Service
			if s.State == tracing.Blocked && !s.Written {
				name = "-"
			}
			fmt.Fprintf(w, "  %s\t%s\t%s\t%s\t%s\n", s.Name, s.Run, cmp.Or(s.Runtime, "-"), cmp.Or(name, "-"), serviceText(s))
		}
		_ = w.Flush()
	}
	serviceHints(out, rep)
	fmt.Fprintln(out, "Servisler agent.yaml'da seçilir: service_tracing: { services: [ad] }. Ajan hiçbir servisi başlatmaz, durdurmaz, yeniden başlatmaz.")
	return nil
}

// serviceHints — what does not fit into the table.
func serviceHints(out io.Writer, rep svctrace.Report) {
	for _, s := range rep.Services {
		for _, n := range s.Notes {
			fmt.Fprintf(out, "  %s: %s\n", s.Name, n)
		}
		if s.Selected && s.State == tracing.TakenBack {
			fmt.Fprintf(out, "Yeniden denemek için: coremetry-agent services retry \"%s\"\n", s.Name)
		}
	}
	if !rep.Server.None() {
		fmt.Fprintf(out, "Bu sunucuda izleme yapılamıyor: %s\n", rep.Server.Text)
	}
	if len(rep.Missing) > 0 {
		fmt.Fprintf(out, "Seçili ama bu sunucuda olmayan servis: %s\n", strings.Join(rep.Missing, ", "))
	}
}

// retryService is "services retry".
func retryService(ctx context.Context, eng serviceEngine, name string, out io.Writer) error {
	rep, err := eng.Look(ctx)
	if errors.Is(err, svctrace.ErrUnsupported) {
		return errors.New("bu işletim sisteminde Windows servisi yok")
	}
	if err != nil {
		return fmt.Errorf("servisler okunamadı: %w", err)
	}
	s, ok := rep.Service(name)
	switch {
	case !ok:
		return fmt.Errorf("servis bulunamadı ya da çalışan Java ya da .NET süreci yok: %s", name)
	case !s.Selected:
		return fmt.Errorf("%s seçili değil: önce agent.yaml'daki service_tracing.services listesine yazın", s.Name)
	case s.State != tracing.TakenBack:
		fmt.Fprintf(out, "%s geri alınmış değil, yapılacak bir şey yok: %s\n", s.Name, serviceText(s))
		return nil
	}
	if rep, err = eng.Retry(ctx, []string{s.Name}); err != nil {
		return err
	}
	if s, ok = rep.Service(name); ok {
		fmt.Fprintf(out, "%s: %s\n", s.Name, serviceText(s))
	}
	return nil
}

// checkSelectedServices is the part of check about the services.
func checkSelectedServices(ctx context.Context, eng serviceEngine, t *config.ServiceTracing, out io.Writer) {
	fmt.Fprintf(out, "Windows servisleri, seçili: %s\n", cmp.Or(strings.Join(t.Services, ", "), "hiçbiri"))
	if !t.Any() {
		return
	}
	rep, err := eng.Look(ctx)
	if errors.Is(err, svctrace.ErrUnsupported) {
		fmt.Fprintln(out, "warning:", noServices)
		return
	}
	if err != nil {
		fmt.Fprintf(out, "warning: servisler okunamadı: %v\n", err)
		return
	}
	for _, s := range rep.Services {
		if s.Selected {
			fmt.Fprintf(out, "  %s: %s\n", s.Name, serviceText(s))
		}
	}
	serviceHints(out, rep)
}

// takeBackServices is the part of disable and uninstall about the services.
// found is false when there was nothing at all; warn hears what is left.
func takeBackServices(ctx context.Context, eng serviceEngine, out io.Writer, warn func(left string)) (found bool, err error) {
	done, left, err := eng.TakeBackAll(ctx)
	if len(done) > 0 {
		fmt.Fprintf(out, "Servislerdeki izleme geri alındı: %s. Servisler yeniden başlatılmadı; çalışanlar kendi yeniden başlamalarına kadar izleme bileşeniyle çalışır.\n", strings.Join(done, ", "))
	}
	var all, names []string
	for _, l := range left {
		all, names = append(all, l.Service+": "+l.Reason), append(names, l.Service)
		fmt.Fprintf(out, "  %s: %s\n", l.Service, l.Reason)
	}
	switch {
	case err != nil:
		return true, fmt.Errorf("servislerdeki izleme geri alınamadı: %w", err)
	case len(left) > 0:
		warn(strings.Join(all, "; "))
		return true, fmt.Errorf("izleme değişkenleri şu servislerde kaldı: %s", strings.Join(names, ", "))
	}
	return len(done) > 0, nil
}
