// v0.9.632 — trace çözümlemesi TEK YERDE.
//
// Operator-reported (prod, v0.9.631): Tempo fallback bir trace bulup
// waterfall'ı çizdiği hâlde "Explain trace" HTTP 404 "trace not found"
// veriyor.
//
// Sebep bugünün tekrar eden sınıfı: kural iki yere bölünmüş ve ayrışmış.
// /api/traces/{id} handler'ı ClickHouse ıskalayınca Tempo'ya düşüyordu
// (api.go, "CH miss → Tempo fallback"); explain girdisini kuran
// buildTraceExplainInput ise DOĞRUDAN s.store.GetTrace çağırıyordu.
// Coremetry trace'i örneklemeyle dışarıda bıraktıysa CH'de sıfır span
// var — detay sayfası Tempo'dan okuyup 62 span gösteriyor, explain aynı
// trace için "yok" diyor.
//
// Aynı boşluk BEŞ çağrı yerinde vardı: explain, trace paylaşım linki
// üretimi, paylaşılan snapshot görüntüleyici, span-detay ve trace
// karşılaştırma. Hepsi Tempo-only bir trace'te 404 veriyordu.
//
// NEREYE UYGULANMAZ: internal/api/tempo.go'daki iki handler. Onlar
// Grafana'nın Tempo datasource'una Tempo API'si SUNUYOR — oradan yine
// Tempo'ya düşmek döngü olurdu.
package api

