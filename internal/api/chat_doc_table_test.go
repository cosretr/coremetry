package api

// Yüklü tablolarda tarih / sayı süzmesi ve iki tablonun ortak sütundan
// eşlenmesi. Adlar sentetik.

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/rag"
)

var docTableNow = time.Date(2027, 1, 2, 9, 0, 0, 0, time.UTC)

func tableChunk(t *testing.T, name, csv string) docRowChunk {
	t.Helper()
	text, err := rag.TableToText(name, []byte(csv))
	if err != nil {
		t.Fatal(err)
	}
	return docRowChunk{Title: name, Path: "/" + name, Text: text}
}

// serverCSV — 12 sunucu: ay başına bir destek bitişi (2027-01-15 … 2027-12-15).
func serverCSV() string {
	var b strings.Builder
	b.WriteString("Sunucu;IP;Uygulama Kodu;Ekip;Ortam;CPU;Destek Bitiş\n")
	for i := 1; i <= 12; i++ {
		app, team, env := "KRD", "Kredi", "PROD"
		if i%2 == 0 {
			app, team = "ODM", "Odeme"
		}
		if i%3 == 0 {
			env = "TEST"
		}
		fmt.Fprintf(&b, "srv%02d;10.1.0.%d;%s;%s;%s;%d;2027-%02d-15\n", i, i, app, team, env, i*4, i)
	}
	return b.String()
}

const appCSV = "Uygulama Kodu;Uygulama Adı;Ekip;Kritiklik;Servis\nKRD;Kredi Başvuru;Kredi;Yüksek;loan-service\nODM;Ödeme;Odeme;Orta;pay-service\nRPR;Rapor;Rapor;Düşük;report-service\n"

func invTables(t *testing.T) []*docTable {
	return buildDocTables([]docRowChunk{tableChunk(t, "Sunucu Envanteri.csv", serverCSV()), tableChunk(t, "Uygulama Envanteri.csv", appCSV)})
}

func firstCells(rows []docRowMatch) string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Cells[0].Val)
	}
	return strings.Join(out, ",")
}

func TestDocTableFilters(t *testing.T) {
	tb := invTables(t)
	for q, want := range map[string]string{
		"desteği mart 2027'den önce bitecek sunucular hangileri?":          "srv01,srv02",
		"destek süresi 2027-03-01 öncesi dolan sunucular":                  "srv01,srv02",
		"desteği 15.03.2027'den sonra 15.05.2027'den önce biten sunucular": "srv04",
		"desteği ekim ile aralık 2027 arasında bitecek sunucular":          "srv10,srv11,srv12",
		"desteği nisan sonuna kadar bitecek prod sunucular":                "srv01,srv02,srv04",
		"önümüzdeki 2 ay içinde desteği bitecek sunucular":                 "srv01,srv02",
		"mart 2027'de biten sunucular":                                     "srv03", // tek tarih sütunu, tablo konusu anıldı
		"CPU'su 40'tan fazla olan sunucular":                               "srv11,srv12",
		"CPU'su en az 40 olan sunucular":                                   "srv10,srv11,srv12",
		"CPU'su 8 ile 16 arasında olan sunucular":                          "srv02,srv03,srv04",
		"cpu'su 12'den az sunucular":                                       "srv01,srv02",
		// Değer öteki tabloda: servis → uygulama kodu → sunucu, sonra süzme.
		"loan-service'in desteği haziran 2027'den önce bitecek sunucuları": "srv01,srv03,srv05",
	} {
		res := docTableAsk(tb, q, nil, nil, docTableNow)
		if got := firstCells(res.Rows); got != want {
			t.Errorf("%q: %q, beklenen %q (metin %q)", q, got, want, res.Text)
			continue
		}
		if !strings.Contains(res.Rows[0].Note, "Süzme: ") {
			t.Errorf("%q: süzme görünmeli: %q", q, res.Rows[0].Note)
		}
	}
}

