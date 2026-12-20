package api

import (
	"fmt"
	"strings"
)

// chat_source_note.go — serbest tool döngüsünün KAYNAK KÜNYESİ
// (v0.10.29, Copilot denetimi bulgusu).
//
// ── KUSUR ───────────────────────────────────────────────────────────────
//
// Dört kademenin ÜÇÜ sunucu-üretimi bir künye taşıyordu:
//
//	guided → "Kaynak: servis RED özeti + baseline + …"
//	drawer → drawerSourceNote
//	RAG    → sources[] (doc/ref/chunk/score)
//	serbest döngü → HİÇBİR ŞEY (yalnız ⚙ çipleri)
//
// Yani deterministik atıf, modelin EN SERBEST olduğu ve en çok
// uydurabileceği yolda eksikti. Operatör iki kademeyi ayırt edemiyordu:
// birinde cevabın altında kaynak yazıyor, diğerinde hiçbir şey. Dipnotun
// YOKLUĞU "kaynak yok" değil "kaynak bilinmiyor" anlamına geliyordu ve
// bu ayrım hiçbir yerde anlatılmıyordu.
//
// ── ASIL DEĞER: SIFIR ARAÇ DURUMU ───────────────────────────────────────
//
// Denetimin daha sert bir bulgusu vardı: serbest döngüde model 0 tool
// çağırıp DOĞRUDAN cevap yazabiliyor ve o metin `answer` olarak
// yayınlanıyor. "En az bir tool çağrılmalı" kapısı yok; guided'ın
// ıskaladığı her soru bu yola düşüyor.
//
// Yani modele HİÇ veri gitmemişken sayı üretme fırsatı YAPISAL olarak
// açık — ve arayüzde bunu telemetriden gelen cevaptan ayıran hiçbir
// işaret yoktu. Bu künyenin en değerli hâli tool listelemek değil,
// LİSTENİN BOŞ olduğunu söylemek.
//
// ⚠ Bu bir kapı DEĞİL: model yine cevap veriyor. Kapı koymak ayrı bir
// karar (bazı sorular gerçekten telemetri istemiyor — "sen kimsin"
// v0.10.13'te tam da bu yüzden ayrı bir rotaya alınmıştı). Buradaki iş,
// operatörün AYIRT EDEBİLMESİ.

// chatSourceMaxNamed — künyede kaç araç adı yazılacak. Fazlası "+N".
// Bir cevabın altına on beş araç adı basmak, operatörün okumayacağı bir
// duvar olurdu (aynı gerekçe: engine_degraded.go joinUpTo).
const chatSourceMaxNamed = 6

// chatSourceNoteTR — serbest döngü cevabının kaynak künyesi.
//
// Saf: künye bir DOĞRULUK iddiası ve çalışan bir LLM'e bağlı olmadan
// test edilebilmeli.
func chatSourceNoteTR(tools []string) string {
	uniq := dedupePreserveOrder(tools)
	if len(uniq) == 0 {
		// QA 2026-12-20 (operatör kararı): "⚠ Kaynak: hiçbir telemetri aracı
		// çağrılmadı — …" satırı cevaptan KALKTI (selamlaşma / terim
		// açıklaması dahil her cevaba düşüyordu). Güvence araçsız devam
		// cevabının tek zorunlu yeniden okumasıdır (chat_ungrounded_retry.go
		// noToolTelemetryAnswer); o da araç çağırmazsa cevap satırsız gider.
		// "Araç çağrılmadı" kaydı (stop alanları, ai_calls / eval kolonları)
		// aynen.
		return ""
	}
	named := uniq
	extra := 0
	if len(named) > chatSourceMaxNamed {
		extra = len(named) - chatSourceMaxNamed
		named = named[:chatSourceMaxNamed]
	}
	s := "\n\nKaynak: " + strings.Join(named, ", ")
	if extra > 0 {
		s += fmt.Sprintf(" +%d", extra)
	}
	return s + fmt.Sprintf(" (%d araç)", len(uniq))
}

// dedupePreserveOrder — aynı araç birden çok turda çağrılabiliyor;
// künyede iki kez yazmak sayıyı da yanlış gösterirdi.
//
// SIRA korunuyor: modelin izlediği yol, operatöre soruşturmanın şeklini
// anlatıyor (önce list_services, sonra get_trace…). Alfabetik sıralamak
// o bilgiyi silerdi.
func dedupePreserveOrder(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// ── v0.10.1678 (operatör-bildirimi) — ÖN-GETİRME KÜNYEDE YOKTU ─────────────
//
// HTTP endpoint sorusu: chatOperationPrefetch döngüden önce araç adımları
// (operation_prefetch, operation_exceptions, trace_drill, cluster_compare…)
// yürüttü ve verisini konuşmaya sentetik tool çifti olarak tohumladı; model
// döngüde araç çağırmadan bu veriyle cevap yazdı. Künye yalnız DÖNGÜDE veri
// döndüren araçları sayıyordu (calledTools) → operatör 11 adım görürken cevabın
// altında "hiçbir telemetri aracı çağrılmadı". İkinci yanlış dal: döngüde araç
// çağrıldı ama hiçbiri veri döndürmedi → yine "hiç çağrılmadı".

// loopSourceNoteTR — SAF: serbest döngünün iki çıkışının (normal + tur tavanı)
// TEK künye kararı. prefetched: sunucunun döngüden önce tohumladığı, veri
// taşıyan adımlar (opPrefetch.seededTools); dataTools: döngüde veri döndüren
// araçlar; attempted: döngüde istenen (yürüyen + atlanan) çağrı sayısı.
// İlk argüman (takip turu mu) QA 2026-12-20'den beri kullanılmıyor: takip
// künyesi yalnız sıfır araçta farklıydı ve o satır kalktı.
func loopSourceNoteTR(_ bool, prefetched, dataTools []string, attempted int) string {
	tools := make([]string, 0, len(prefetched)+len(dataTools))
	tools = append(append(tools, prefetched...), dataTools...)
	if len(dedupePreserveOrder(tools)) == 0 && attempted > 0 {
		return fmt.Sprintf("\n\n⚠ Kaynak: %d araç çağrısı yapıldı ama hiçbiri kullanılabilir "+
			"veri döndürmedi — bu cevap canlı veriye dayanmıyor.", attempted)
	}
	return chatSourceNoteTR(tools)
}

// v0.10.2213 (operatör onayı 2026-11-15, endpoint cevabı yerleşimi) — v2'de
// "Kaynak: <araç adları> (N araç)" künyesi cevap METNİNE girmez: iç araç
// adları cevap içeriği değil. Aynı satır kapalı "Adımlar" bölümüne bağlam
// adımı olarak düşer. Uyarılı künye (⚠ veri döndürmedi) metinde KALIR —
// dürüstlük işaretidir ("araç çağrılmadı" satırı QA 2026-12-20'de kalktı).
//
// splitSourceNoteV2 — SAF: (metne eklenecek, adım etiketi).
func splitSourceNoteV2(note string, v2 bool) (inText, step string) {
	t := strings.TrimSpace(note)
	if !v2 || !strings.HasPrefix(t, "Kaynak: ") || strings.Contains(t, "\n") {
		return note, ""
	}
	return "", t
}
