package api

// 2026-12-17 (prod dışa aktarımı): devam sorusunda model araç çağırmadan önceki
// cevabın sayılarıyla tablo yazdı. GERÇEK v2 handler'ı + sahte model + sahte araç.

import (
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	ungroundedDraft = "checkout p95 2.950 ms, p99 4.120 ms ve hata oranı %7,3."
	ungroundedFixed = "checkout p95 1.830 ms."
)

// ungroundedRun — servis konuşmada çözülü; ilk cevap turunda araç yok.
func ungroundedRun(t *testing.T, mode string, loop func(last string, n int) map[string]any, q string) (string, *verifyCapture, *stateRig) {
	t.Helper()
	loopFirstOff(t)
	setVerification(t, mode)
	vc := captureVerify(t)
	rg := newStateRig(t, loop, nil)
	return rg.ask(q, nil), vc, rg
}

// rereadLoop — önce araçsız draft; düzeltme notuna araç çağrısı, sonra fixed.
func rereadLoop(draft, fixed string) func(string, int) map[string]any {
	return func(last string, n int) map[string]any {
		if !strings.HasPrefix(last, "DÜZELTME:") {
			return answerMsg(draft)
		}
		if n == 0 {
			return toolCallMsg([2]string{"compare_periods", `{"service":"checkout"}`})
		}
		return answerMsg(fixed)
	}
}

func TestUngroundedAnswerIsReread(t *testing.T) {
	body, vc, rg := ungroundedRun(t, chstore.CosreVerifyEnforce, rereadLoop(ungroundedDraft, ungroundedFixed), enforceQ)
	got := v2AnswerText(body)
	if !strings.HasPrefix(got, ungroundedFixed) || strings.Contains(got, "2.950") || strings.Contains(got, "hiçbir telemetri aracı") {
		t.Fatalf("cevap: %q", got)
	}
	if !strings.Contains(body, chatUngroundedRetryLabel) || len(rg.tools.snapshot()) != 1 {
		t.Fatalf("adım / araç: %+v", rg.tools.snapshot())
	}
	if len(vc.rows) != 1 || !strings.Contains(vc.rows[0].Verify, " reread=1") {
		t.Fatalf("verify kolonu: %+v", vc.rows)
	}
	assertNoBareMismatch(t, body, "2.950 ms", "4.120 ms")
}

// Hak bir: ek turda da okumadan sayı yazarsa bugünkü işaretli cevap çıkar.
func TestUngroundedRetryOnce(t *testing.T) {
	body, _, rg := ungroundedRun(t, chstore.CosreVerifyEnforce, func(string, int) map[string]any { return answerMsg(ungroundedDraft) }, enforceQ)
	got := v2AnswerText(body)
	if strings.Count(body, chatUngroundedRetryLabel) != 1 || toolTurns(rg.llm) != 2 {
		t.Fatalf("model turu %d", toolTurns(rg.llm))
	}
	if !strings.Contains(got, "2.950 ms "+verifyUnverifiedNote) || strings.Contains(got, "hiçbir telemetri aracı") { // QA 2026-12-20 — satır kalktı
		t.Fatalf("cevap: %q", got)
	}
}

// Ek tur boş dönerse ilk cevap (işaretli) teslim edilir; boş cevap cümlesi yok.
func TestUngroundedRetryEmptyFallsBackToDraft(t *testing.T) {
	setToolTransport(t, chstore.CosreToolTransportV2)
	body, _, _ := ungroundedRun(t, chstore.CosreVerifyEnforce, func(last string, _ int) map[string]any {
		if strings.HasPrefix(last, "DÜZELTME:") {
			return answerMsg("")
		}
		return answerMsg(ungroundedDraft)
	}, enforceQ)
	got := v2AnswerText(body)
	if !strings.Contains(got, "2.950 ms "+verifyUnverifiedNote) || strings.Contains(got, "cevap yazamadı") || strings.Contains(got, "boş cevap") {
		t.Fatalf("cevap: %q", got)
	}
}

