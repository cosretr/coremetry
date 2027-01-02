package api

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
)

// Açık envanter sorusu (sunucu / IP / sütun adı, telemetri sözü yok) kaynak
// sormadan envantere gider; belirsiz soru eskisi gibi sorulur.
func TestInventoryDirectAsk(t *testing.T) {
	cols := append(docTableCols(invTables(t)), "Nöbetçi Grup", "Veritabanı", "İşletim Sistemi")
	for q, want := range map[string]bool{
		"lending ekibinin sunucularını listele":                                true,
		"Windows Server 2019 yüklü sunucuları listele":                         true,
		"prod olmayan, desteği mart 2027'den önce bitecek sunucular hangileri": true,
		"CPU'su 8'den fazla ve 32'den az olan sunucular":                       true,
		"loan-service hangi sunucularda çalışıyor?":                            true,
		"10.20.4.15 hangi uygulama?":                                           true,
		"FRAUDAPP hangi veritabanını kullanıyor, nöbetçi grubu kim?":           true,
		"ledger-service'in kritikliği ne, hangi ekip bakıyor?":                 true,

		"srv01 sunucusu hangi cluster'da": true,

		// canlı durum, olay ve pod soruları durağan tablodan cevaplanmaz
		"loan-service pod'ları hangi sunucuda çalışıyor": false,
		"loan-service hangi node sunucusunda":            false,
		"sunucu kaç kere restart oldu":                   false,
		"srv01 yeniden başladı mı sunucu":                false,
		"dün hangi sunucular kapandı":                    false,
		"10.20.4.15 kime bağlanıyor":                     false,
		"srv01 sunucusu çalışıyor mu":                    false,
		"srv01 sunucusu cevap vermiyor":                  false,

		"lending ekibi":                               false, // çıplak ad
		"lending ekibinin servisleri":                 false,
		"loan-service hangi ekipte":                   false, // katalog da cevaplar
		"srv01 sunucusunda cpu yüksek mi":             false,
		"srv01 sunucusu neden yavaş":                  false,
		"srv01 sunucusunda sorun var mı":              false,
		"srv01 sunucusunun durumu nasıl":              false,
		"CPU'su %80 üzerinde olan sunucular":          false,
		"10.20.4.15 adresinden gelen hatalı istekler": false,
		"son 1 saatte hangi sunucular hata verdi":     false,
		"sunucuya ajan nasıl kurulur":                 false,
		"sunucularda diski dolmak üzere olan var mı":  false,
		"telemetride srv01 sunucusu":                  false,
		"wikide srv01 sunucusu":                       false,
		"kritiklik nedir":                             false,
		"merhaba":                                     false,
	} {
		if got := inventoryDirectAsk(q, docTableNow, func() []string { return cols }); got != want {
			t.Errorf("%q: %v, beklenen %v", q, got, want)
		}
	}
}

func TestInventoryNoRowText(t *testing.T) {
	for _, c := range []struct {
		name string
		md   *chstore.ServiceMetadata
		err  error
		want string
	}{
		{"ekip var", &chstore.ServiceMetadata{OwnerTeam: "core", SRETeam: "core-sre"}, nil, "sahibi core, SRE ekibi core-sre"},
		{"ekip yazılmamış", &chstore.ServiceMetadata{}, nil, "ekip yazılı değil"},
		{"kayıt yok", nil, nil, "ekip yazılı değil"},
		{"okunamadı", nil, errors.New("x"), "okunamadı"},
	} {
		got := inventoryNoRowTR("ledger-service", []string{"Kritiklik"}, c.md, c.err)
		if !strings.Contains(got, "ledger-service için satır yok") || !strings.Contains(got, "Kritiklik") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q", c.name, got)
		}
	}
}

func TestInventoryDirectTier(t *testing.T) {
	st, _ := withIndexedWiki(t, nil)
	for _, c := range []docRowChunk{tableChunk(t, "Sunucu Envanteri.csv", serverCSV()), tableChunk(t, "Uygulama Envanteri.csv", appCSV)} {
		if err := wikiKB().IndexLocalDoc(context.Background(), c.Title, c.Text, ""); err != nil {
			t.Fatal(err)
		}
	}
	st.index = true
	prevClock, prevRows, prevMeta := chatStateNow, docRowChunksSeam, serviceOwnerSeam
	chatStateNow = func() time.Time { return docTableNow }
	docRowChunksSeam = docChunksFromWiki(st)
	serviceOwnerSeam = func(context.Context, string) (*chstore.ServiceMetadata, error) {
		return &chstore.ServiceMetadata{OwnerTeam: "core"}, nil
	}
	t.Cleanup(func() { chatStateNow, docRowChunksSeam, serviceOwnerSeam = prevClock, prevRows, prevMeta })
	s := guidedTestServer(t)
	svc := s.guidedServiceNames(context.Background())[0]
	run := func(ctx context.Context, q string) (string, bool) {
		ev, emit := collectEmit()
		h, _ := s.chatInventoryDirectTier(withSourceTurn(ctx, true), emit, []copilot.ChatMessage{{Role: "user", Text: q}}, wikiTierContext{})
		if !h {
			return "", false
		}
		txt, _ := answerOf(t, *ev)["text"].(string)
		return txt, true
	}
	if txt, h := run(v2Session(), "CPU'su 40'tan fazla olan sunucular"); !h || !strings.Contains(txt, "srv11") || strings.Contains(txt, "nerede arayayım") {
		t.Errorf("süzme doğrudan cevaplanmalı: %v %q", h, txt)
	}
	if txt, h := run(v2Session(), svc+" servisinin kritikliği ne, hangi ekip bakıyor?"); !h || !strings.Contains(txt, "satır yok") || !strings.Contains(txt, "sahibi core") {
		t.Errorf("envanterde olmayan servis katalogdan söylenmeli: %v %q", h, txt)
	}
	if _, h := run(v2Session(), "srv01 sunucusu neden yavaş"); h {
		t.Error("telemetri sorusu envantere gitmemeli")
	}
	if _, h := run(sessionCtx(), "CPU'su 40'tan fazla olan sunucular"); h {
		t.Error("v1 aynen")
	}
}