// Tablo sorusu olmayan sorular süzmeye girmez.
func TestDocTableIgnoresTelemetryQuestions(t *testing.T) {
	tb := invTables(t)
	for _, q := range []string{
		"p99'u 500 ms'den fazla olan servisler", "hata oranı %5'in üzerinde olan servisler", "mart ayında hata veren servisler",
		"CPU'su %80 üzerinde olan podlar", "bu ay kaç deploy oldu", "o aralıkta ne oldu", "istek sayısı 1000'den fazla olan endpointler",
	} {
		if res := docTableAsk(tb, q, nil, nil, docTableNow); len(res.Rows) > 0 || res.Text != "" {
			t.Errorf("%q: tablo süzmesi sayıldı: %q %+v", q, res.Text, firstCells(res.Rows))
		}
	}
}

func TestDocTableHonestText(t *testing.T) {
	tb := invTables(t)
	if r := docTableAsk(tb, "desteği 2026'dan önce bitecek sunucular", nil, nil, docTableNow); len(r.Rows) != 0 || !strings.Contains(r.Text, "uyan satır yok") || !strings.Contains(r.Text, "12 satıra bakıldı") {
		t.Errorf("uyan satır yok cevabı: %+v", r)
	}
	two := buildDocTables([]docRowChunk{tableChunk(t, "Sunucu.csv", "Sunucu;Destek Bitiş;Destek Başlangıç\nsrv1;2027-02-01;2024-02-01\n")})
	if r := docTableAsk(two, "desteği mart 2027'den önce olan sunucular", nil, nil, docTableNow); !strings.Contains(r.Text, "belirsiz") || !strings.Contains(r.Text, "Destek Başlangıç") {
		t.Errorf("sütun belirsizliği söylenmeli: %+v", r)
	}
	// Excel tarihi (seri sayısı) okunur ve cevapta tarih olarak görünür.
	xl := buildDocTables([]docRowChunk{tableChunk(t, "Sunucu.csv", "Sunucu;Destek Bitiş\nsrv1;46419\nsrv2;46600\n")})
	if r := docTableAsk(xl, "desteği mart 2027'den önce bitecek sunucular", nil, nil, docTableNow); firstCells(r.Rows) != "srv1" || docCell(r.Rows[0], "Destek Bitiş") != "2027-02-01" {
		t.Errorf("seri tarih: %+v", r)
	}
}

func TestDocTableJoin(t *testing.T) {
	sv := tableChunk(t, "Sunucu Envanteri.csv", serverCSV())
	ask := func(app, q string) docTableResult {
		ch := []docRowChunk{sv, tableChunk(t, "Uygulama Envanteri.csv", app)}
		base, vals := matchDocRows(ch, q, true)
		if len(base) != 1 {
			t.Fatalf("taban satır %d", len(base))
		}
		return docTableAsk(buildDocTables(ch), q, base, vals, docTableNow)
	}
	const q = "loan-service hangi sunucularda çalışıyor?"
	r := ask(appCSV, q)
	if firstCells(r.Rows) != "srv01,srv03,srv05,srv07,srv09,srv11" || !strings.Contains(r.Rows[0].Note, "Uygulama Kodu sütunundan (KRD)") {
		t.Errorf("eşleme: %q %q", firstCells(r.Rows), r.Rows[0].Note)
	}
	// Kendi tablosundaki sütun sorulduysa eşleme yok.
	if r := ask(appCSV, "loan-service ekibi kim?"); len(r.Rows) != 0 || r.Text != "" {
		t.Errorf("eşleme gereksiz: %+v", r)
	}
	// Ortak sütun yalnız Ekip ve tekil değil: yanlış eşleme yerine gerekçe.
	r = ask("Servis;Ekip\nloan-service;Kredi\nlimit-service;Kredi\n", q)
	if firstCells(r.Rows) != "loan-service" || !strings.Contains(r.Rows[0].Note, "eşleme yapılmadı") {
		t.Errorf("tekil olmayan sütun: %q %q", firstCells(r.Rows), r.Rows[0].Note)
	}
	// İki geçerli anahtar farklı satır veriyor ve hiçbiri kimlik adlı değil.
	r = ask("Servis;Ekip;Ortam\nloan-service;Kredi;TEST\npay-service;Odeme;PROD\n", q)
	if firstCells(r.Rows) != "loan-service" || !strings.Contains(r.Rows[0].Note, "birden çok sütunla") {
		t.Errorf("belirsiz anahtar: %q %q", firstCells(r.Rows), r.Rows[0].Note)
	}
	if md := docRowsMarkdown(nil, r.Rows); !strings.Contains(md, "birden çok sütunla") {
		t.Error("gerekçe cevapta görünmeli")
	}
}

