package api

// triage_export_bundle.go — v0.10.2692 (operatör: "Problems exception full
// export"): GET /api/triage/export.zip — süzgeçsiz tam resim, son 30 gün.
//
// Liste CSV'si (triage_export.go) yalnız ekrandakini verir; tespitin neyi
// KAÇIRDIĞI ise tabanın altında kalan gruplarda, kapanmış Problem'lerde ve hiç
// Problem olmamış sinyallerde görünür. İçerik: <tablo>.jsonl
// (chstore.TriageExportTables) + manifest.json (sürüm, pencere, tablo başına
// satır / tavan / hata, geçerli eşik ayarları — satırlar onlarsız yorumlanamaz).
//
// Admin + audit: verinin bütünü sistemden çıkıyor (ai/export/bundle duruşu).
// Akışlı yazılır; bellek satır sayısıyla büyümez.

import (
	"archive/zip"
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	triageBundleDays   = 30
	triageBundleRowCap = 200_000
)

func init() { registerRoutesExtra("triage-export-bundle", (*Server).registerTriageBundleRoutes) }

func (s *Server) registerTriageBundleRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/triage/export.zip", auth.RequireRole(auth.RoleAdmin, s.exportTriageBundle))
}

type triageBundleManifest struct {
	Schema           string                        `json:"schema"`
	CoremetryVersion string                        `json:"coremetryVersion"`
	From             string                        `json:"from"`
	To               string                        `json:"to"`
	RowCap           int                           `json:"rowCapPerTable"`
	Tables           []chstore.AIExportTableInfo   `json:"tables"`
	ExceptionTriage  chstore.ExceptionTriageConfig `json:"exceptionTriage"`
	ProblemPriority  chstore.ProblemPriorityConfig `json:"problemPriority"`
}

func (s *Server) exportTriageBundle(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	to := time.Now().UTC()
	from := to.Truncate(24*time.Hour).AddDate(0, 0, -triageBundleDays)
	m := triageBundleManifest{
		Schema: "coremetry.triage-export/v1", CoremetryVersion: s.version,
		From: from.Format(time.RFC3339), To: to.Format(time.RFC3339), RowCap: triageBundleRowCap,
		ExceptionTriage: currentExceptionTriage(), ProblemPriority: s.store.GetProblemPriority(ctx),
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="coremetry-triage-`+to.Format("20060102-150405")+`.zip"`)
	w.Header().Set("Cache-Control", "no-store")
	zw := zip.NewWriter(w)
	rows := 0
	// Başlıklar gitti: buradan sonra hata HTTP koduna dönemez, manifest'e yazılır.
	for _, t := range chstore.TriageExportTables {
		f, err := zw.Create(t.Name + ".jsonl")
		if err != nil {
			return // istemci koptu
		}
		bw := bufio.NewWriterSize(f, 64<<10)
		info, err := s.store.DumpAIExportTable(ctx, t, from, to, triageBundleRowCap, func(line string) error {
			_, werr := bw.WriteString(line + "\n")
			return werr
		})
		if err != nil {
			info.Error = err.Error()
		}
		if bw.Flush() != nil || ctx.Err() != nil {
			return
		}
		rows += info.Rows
		m.Tables = append(m.Tables, info)
	}
	if f, err := zw.Create("manifest.json"); err == nil {
		enc := json.NewEncoder(f)
		enc.SetIndent("", "  ")
		_ = enc.Encode(m)
	}
	if err := zw.Close(); err != nil {
		s.audit(r, "triage.export.failed", "triage_export", "", fmt.Sprintf(`{"error":%q}`, err.Error()))
		return
	}
	s.audit(r, "triage.export", "triage_export", "", fmt.Sprintf(`{"days":%d,"rows":%d}`, triageBundleDays, rows))
}
