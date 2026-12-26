package tracing

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
)

// ProfileTarget is one pool as the CPU profile command sees it
// (docs/agent/iis-profiling-plan.md, slice 1).
type ProfileTarget struct {
	Pool iispool.Pool
	// Service — the service.name tracing gives the pool, or would give it.
	Service string
	// Workers — its running processes, oldest first.
	Workers []Worker
	// Against — why no CPU profile of the pool can be taken; None = it can.
	Against Reason
}

// ForProfile looks at one pool for the CPU profile command: its processes,
// and whether another profiler or tracing tool is in it. A pool that tracing
// keeps away from for that reason is refused here too, with the same looks.
// It reads only, takes no lock and needs no agent.yaml.
func (e *Engine) ForProfile(pool string) (ProfileTarget, error) {
	var t ProfileTarget
	facts, err := e.o.System.Facts()
	if err != nil {
		return t, fmt.Errorf("server not readable: %w", err)
	}
	if !facts.Admin {
		t.Against = Reason{"yetki", "yönetici yetkisi yok: IIS ayarı ve havuzun süreçleri okunamaz"}
		return t, nil
	}
	src, err := e.o.System.ReadConfig()
	if err != nil {
		return t, err
	}
	pools, _, err := iispool.Pools(src)
	if err != nil {
		return t, fmt.Errorf("applicationHost.config: %w", err)
	}
	i := slices.IndexFunc(pools, func(p iispool.Pool) bool { return iispool.Key(p.Name) == iispool.Key(pool) })
	if i < 0 {
		names := make([]string, len(pools))
		for i, p := range pools {
			names[i] = p.Name
		}
		return t, fmt.Errorf("%q adında IIS havuzu yok; bu sunucudaki havuzlar: %s", pool, strings.Join(names, ", "))
	}
	t.Pool = pools[i]
	all, err := e.o.System.Workers()
	if err != nil {
		return t, fmt.Errorf("worker processes: %w", err)
	}
	t.Workers = of(all, t.Pool.Name)
	slices.SortStableFunc(t.Workers, func(a, b Worker) int { return a.Started.Compare(b.Started) })
	r := readOnly(e.o.StateDir)[iispool.Key(t.Pool.Name)]
	w := world{server: facts.Host}
	if e.o.Load != nil {
		if cfg, err := e.o.Load(); err == nil && cfg != nil {
			w.tracing = cfg.Tracing
			if cfg.HostName != "" {
				w.server = cfg.HostName
			}
		}
	}
	if e.o.Intent != nil {
		w.intent, _ = e.o.Intent()
	}
	t.Service, _ = w.name(t.Pool, r)
	t.Against = profileBlock(facts, t.Pool, r, t.Workers, e.o.Package.Root())
	return t, nil
}

// readOnly reads the books and leaves them as they are; nothing when they
// cannot be read.
func readOnly(dir string) records {
	var s saved
	b, err := os.ReadFile(filepath.Join(dir, stateFile))
	if err != nil || json.Unmarshal(b, &s) != nil {
		return nil
	}
	return s.Pools
}

// profileBlock — why no CPU profile of the pool can be taken. ws are its
// processes, r what the agent wrote into it (may be nil), root the folder of
// our .NET packages.
func profileBlock(f Facts, p iispool.Pool, r *record, ws []Worker, root string) Reason {
	switch {
	case !strings.EqualFold(p.Runtime, "v4.0") && p.Runtime == "":
		return Reason{"havuz-clr", "No Managed Code: .NET Framework havuzu değil"}
	case !strings.EqualFold(p.Runtime, "v4.0"):
		return Reason{"havuz-clr", "havuzun .NET sürümü " + p.Runtime + ", v4.0 gerekir"}
	case f.NetRelease < minNet:
		return Reason{"net-sürümü", ".NET Framework 4.6.2 ya da üstü yok"}
	}
	// Variables every worker process of the server inherits.
	for _, s := range f.Env {
		for _, v := range s.Vars {
			if strings.EqualFold(v.Name, varProfiler) && v.Value != "" {
				return Reason{codeProfiler, fmt.Sprintf("%s ortamında COR_PROFILER tanımlı: başka bir profiler var", s.Where)}
			}
		}
	}
	// The pool's own variable, unless it is the one the agent wrote.
	if v, ok := lookup(p, varProfiler); ok && v != "" && !r.holds(strings.ToUpper(varProfiler), v) {
		ours := strings.EqualFold(v, profilerCLSID)
		for _, name := range []string{"COR_PROFILER_PATH_32", "COR_PROFILER_PATH_64"} {
			ours = ours && under(env(p, name), root)
		}
		if !ours {
			return Reason{codeProfiler, "havuzda başka bir profiler tanımlı (COR_PROFILER)"}
		}
	}
	if len(ws) == 0 {
		return Reason{"çalışmıyor", "havuzun çalışan süreci yok: örneklenecek bir şey yok (havuza istek gelince süreç açılır)"}
	}
	extra := []string{r.value("COR_PROFILER_PATH_32"), r.value("COR_PROFILER_PATH_64")}
	for _, x := range ws {
		if x.Err != "" {
			return Reason{"süreç-okunamadı", fmt.Sprintf("havuzun süreci (%d) okunamıyor, başka bir profiler olup olmadığı görülemiyor: %s", x.PID, x.Err)}
		}
		if t := foreignTool(x.Modules, root, extra); t != "" {
			return Reason{codeProfiler, "başka bir izleme aracı var (" + t + ")"}
		}
	}
	return Reason{}
}