func TestDocTableRowCapAndSpeed(t *testing.T) {
	var b strings.Builder
	b.WriteString("Sunucu;Ortam;Destek Bitiş\n")
	for i := 0; i < 20000; i++ {
		fmt.Fprintf(&b, "srv%05d;PROD;2027-%02d-15\n", i, i%12+1)
	}
	tb := buildDocTables([]docRowChunk{tableChunk(t, "Sunucu.csv", b.String())})
	at := time.Now()
	r := docTableAsk(tb, "desteği mart 2027'den önce bitecek sunucular", nil, nil, docTableNow)
	if len(r.Rows) != docRowsMax || !strings.Contains(r.Rows[0].Note, "3334 tanesi") || !strings.Contains(r.Rows[0].Note, "İlk 200") {
		t.Errorf("tavan: %d %q", len(r.Rows), r.Rows[0].Note)
	}
	t.Logf("20.000 satır: %s", time.Since(at))
	if d := time.Since(at); d > docTablesTimeout {
		t.Errorf("süre %s", d)
	}
}

func TestDocPointerAsk(t *testing.T) {
	for q, want := range map[string]bool{"envanterde var, oradan bak": true, "excel'e bak": true, "yüklediğim tabloya bak": true,
		"envanterde loan-service var mı": false, "oradan bak": false, "log listesi": false} {
		if docPointerAsk(q) != want {
			t.Errorf("%q: %v beklenirdi", q, want)
		}
	}
}

// Kademe uçtan uca (gerçek wiki servisi, sahte depo): v2'de süzme ve takip
// sorusu; v1'de davranış aynı.
func TestDocTableTier(t *testing.T) {
	st, _ := withIndexedWiki(t, nil)
	for _, c := range []docRowChunk{tableChunk(t, "Sunucu Envanteri.csv", serverCSV()), tableChunk(t, "Uygulama Envanteri.csv", appCSV)} {
		if err := wikiKB().IndexLocalDoc(context.Background(), c.Title, c.Text, ""); err != nil {
			t.Fatal(err)
		}
	}
	st.index = true
	prevClock := chatStateNow
	chatStateNow = func() time.Time { return docTableNow }
	t.Cleanup(func() { chatStateNow = prevClock })
	s := guidedTestServer(t)
	prev := docRowChunksSeam
	docRowChunksSeam = docChunksFromWiki(st)
	t.Cleanup(func() { docRowChunksSeam = prev })
	run := func(ctx context.Context, strict bool, qs ...string) (string, bool) {
		ev, emit := collectEmit()
		var msgs []copilot.ChatMessage
		for i, q := range qs {
			if i > 0 {
				msgs = append(msgs, copilot.ChatMessage{Role: "assistant", Text: "Böyle bir liste tutulmuyor."})
			}
			msgs = append(msgs, copilot.ChatMessage{Role: "user", Text: q})
		}
		h, _ := s.docRowsAnswer(ctx, emit, msgs, strict)
		if !h {
			return "", false
		}
		txt, _ := answerOf(t, *ev)["text"].(string)
		return txt, true
	}
	const q = "desteği mart 2027'den önce bitecek sunucular hangileri?"
	for _, x := range []string{q, "loan-service hangi sunucularda çalışıyor?"} {
		if isServiceHealthAsk(x) || explicitTelemetryAsk(x) || liveServiceTelemetryAsk(x, []string{"loan-service"}, nil) {
			t.Errorf("%q telemetriye zorlanıyor, tablo kademesi hiç koşmaz", x)
		}
	}
	v2 := withDocsConfirmed(v2Session())
	if txt, h := run(v2, true, q); !h || !strings.Contains(txt, "srv02") || strings.Contains(txt, "srv03") {
		t.Errorf("v2 süzme: %v %q", h, txt)
	}
	if txt, h := run(v2Session(), true, q, "envanterde var, oradan bak"); !h || !strings.Contains(txt, "srv01") || strings.Contains(txt, "srv03") {
		t.Errorf("takip: %v %q", h, txt)
	}
	if txt, h := run(v2, true, "loan-service hangi sunucularda çalışıyor?"); !h || !strings.Contains(txt, "srv11") || strings.Contains(txt, "srv02") {
		t.Errorf("v2 eşleme: %v %q", h, txt)
	}
	if _, h := run(withDocsConfirmed(sessionCtx()), true, q); h {
		t.Error("v1: süzme yok")
	}
}

