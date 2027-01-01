// Package problemexport — Problem motorunun dışa aktarma dosyası: biçim, yazım ve
// okuma (docs/anomaly/problem-motoru-v2.md §7.5). Dosyayla motor çevrimdışı
// yeniden koşulur (problemreplay). Anahtar, parola, belirteç ve mail adresi yazılmaz.
package problemexport

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/problemdetect"
)

// Schema — dosya biçimi; uyumsuz değişiklikte artar.
const Schema = "coremetry-problem-engine/1"

// maxFile — okunan dosyanın açılmış hâlinin tavanı.
const maxFile = 512 << 20

// Problem — dışa aktarılan satır: saklanan alanlar, kişi ve yapay zekâ metni yok.
type Problem struct {
	chstore.Problem
	// SendPriority — satırın önceliği (pm: satırında açıklamadan, eskilerde
	// açılış anının hesabı).
	SendPriority string `json:"sendPriority,omitempty"`
	// OpenedAt, P1At — motorun satırında açılış ve P1 oluş anı (unix ns); gölgede
	// problems tablosunda satır yoktur, geçmişten gelir.
	OpenedAt int64 `json:"openedAt,omitempty"`
	P1At     int64 `json:"p1At,omitempty"`
}

// Relation — topoloji bağı.
type Relation struct {
	Type    string `json:"type"`
	Cluster string `json:"cluster,omitempty"`
	Parent  string `json:"parent"`
	Child   string `json:"child"`
}

// Window — Problemlerin çevresindeki ölçüm dakikaları.
type Window struct {
	From     int64                `json:"from"` // unix sn, dakika sınırı
	Minutes  int                  `json:"minutes"`
	Onset    int64                `json:"onset"` // penceredeki ilk başlangıç (unix ns)
	Problems []string             `json:"problems"`
	Services []string             `json:"services"`
	Lines    []problemdetect.Line `json:"lines"`
	Cut      bool                 `json:"cut,omitempty"` // servis ya da seri tavanı
	Error    string               `json:"error,omitempty"`
}

// File — dosyanın tamamı.
type File struct {
	Schema     string                       `json:"schema"`
	Version    string                       `json:"version"`
	ExportedAt int64                        `json:"exportedAt"` // unix ns
	From       int64                        `json:"from"`
	To         int64                        `json:"to"`
	Setting    chstore.ProblemEngineSetting `json:"setting"`
	Report     *chstore.ProblemEngineShadow `json:"report,omitempty"` // son karşılaştırma ve günlük defter
	Engine     []Problem                    `json:"engine"`
	Old        []Problem                    `json:"old"`
	Events     []chstore.MLEvent            `json:"events"`
	Relations  []Relation                   `json:"relations"`
	Verdicts   []chstore.ProblemVerdict     `json:"verdicts"`
	Sends      []chstore.EngineSendRecord   `json:"sends"`
	Windows    []Window                     `json:"windows"`
	VMQueries  int                          `json:"vmQueries"`
	// Truncated — bölüm → neden eksik. Boşsa dosya tamdır.
	Truncated map[string]string `json:"truncated"`
}

// Read — düz ya da gzip'li dosyayı okur.
func Read(r io.Reader) (*File, error) {
	head := make([]byte, 2)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, fmt.Errorf("dosya boş ya da okunamadı: %w", err)
	}
	body := io.MultiReader(bytesReader(head[:n]), r)
	if n == 2 && head[0] == 0x1f && head[1] == 0x8b {
		gz, err := gzip.NewReader(body)
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		body = gz
	}
	var f File
	if err := json.NewDecoder(io.LimitReader(body, maxFile)).Decode(&f); err != nil {
		return nil, fmt.Errorf("dosya çözülemedi: %w", err)
	}
	if f.Schema != Schema {
		return nil, fmt.Errorf("bilinmeyen biçim %q, beklenen %q", f.Schema, Schema)
	}
	return &f, nil
}
