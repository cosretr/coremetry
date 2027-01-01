package chstore

// 2027-01-01 — Problem metni düz cümle; ekran cümle ayrıştırmaz, Facts okur.

import (
	"math"
	"strings"
	"testing"
)

func TestEngineDescriptionPlain(t *testing.T) {
	cases := []struct {
		name string
		f    EngineFacts
		want []string
	}{
		{"hata", EngineFacts{Unit: "%", Now: 23, Peak: 23, Normal: 0.3, NormalKnown: true, FailedPeak: 41000, Root: "orders", RootSure: true, Cause: "yeni sürüm kurulduktan sonra başladı", LoadTimes: 3.9},
			[]string{"Normali %0,3, en yüksek %23.", "En kötü dakikada 41.000 istek başarısız oldu.", "Aynı anda istek sayısı yaklaşık 4 katına çıktı.", "Sorunun çıktığı yer: orders.", "Nedeni: yeni sürüm kurulduktan sonra başladı."}},
		{"yavaş", EngineFacts{Unit: "ms", Peak: 1800, Normal: 20, NormalKnown: true, Affected: []string{"a", "b"}, AffectedCount: 6},
			[]string{"Yanıt 20 ms yerine 1,8 sn.", "Nedeni henüz belli değil.", "Etkilenen: a, b ve 4 tane daha"}},
		{"normali bilinmiyor", EngineFacts{Unit: "%", Peak: 40, Root: "orders-db"},
			[]string{"En yüksek %40. Normal değeri bilinmiyor.", "Sorunun çıktığı yer büyük olasılıkla orders-db.", "Nedeni henüz belli değil."}},
	}
	for _, c := range cases {
		c.f.Entity = "svc:orders"
		desc := EngineDescription("başlık", "P2", "etkisi sınırlı", c.f)
		p := Problem{RuleID: "pm:error", Severity: "critical", Description: desc}
		want := strings.Join(append(append([]string{"başlık"}, c.want...), "Öncelik P2: etkisi sınırlı"), "\n")
		if got := EnginePlainDescription(p); got != want {
			t.Errorf("%s:\n%s\nbeklenen\n%s", c.name, got, want)
		}
		if attachEngineFacts(&p); p.Facts == nil || p.Facts.Peak != c.f.Peak || p.Facts.Cause != c.f.Cause || p.Description != desc {
			t.Errorf("%s: alanlar %+v", c.name, p.Facts)
		}
		for _, bad := range []string{"eşi", "güven", "varlık", "iş yükü", "svc:"} {
			if strings.Contains(EnginePlainDescription(p), bad) {
				t.Errorf("%s: %q görünür metinde", c.name, bad)
			}
		}
	}
}

func TestEngineDescriptionClose(t *testing.T) {
	past := func(s string) string { return strings.Replace(s, "veriyor", "verdi", 1) }
	p := Problem{RuleID: "pm:error", Status: "resolved",
		Description: EngineCloseDescription(EngineDescription("a hata veriyor", "P1", "x", EngineFacts{Entity: "svc:a"}), past, EngineClosedOff)}
	f, ok := ParseEngineFacts(p.Description)
	if !ok || f.Closed != EngineClosedOff || f.Entity != "svc:a" || !EngineQuietClosed(p) || !strings.HasPrefix(p.Description, "a hata verdi\n") || EngineRowPriority(p) != "P1" {
		t.Errorf("%+v\n%s", f, p.Description)
	}
}

// v1.0.51 ve öncesinin satırı okunur kalır: kimlik bulunur, alan uydurulmaz.
func TestEngineFactsOldRow(t *testing.T) {
	p := Problem{RuleID: "pm:slow", Description: "orders servisi yavaşladı\nKök neden: orders (güven zayıf)\nÖncelik P2: çok istek\nVarlık: svc:orders"}
	if attachEngineFacts(&p); p.Facts != nil || EngineRowEntity(p) != "svc:orders" || EngineRowPriority(p) != "P2" {
		t.Errorf("%+v %q", p.Facts, EngineRowEntity(p))
	}
	// Ölçülemeyen sayı kimliği düşürmez.
	if f, _ := ParseEngineFacts(EngineDescription("t", "P2", "x", EngineFacts{Entity: "svc:b", Peak: math.NaN()})); f.Entity != "svc:b" {
		t.Errorf("%+v", f)
	}
}