// versionCSV — ürün sürümü yıl taşıyan, destek bitişi 2027–2028 olan envanter.
const versionCSV = "Sunucu;Ortam;İşletim Sistemi;CPU;Destek Bitiş\n" +
	"app1;PROD;Windows Server 2019;8;2027-01-15\napp2;TEST;Windows Server 2022;16;2027-03-15\n" +
	"app3;PROD;Red Hat 8;32;2027-04-15\napp4;UAT;Windows Server 2019;16;2028-02-15\napp5;PROD;Red Hat 8;12;2029-02-15\n"

func TestDocTableFilterMeansWhatWasAsked(t *testing.T) {
	tb := buildDocTables([]docRowChunk{tableChunk(t, "Sunucu Envanteri.csv", versionCSV)})
	for q, want := range map[string]string{
		// olumsuzluk
		"prod olmayan, desteği mayıs 2027'den önce bitecek sunucular":     "app2",
		"desteği mayıs 2027'den önce bitecek sunucular, prod hariç":       "app2",
		"prod ve test hariç, desteği 2028'de bitecek sunucular":           "app4",
		"desteği mart 2027'den önce bitmeyecek sunucular":                 "app2,app3,app4,app5",
		"desteği 2027'de bitmeyecek sunucular":                            "app4,app5",
		"desteği 2027 dışında bitecek sunucular":                          "app4,app5",
		"desteği mart 2027'den önce bitmiş sunucular":                     "app1",
		"CPU'su 12'den fazla olmayan sunucular":                           "app1,app5",
		"desteği mayıs 2027'den önce bitecek Windows Server 2019 olanlar": "app1",
		// sayılan dönemler
		"2027 ve 2028'de desteği bitecek sunucular":                         "app1,app2,app3,app4",
		"desteği mart veya nisan 2027'de bitecek sunucular":                 "app2,app3",
		"desteği ocak, mart ve nisan 2027'de bitecek sunucular":             "app1,app2,app3",
		"desteği şubat 2027'den önce veya 2028'den sonra bitecek sunucular": "app1,app5",
		// aralıklar
		"desteği ocak ile mart 2028 arasında bitecek sunucular":     "app4",
		"desteği kasım ile mart arasında bitecek sunucular":         "app4",
		"desteği kasım 2027 ile mart arasında bitecek sunucular":    "app4",
		"desteği mart 2027'den mart 2028'e kadar bitecek sunucular": "app2,app3,app4",
		"desteği mart 2027 sonundan önce bitecek sunucular":         "app1,app2",
		"desteği nisan 2027 başından önce bitecek sunucular":        "app1,app2",
		"desteği 2027 sonundan sonra bitecek sunucular":             "app4,app5",
		"desteği 2027'nin ilk çeyreğinde bitecek sunucular":         "app1,app2",
		"desteği 2027'nin ikinci çeyreğinde bitecek sunucular":      "app3",
		"desteği 2028'in ilk yarısında bitecek sunucular":           "app4",
		"desteği gelecek yıl şubat ayında bitecek sunucular":        "app4",
		// birden çok sayı sınırı
		"CPU'su 8'den fazla ve 32'den az olan sunucular":    "app2,app4,app5",
		"CPU'su 12'den az veya 16'dan fazla olan sunucular": "app1,app3",
	} {
		r := docTableAsk(tb, q, nil, nil, docTableNow)
		if got := firstCells(r.Rows); got != want {
			t.Errorf("%q: %q, beklenen %q (metin %q)", q, got, want, r.Text)
		}
	}
	for q, want := range map[string]string{
		"desteği 2027'nin ilk 3 ayında bitecek sunucular":                "çeviremedim",
		"desteği 2027 sonunda bitecek sunucular":                         "çeviremedim",
		"desteği mart 2027'den önce ve 2028'den sonra bitecek sunucular": "birlikte sağlanamıyor",
		"desteği mayıs 2027'den önce bitecek, yedeklenmeyen sunucular":   "çıkaramadım",
	} {
		if r := docTableAsk(tb, q, nil, nil, docTableNow); len(r.Rows) > 0 || !strings.Contains(r.Text, want) {
			t.Errorf("%q: satır %q metin %q", q, firstCells(r.Rows), r.Text)
		}
	}
}

