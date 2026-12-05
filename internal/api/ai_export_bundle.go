package api

import (
	"archive/zip"
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
)

// AI dışa aktarım paketi (v0.10.2568) — GET /api/ai/export/bundle?days=30
// AI Observability + CoSRE verisinin TAMAMINI tek ZIP'te indirir: çevrimdışı
// inceleme (kalite, hata, gecikme, token desenleri) için. Admin; audit'li
// (veri sistemi terk ediyor). Tam sadakat: sütun elenmez (CLAUDE.md).
// Otomasyon: aynı uç PAT ile curl'lenebilir, cron'a bağlanabilir.
//
// İçerik: <tablo>.jsonl (chstore.AIExportTables), evalset-thumbs-down.json,
// evalset-quality.json, manifest.json (sürüm, pencere, tablo başına satır
// sayısı / tavan / hata). Akışlı yazılır; bellek satır sayısıyla büyümez.

func init() { registerRoutesExtra("ai-export-bundle", (*Server).registerAIExportBundleRoutes) }

func (s *Server) registerAIExportBundleRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/ai/export/bundle", auth.RequireRole(auth.RoleAdmin, s.exportAIBundle))
}

const (
	aiExportDefaultDays = 30
	aiExportMaxDays     = 90 // ai_calls TTL'i; ötesi zaten yok
	aiExportRowCap      = 500_000
)

// aiExportDays — ?days= ayrıştırma; geçersiz → 30, tavan 90.
func aiExportDays(raw string) int {
	d, err := strconv.Atoi(raw)
	if err != nil || d <= 0 {
		return aiExportDefaultDays
	}
	if d > aiExportMaxDays {
		return aiExportMaxDays
	}
	return d
}

type aiExportManifest struct {
	Schema           string                      `json:"schema"`
	CoremetryVersion string                      `json:"coremetryVersion"`
	ExportedAt       string                      `json:"exportedAt"`
	From             string                      `json:"from"`
	To               string                      `json:"to"`
	Days             int                         `json:"days"`
	RowCap           int                         `json:"rowCapPerTable"`
	Tables           []chstore.AIExportTableInfo `json:"tables"`
	Evalsets         map[string]string           `json:"evalsets"` // dosya → "ok" | hata
}

func (s *Server) exportAIBundle(w http.ResponseWriter, r *http.Request) {
	days := aiExportDays(r.URL.Query().Get("days"))
	to := time.Now().UTC()
	// UTC gece yarısına hizalı: günlük dilimler (chstore) tam gün olur.
	from := to.Truncate(24*time.Hour).AddDate(0, 0, -days)
	m := aiExportManifest{
		Schema: "coremetry.ai-export/v1", CoremetryVersion: s.version,
		ExportedAt: to.Format(time.RFC3339), From: from.Format(time.RFC3339),
		To: to.Format(time.RFC3339), Days: days, RowCap: aiExportRowCap,
		Evalsets: map[string]string{},
	}
	fname := fmt.Sprintf("coremetry-ai-export-%dd-%s.zip", days, to.Format("20060102-150405"))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+fname+`"`)
	w.Header().Set("Cache-Control", "no-store")
	zw := zip.NewWriter(w)
	ctx := r.Context()

	// Başlıklar gitti: buradan sonra hata HTTP koduna dönemez, manifest'e yazılır.
	for _, t := range chstore.AIExportTables {
		f, err := zw.Create(t.Name + ".jsonl")
		if err != nil {
			return // istemci koptu
		}
		bw := bufio.NewWriterSize(f, 64<<10)
		info, err := s.store.DumpAIExportTable(ctx, t, from, to, aiExportRowCap, func(line string) error {
			if _, err := bw.WriteString(line); err != nil {
				return err
			}
			return bw.WriteByte('\n')
		})
		if err != nil {
			info.Error = err.Error()
		}
		if err := bw.Flush(); err != nil {
			return
		}
		m.Tables = append(m.Tables, info)
		if ctx.Err() != nil {
			return
		}
	}

	// Mevcut evalset dışa aktarımları aynen (kendi sözleşmeleri ve audit'leri).
	evalDays := days
	if evalDays > 30 {
		evalDays = 30 // kalite evalset'inin tavanı
	}
	for _, e := range []struct {
		file string
		h    http.HandlerFunc
		q    string
	}{
		{"evalset-thumbs-down.json", s.exportAIEvalset, "rangeS=" + strconv.Itoa(days*86400)},
		{"evalset-quality.json", s.exportCosreQualityEvalset, "days=" + strconv.Itoa(evalDays)},
	} {
		sub := r.Clone(ctx)
		sub.URL.RawQuery = e.q
		rec := httptest.NewRecorder()
		e.h(rec, sub)
		if rec.Code != http.StatusOK {
			m.Evalsets[e.file] = fmt.Sprintf("HTTP %d: %s", rec.Code, rec.Body.String())
			continue
		}
		f, err := zw.Create(e.file)
		if err != nil {
			return
		}
		if _, err := f.Write(rec.Body.Bytes()); err != nil {
			return
		}
		m.Evalsets[e.file] = "ok"
	}

	if f, err := zw.Create("manifest.json"); err == nil {
		enc := json.NewEncoder(f)
		enc.SetIndent("", "  ")
		_ = enc.Encode(m)
	}
	if err := zw.Close(); err != nil {
		s.audit(r, "ai.export.bundle.failed", "ai_export", "", fmt.Sprintf(`{"error":%q}`, err.Error()))
		return
	}
	rows := 0
	for _, t := range m.Tables {
		rows += t.Rows
	}
	s.audit(r, "ai.export.bundle", "ai_export", "", fmt.Sprintf(`{"days":%d,"rows":%d}`, days, rows))
}