import (
	"context"
	"log"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Trace kaynağı — UI "source" rozetinde ve loglarda görünen değerler.
const (
	traceSourceCH    = "clickhouse"
	traceSourceTempo = "tempo"
	// traceSourceAllReplicas — v0.10.810: Distributed okuma 0 span döndü,
	// spanlar clusterAllReplicas ile TÜM replikalardan toplandı (replika
	// ıraksaması). FE PROVENANCE çipi + Replika kartına bağlantı.
	traceSourceAllReplicas = "clickhouse_all_replicas"
)

// resolveTraceSpans — bir trace'in span'lerini ClickHouse'tan, orada
// yoksa harici Tempo'dan getirir.
//
// Dönen source çağıranın UI'a taşıdığı rozet. Boş dilim + nil hata
// "trace gerçekten yok" demek; çağıran 404'ünü ondan sonra verir.
//
// Tempo hatası isteği DÜŞÜRMEZ: operatör fallback olmasaydı ne
// görecekse onu görür (boş sonuç) ve bir [tempo] satırı yanlış
// yapılandırmayı işaret eder. Bu davranış api.go'daki özgün fallback'in
// aynısı — çıkarma işlemi, davranış değişikliği değil.
// tempoFirstBudget — Tempo'ya ÖNCE bakarken tanınan süre.
//
// Operatör kararı (v0.9.632): "bir trace'i trace_id ile sorduğumda önce
// Tempo'ya baksın". Gerekçesi sağlam — Coremetry örneklemeyle trace'leri
// dışarıda bırakabiliyor, Tempo ise tam saklıyor; elinde bir trace_id
// varken TAM trace'i istersin, örneklemeden sağ kalan parçasını değil.
//
// Bedeli: artık HER trace açılışı harici bir HTTP turuna bağlı. Bütçe
// bunu sınırlıyor — Tempo bu süre içinde cevap vermezse ClickHouse'a
// düşülür ve operatör bugünkü davranışı görür. Yani Tempo yavaşladığında
// trace görüntüleme YAVAŞLAR ama DURMAZ.
//
// 3sn: iç ağdaki bir Tempo için bolca yeterli, insan algısının
// "takıldı" eşiğinin altında.
const tempoFirstBudget = 3 * time.Second

// resolveTraceSpans — bir trace'in span'lerini getirir.
//
// SIRA (v0.9.632, operatör kararı): önce Tempo, sonra ClickHouse.
// Tempo yapılandırılmamışsa, bütçeyi aşarsa, hata verirse ya da trace'i
// bulamazsa ClickHouse'a düşülür.
//
// Dönen source çağıranın UI'a taşıdığı rozet. Boş dilim + nil hata
// "trace hiçbir yerde yok" demek; çağıran 404'ünü ondan sonra verir.
//
// Tempo hatası isteği DÜŞÜRMEZ: operatör fallback olmasaydı ne
// görecekse onu görür ve bir [tempo] satırı yanlış yapılandırmayı
// işaret eder.
func (s *Server) resolveTraceSpans(ctx context.Context, id string) ([]chstore.SpanRow, string, error) {
	return s.resolveTraceSpansNear(ctx, id, time.Time{})
}

// resolveTraceSpansNear — v0.10.1889 (Log Search 3.6): aynı sıra; CH
// yolunda log zamanı ipucu (`hint`, sıfır = yok) kademeli pencere
// aramasından önce ±1 sa dener (chstore.GetTraceNear). Tempo yolu ipucunu
// kullanmaz.
func (s *Server) resolveTraceSpansNear(ctx context.Context, id string, hint time.Time) ([]chstore.SpanRow, string, error) {
	r, src, err := s.resolveTraceReadNear(ctx, id, hint)
	return r.Spans, src, err
}

// resolveTraceReadNear — v0.10.2544: aynı sıra + kısmi künye. CH yolu çok
// büyük trace'i kısmi okur (chstore.GetTraceNearRead); Tempo tam trace
// döndürürse kırpma okuma SONRASI yapılır (chstore.TrimTraceSpans) —
// en azından gövde ve analiz sınırlı kalır.
//
// v0.10.2549 — aynı süreçte aynı trace için eşzamanlı çağrılar TEK okumaya
// birleşir ve sonuç kısa süre bellekte tutulur (trace_read_memo.go). Sıra
// (Tempo → CH) değişmez; okumanın kendisi resolveTraceReadNearUncached.
func (s *Server) resolveTraceReadNear(ctx context.Context, id string, hint time.Time) (chstore.TraceRead, string, error) {
	return s.traceReadMemo().get(ctx, id, func(rctx context.Context) (chstore.TraceRead, string, error) {
		return s.resolveTraceReadNearUncached(rctx, id, hint)
	})
}

// traceReadNearSeam — TEST DİKİŞİ (prod'da nil): Tempo/CH okumasının yerine
// sayaçlı sahte okuyucu (trace_read_memo_test.go).
var traceReadNearSeam func(ctx context.Context, id string, hint time.Time) (chstore.TraceRead, string, error)

// resolveTraceReadNearUncached — Tempo-önce okumanın kendisi (bellek yok).
func (s *Server) resolveTraceReadNearUncached(ctx context.Context, id string, hint time.Time) (chstore.TraceRead, string, error) {
	if traceReadNearSeam != nil {
		return traceReadNearSeam(ctx, id, hint)
	}
	if s.tempo != nil && s.tempo.Configured() {
		tctx, cancel := context.WithTimeout(ctx, tempoFirstBudget)
		tspans, terr := s.tempo.LookupTrace(tctx, id)
		cancel()
		switch {
		case terr != nil:
			// Bütçe aşımı da buraya düşer — ClickHouse'a devam.
			log.Printf("[tempo] lookup %q: %v — ClickHouse'a düşülüyor", id, terr)
		case len(tspans) > 0:
			// v0.10.2552 (operator-reported) — Tempo boş değil ama EKSİK olabilir: prod'da ~843 bin
			// span'lik trace için Tempo 4 span döndürdü ve sayfa o 4 span'i gösterdi (ClickHouse
			// toplamı biliyordu). "Önce Tempo" kuralının gerekçesi eksiksizlikti (ClickHouse
			// örnekler, Tempo tam saklar); Tempo ClickHouse'un bildiğinden AZ span getirdiyse
			// gerekçe tersine döner ve ClickHouse okunur. ClickHouse okuması düşerse ya da daha
			// azını getirirse Tempo sonucu aynen kullanılır.
			if r, ok := s.clickHouseIfMoreComplete(ctx, id, hint, len(tspans)); ok {
				return r, traceSourceCH, nil
			}
			spans, partial := chstore.TrimTraceSpans(tspans)
			if partial != nil {
				log.Printf("[trace] %s Tempo'dan %d span — kısmi kırpıldı (%d gösteriliyor)", id, partial.Total, partial.Shown)
			}
			return chstore.TraceRead{Spans: spans, Partial: partial}, traceSourceTempo, nil
		}
	}
	r, err := s.store.GetTraceNearRead(ctx, id, hint)
	if err != nil {
		return chstore.TraceRead{}, "", err
	}
	return r, traceSourceCH, nil
}

// clickHouseIfMoreComplete — Tempo `tempoN` span getirdi; ClickHouse daha fazlasını biliyorsa
// (trace_summary_5m toplamı) ve okuyabiliyorsa onun okumasını döndürür. Ek bedel: Tempo'dan
// gelen her trace'te tek MV toplam okuması (pencere sınırlı, saniyenin altında).
func (s *Server) clickHouseIfMoreComplete(ctx context.Context, id string, hint time.Time, tempoN int) (chstore.TraceRead, bool) {
	if s == nil || s.store == nil {
		return chstore.TraceRead{}, false
	}
	st, ok := s.store.GetTraceAggregateStub(ctx, id)
	if !ok || !tempoLooksIncomplete(tempoN, st.SpanCount) {
		return chstore.TraceRead{}, false
	}
	r, err := s.store.GetTraceNearRead(ctx, id, hint)
	if err != nil {
		log.Printf("[trace] %s Tempo %d span, ClickHouse toplamı %d ama ClickHouse okunamadı (%v) — Tempo sonucu kullanıldı", id, tempoN, st.SpanCount, err)
		return chstore.TraceRead{}, false
	}
	if known := traceReadKnownSpans(r); known <= uint64(tempoN) {
		log.Printf("[trace] %s Tempo %d span, ClickHouse toplamı %d ama okunan %d — Tempo sonucu kullanıldı", id, tempoN, st.SpanCount, known)
		return chstore.TraceRead{}, false
	}
	log.Printf("[trace] %s Tempo yalnız %d span döndürdü, ClickHouse toplamı %d — ClickHouse kullanıldı", id, tempoN, st.SpanCount)
	return r, true
}

// tempoLooksIncomplete — SAF: ClickHouse'un bildiği toplam Tempo'nun getirdiğinden fazla mı.
func tempoLooksIncomplete(tempoN int, chTotal uint64) bool {
	return tempoN >= 0 && chTotal > uint64(tempoN)
}

// traceReadKnownSpans — SAF: okumanın temsil ettiği span sayısı (kısmi okumada toplam, yoksa
// okunan span sayısı).
func traceReadKnownSpans(r chstore.TraceRead) uint64 {
	n := uint64(len(r.Spans))
	if r.Partial != nil && r.Partial.Total > n {
		n = r.Partial.Total
	}
	return n
}