// Ürün sürümü tarih değildir; destek bitişini sormayan tarih destek sütununu
// süzmez ve değer aramasının satırları kalır.
func TestDocTableDatesNeedTheirColumn(t *testing.T) {
	ch := []docRowChunk{tableChunk(t, "Sunucu Envanteri.csv", versionCSV)}
	tb := buildDocTables(ch)
	for _, q := range []string{"Windows Server 2019 sunucuları listele", "Windows Server 2022 yüklü kaç sunucu var?", "Windows Server 2019 desteği bitecek sunucular",
		"bu ay hangi sunucular yeniden başladı", "bu ay sunucu maliyeti ne kadar", "gelecek ay sunucu bakımı ne zaman", "2027 yılında sunucuları kim taşıyacak"} {
		base, vals := matchDocRows(ch, q, true)
		if r := docTableAsk(tb, q, base, vals, docTableNow); r.Text != "" || len(r.Rows) > 0 {
			t.Errorf("%q: süzüldü: %q %q", q, firstCells(r.Rows), r.Text)
		}
	}
	if b, _ := docBounds("Windows Server 2019 sunucuları listele", docTableNow); len(b) != 0 {
		t.Errorf("sürüm yılı sınır sayıldı: %+v", b)
	}
	base, vals := matchDocRows(ch, "PROD olmayan sunucular", false)
	if len(base) == 0 {
		t.Fatal("değer araması boş")
	}
	if r := docTableAsk(tb, "PROD olmayan sunucular", base, vals, docTableNow); firstCells(r.Rows) != "app2,app4" {
		t.Errorf("sınırsız olumsuzluk: %q %q", firstCells(r.Rows), r.Text)
	}
	other := buildDocTables([]docRowChunk{tableChunk(t, "Uygulama.csv", "Uygulama;Ürün;Destek Bitiş\na;Forms 2026;2027-02-01\n")})
	if r := docTableAsk(other, "Forms 2026 desteği mart 2027'den önce bitecek uygulamalar", nil, nil, docTableNow); firstCells(r.Rows) != "a" {
		t.Errorf("hücredeki sürüm: %+v", r)
	}
}
