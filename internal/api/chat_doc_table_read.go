package api

// chat_doc_table_read.go — chat_doc_table.go'nun okuma yarısı. Tablolar yalnız
// soru süzme (tarih / sayı sınırı) taşıyorsa ya da değer araması satır bulduysa
// okunur; sınırlar satır kademesininkiyle aynı (docRowsMaxPages sayfa,
// docRowsMax satır) ve okumanın kendi süresi var. Yalnız v2.

import (
	"context"
	"log"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/rag"
	"github.com/cilcenk/coremetry/internal/wiki"
)

// docTablesTimeout — tablo listesi ve sayfa okumalarının toplam süresi.
const docTablesTimeout = 5 * time.Second

// docTableMemo — tur başına tek okuma: keşif, satır kademesi ve belge adımı
// aynı soruyu art arda sorar.
type docTableMemo struct {
	mu     sync.Mutex
	done   bool
	chunks []docRowChunk
}

// docRowsLookup — değer araması + (v2) süzme ve tablo eşleme. text.Text dolu:
// tabloya bakıldı, satır yerine metin cevabı var.
func (s *Server) docRowsLookup(ctx context.Context, question string, strict bool) ([]docRowMatch, []string, docTableResult) {
	rows, vals := s.docRowsByValue(ctx, question, strict)
	if !cosreV2Marked(ctx) || !wikiDocsActive(ctx) || (strict && s.wikiWeakCueVetoed(ctx, question)) {
		return rows, vals, docTableResult{}
	}
	now := chatClockNow(ctx, chatStateNow)
	if bounds, _ := docBounds(question, now); len(bounds) == 0 && len(rows) == 0 {
		return rows, vals, docTableResult{}
	}
	res := docTableAsk(buildDocTables(s.docTableChunks(ctx, question)), question, rows, vals, now)
	if len(res.Rows) > 0 {
		return res.Rows, res.Vals, docTableResult{}
	}
	if res.Text != "" {
		return nil, nil, res
	}
	return rows, vals, docTableResult{}
}

// docTableChunks — yüklü tablo belgelerinin tam metni (en çok docRowsMaxPages).
// Çok belge varsa adı soruda geçen ve tablo uzantılı olanlar önce.
func (s *Server) docTableChunks(ctx context.Context, question string) []docRowChunk {
	w := wikiKB()
	if w == nil {
		return nil
	}
	var memo *docTableMemo
	if st := sourceTurnFrom(ctx); st != nil {
		memo = &st.tables
		memo.mu.Lock()
		defer memo.mu.Unlock()
		if memo.done {
			return memo.chunks
		}
	}
	rctx, cancel := context.WithTimeout(ctx, docTablesTimeout)
	defer cancel()
	set, err := w.LocalDocPaths(rctx)
	if err != nil {
		log.Printf("[doc-table] belge listesi: %v", err)
		return nil
	}
	words := docWords(question)
	rank := func(p string) int {
		n := 2 * docNamed(words, strings.TrimSuffix(path.Base(p), path.Ext(p)))
		if rag.IsTableFile(p) {
			n++
		}
		return n
	}
	paths := make([]string, 0, len(set))
	for p := range set {
		paths = append(paths, p)
	}
	sort.Slice(paths, func(i, j int) bool {
		if a, b := rank(paths[i]), rank(paths[j]); a != b {
			return a > b
		}
		return paths[i] < paths[j]
	})
	if len(paths) > docRowsMaxPages {
		paths = paths[:docRowsMaxPages]
	}
	var out []docRowChunk
	for _, p := range paths {
		rec, err := w.ReadPage(rctx, wiki.LocalProject, wiki.LocalWikiName, p)
		if err != nil {
			log.Printf("[doc-table] belge okunamadı: %v", err)
			if memo != nil && ctx.Err() == nil {
				memo.done = true // bu turda ikinci kez beklenmez
			}
			return nil // eksik tabloyla "uyan satır yok" denmez
		}
		if rec != nil {
			out = append(out, docRowChunk{Title: rec.Title, URL: rec.URL, Path: p, Text: rec.Content})
		}
	}
	if memo != nil {
		memo.done, memo.chunks = true, out
	}
	return out
}

// docTextEmit — tabloya bakılıp satır yerine metinle cevaplanan soru.
func (s *Server) docTextEmit(ctx context.Context, emit func(string, any), r docTableResult) {
	emitGuidedContextStep(emit, "yüklenen belgeler · satır araması")
	emit("answer", map[string]any{"text": r.Text, "exchangeId": copilot.MetaFromContext(ctx).ExchangeID,
		"sources": docRowSources(r.Docs), "links": []guidedAnswerLink{}, "allowedLinks": []string{}})
}

// docPointerAsk — SAF: soru yalnız kaynağı gösteriyor ("envanterde var, oradan
// bak", "excel'e bak"); aranan şeyi söylemiyor.
func docPointerAsk(q string) bool {
	words := docWords(q)
	if len(words) == 0 || len(words) > 8 {
		return false
	}
	named := false
	for _, w := range words {
		switch {
		case docPointerFill[w]:
		case docAnyPrefix([]string{w}, []string{"envanter", "excel", "tablo", "dokuman", "belge", "liste", "dosya"}):
			named = true
		case strings.HasPrefix(w, "bak"), strings.HasPrefix(w, "ara"), strings.HasPrefix(w, "yukl"), strings.HasPrefix(w, "kontrol"):
		default:
			return false
		}
	}
	return named
}

var docPointerFill = map[string]bool{"var": true, "orada": true, "oradan": true, "oraya": true, "ordan": true, "orda": true, "burada": true,
	"bir": true, "de": true, "da": true, "den": true, "dan": true, "e": true, "a": true, "bu": true, "bunu": true, "onu": true, "bizim": true, "lutfen": true,
	"et": true, "zaten": true, "ki": true, "ya": true, "bilgi": true, "olan": true, "mevcut": true, "sunucu": true, "uygulama": true, "o": true}
