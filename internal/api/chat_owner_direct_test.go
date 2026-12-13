package api

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/ai/aisurface"
	"github.com/cilcenk/coremetry/internal/rag"
)

// v0.10.2629 — prod kaydı: "<sunucu> sunucusu kime ait" sorusunda envanterde
// satır eşleşmişken kaynak soruldu. Dar istisna: sahiplik sorusu + envanter
// eşleşmesi + soruda bilinen takım / servis adı yok → envanterden cevap.
// 1942 kuralı ("önce sorsun") öteki her soruda aynen.
func TestInventoryOwnerDirectPure(t *testing.T) {
	teams := []string{"Payments-Core", "Ledger"}
	services := []string{"checkout", "payments", "order-api"}
	for _, c := range []struct {
		q    string
		want bool
	}{
		{"srvpay01 sunucusu kime ait?", true},
		{"srvpay01 kimin", true},
		{"SRVPAY01 SAHİBİ KİM", true},
		{"srvled01 sorumlusu kim?", true},
		{"srvord01 hangi takımın?", true},
		{"srvord01 hangi takimda", true},
		{"who is the owner of srvpay01", true},
		{"srvpay01 sunucusu nasıl?", false},                  // sahiplik sorusu değil
		{"srvpay01", false},                                  // çıplak ad
		{"order-api kime ait?", false},                       // bilinen servis: telemetri de cevaplayabilir
		{"Payments-Core takımı kimin sorumluluğunda", false}, // bilinen takım
		{"sahibinden.com sunucusu nasıl çalışıyor", false},   // ad belirteci
		{"owner-service gecikmesi nedir", false},             // ad belirteci
		{"pod ownerReferences nedir", false},                 // terim
		{"", false},
	} {
		if got := inventoryOwnerDirect(c.q, teams, services); got != c.want {
			t.Errorf("%q: %v, beklenen %v", c.q, got, c.want)
		}
	}
}

func TestOwnershipAskAnswersFromInventoryWithoutAsking(t *testing.T) {
	rg := newEntityDocRig(t)
	fr := rg.post(t, "srvpay01 sunucusu kime ait?")
	r := lastRow(t, rg.rows())
	got := lastAnswerText(fr)
	if r.Tier != aisurface.TierDocRows || !strings.Contains(got, "srvpay01") || strings.Contains(got, sourceAskHeadTR) {
		t.Fatalf("sahiplik sorusu envanterden cevaplanmalı: tier=%q surface=%q cevap=%q", r.Tier, r.Surface, got)
	}
	if !strings.Contains(r.Surface, routeOwnerDirect) {
		t.Errorf("rota kaydı %q olmalı: %q", routeOwnerDirect, r.Surface)
	}
	if p := rg.pending(t); p != nil {
		t.Errorf("bekleyen kaynak sorusu olmamalı: %+v", p)
	}
	answers := framesOf(fr, "answer")
	chips, _ := answers[len(answers)-1]["suggestions"].([]any)
	if len(chips) == 0 {
		t.Errorf("öteki kaynaklar çip olarak sunulmalı: %v", answers[len(answers)-1])
	}
	steps := false
	for _, f := range framesOf(fr, "step") {
		if l, _ := f["tool"].(string); l == ownerDirectStepTR {
			steps = true
		}
	}
	if !steps {
		t.Errorf("\"Nasıl cevapladım\" adımı nedeni yazmalı")
	}
}

// İstisnanın dışı: 1942 kuralı aynen — önce sorulur, satır basılmaz.
func TestOwnershipExceptionStaysNarrow(t *testing.T) {
	for _, q := range []string{
		"srvpay01 sunucusu nasıl?", // sahiplik sorusu değil
		"order-api kime ait?",      // bilinen servis adı
	} {
		rg := newEntityDocRig(t)
		fr := rg.post(t, q)
		r := lastRow(t, rg.rows())
		got := lastAnswerText(fr)
		if r.Tier != aisurface.TierClarify || !strings.Contains(got, sourceAskHeadTR) || strings.Contains(got, "PROD") {
			t.Errorf("%q: kaynak sorulmalıydı: tier=%q surface=%q cevap=%q", q, r.Tier, r.Surface, got)
		}
	}
}

// İstisna yalnız kaynak sorusunun sorulacağı noktada geçerli: kullanıcı bu
// konuşmada az önce telemetriyi seçtiyse o seçim önce gelir, envanter satırı
// basılmaz.
func TestOwnershipExceptionYieldsToRememberedChoice(t *testing.T) {
	rg := newEntityDocRig(t)
	rg.putChatCtx(t, ChatContext{SourceChoice: &chatSourceChoice{Kind: srcTelemetry, At: time.Now().Add(-5 * time.Minute).UnixNano()}})
	fr := rg.post(t, "srvpay01 sunucusu kime ait?")
	r := lastRow(t, rg.rows())
	if r.Tier == aisurface.TierDocRows || strings.Contains(r.Surface, routeOwnerDirect) || strings.Contains(lastAnswerText(fr), "Ortam: PROD") {
		t.Fatalf("hatırlanan telemetri seçimi önce gelmeli: tier=%q surface=%q cevap=%q", r.Tier, r.Surface, lastAnswerText(fr))
	}
}

// Envanter soruyu cevaplayabiliyorsa istisna: eşleşen satır dolu bir sahiplik
// sütunu taşımalı. Yalnız Cluster / Sunucu / Ortam taşıyan tablo "hangi ekipte"
// sorusunu cevaplayamaz (TestRoutingRegression'ın v0.10.2465 komşu vakası).
func TestRowsCarryOwner(t *testing.T) {
	row := func(kv ...string) docRowMatch {
		var r docRowMatch
		for i := 0; i+1 < len(kv); i += 2 {
			r.Cells = append(r.Cells, rag.TableCell{Key: kv[i], Val: kv[i+1]})
		}
		return r
	}
	for _, c := range []struct {
		name string
		rows []docRowMatch
		want bool
	}{
		{"takım sütunu", []docRowMatch{row("Takım", "Payments-Core", "Sunucu", "srvpay01")}, true},
		{"sorumlu ekip", []docRowMatch{row("Sunucu", "srvpay01", "Sorumlu Ekip", "Ledger")}, true},
		{"owner", []docRowMatch{row("Host", "srvpay01", "Owner", "ops")}, true},
		{"sahiplik sütunu boş", []docRowMatch{row("Takım", " ", "Sunucu", "srvpay01")}, false},
		{"sahiplik sütunu yok", []docRowMatch{row("Cluster", "c1ocp", "Sunucu", "srvc1ocp01", "Ortam", "PROD")}, false},
		{"satır yok", nil, false},
	} {
		if got := rowsCarryOwner(c.rows); got != c.want {
			t.Errorf("%s: %v, beklenen %v", c.name, got, c.want)
		}
	}
}