// Ek tur doğurmayan hâller: araç okumuş tur, tek ölçüm, gölge kip, özne yok.
func TestUngroundedRetrySkipped(t *testing.T) {
	plain := func(a string) func(string, int) map[string]any {
		return func(string, int) map[string]any { return answerMsg(a) }
	}
	for _, c := range []struct {
		name, mode string
		loop       func(string, int) map[string]any
		q          string
	}{
		{"araç okudu", chstore.CosreVerifyEnforce, enforceLoop(ungroundedDraft, "regen"), enforceQ},
		{"tek ölçüm", chstore.CosreVerifyEnforce, plain("checkout için istersen 25 trace daha çekeyim."), enforceQ},
		{"gölge", chstore.CosreVerifyShadow, plain(ungroundedDraft), enforceQ},
	} {
		t.Run(c.name, func(t *testing.T) {
			body, _, _ := ungroundedRun(t, c.mode, c.loop, c.q)
			if strings.Contains(body, chatUngroundedRetryLabel) {
				t.Fatalf("ek tur doğdu: %q", v2AnswerText(body))
			}
		})
	}
}

// QA 2026-12-19 — döngü-önce devam turu: model araç çağırmadan rakamsız
// telemetri iddiası yazdı ("deploy yok"); ≥2 ölçüm kapısına takılmadığı için
// "⚠ hiçbir telemetri aracı çağrılmadı" notuyla teslim ediliyordu. Şimdi tek
// ek tur aracı ister; ikinci kez de araçsız kalırsa tekrarlanan cevap teslim edilmez, veriyi
// sunucu okur (2027-01-02) ve model o okumanın üstüne yazar.
func TestNoToolFollowUpIsReread(t *testing.T) {
	for _, c := range []struct {
		name      string
		obeys     bool
		wantTools int
	}{{"araç çağırır", true, 3}, {"yine araçsız: sunucu okur", false, 3}} { // ilk turun penceresini sunucu okur (2027-01-02)
		t.Run(c.name, func(t *testing.T) {
			setLoopFirst(t, chstore.CosreLoopFirstAll)
			setVerification(t, chstore.CosreVerifyEnforce)
			rg := newStateRig(t, func(last string, n int) map[string]any {
				switch {
				case strings.HasPrefix(last, "DÜZELTME:") && c.obeys && n == 0:
					return toolCallMsg([2]string{"compare_periods", `{"service":"checkout"}`})
				case strings.HasPrefix(last, "DÜZELTME:") && c.obeys:
					return answerMsg("Son 24 saatte bir deploy var.")
				case strings.Contains(last, "deploy") || strings.HasPrefix(last, "DÜZELTME:"):
					return answerMsg("Son 1 saatte deploy yok.")
				case n == 0:
					return toolCallMsg([2]string{"compare_periods", `{"service":"checkout"}`})
				}
				return answerMsg("checkout sakin görünüyor.")
			}, nil)
			rg.ask("checkout son 1 saatte nasıl?", nil)
			body := rg.ask("deploy oldu mu?", nil)
			got := v2AnswerText(body)
			if strings.Count(body, chatUngroundedRetryLabel) != 1 {
				t.Fatalf("tek ek tur beklenirdi: %q", got)
			}
			if n := len(rg.tools.snapshot()); n != c.wantTools {
				t.Fatalf("araç sayısı %d, want %d", n, c.wantTools)
			}
			// QA 2026-12-20 (operatör kararı): ikinci kez araçsız kalan cevap da satırsız gider.
			if strings.Contains(got, "hiçbir telemetri aracı") || strings.Contains(got, "⚠ Kaynak:") {
				t.Fatalf("cevap: %q", got)
			}
			if !c.obeys && !strings.Contains(got, "deploy yok") {
				t.Fatalf("okuma sonrası cevap teslim edilmeli: %q", got)
			}
			if !c.obeys && strings.Count(body, chatServerReadLabel) != 1 {
				t.Fatalf("sunucu bir kez okumalı: %q", got)
			}
		})
	}
}
