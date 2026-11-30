package bizcodes

// v0.10.2514 — iş kodları sözlüğü: ayrıştırma, doğrulama, tavan, büyük/küçük
// harf duyarsız eşleme, merge / replace, kalıcılık gidiş-dönüşü.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

type memStore struct {
	m     map[string][]byte
	puts  int
	fail  error
	reads int
}

func newMem() *memStore { return &memStore{m: map[string][]byte{}} }

func (s *memStore) GetSetting(_ context.Context, k string) ([]byte, error) {
	s.reads++
	return s.m[k], nil
}

func (s *memStore) PutSetting(_ context.Context, k string, v []byte) error {
	if s.fail != nil {
		return s.fail
	}
	s.m[k] = append([]byte(nil), v...)
	s.puts++
	return nil
}

func TestParseKind(t *testing.T) {
	for in, want := range map[string]Kind{"channel": Channel, " Kanal ": Channel, "FUNCTION": Function, "fonksiyon": Function} {
		if k, ok := ParseKind(in); !ok || k != want {
			t.Errorf("%q → %q %v", in, k, ok)
		}
	}
	if _, ok := ParseKind("op"); ok {
		t.Error("bilinmeyen tür kabul edilmemeli")
	}
}

func TestNormalizeValidate(t *testing.T) {
	ok, err := Normalize(Entry{Kind: "kanal", Code: "  MOB ", Name: " Mobil ", Note: " n "})
	if err != nil || ok != (Entry{Kind: Channel, Code: "MOB", Name: "Mobil", Note: "n"}) {
		t.Fatalf("%+v %v", ok, err)
	}
	bad := []Entry{
		{Kind: "x", Code: "A", Name: "B"},
		{Kind: Channel, Code: " ", Name: "B"},
		{Kind: Channel, Code: "A", Name: ""},
		{Kind: Channel, Code: strings.Repeat("A", MaxCodeRunes+1), Name: "B"},
		{Kind: Channel, Code: "A", Name: strings.Repeat("Ş", MaxNameRunes+1)},
		{Kind: Channel, Code: "A", Name: "B", Note: strings.Repeat("n", MaxNoteRunes+1)},
		{Kind: Channel, Code: "A\tB", Name: "B"},
	}
	for _, e := range bad {
		if _, err := Normalize(e); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v kabul edilmemeli (%v)", e, err)
		}
	}
	// sınırda kabul (rune sayısı, bayt değil)
	if _, err := Normalize(Entry{Kind: Function, Code: "FN1024", Name: strings.Repeat("Ş", MaxNameRunes)}); err != nil {
		t.Fatal(err)
	}
}

func TestParseImport(t *testing.T) {
	text := string(rune(0xFEFF)) + "kind,code,name,note\r\n" +
		"kanal,MOB,Mobil\n" +
		"\n# yorum satırı\n" +
		"fonksiyon\tFN1024\tSipariş Oluşturma\tönemli\n" +
		"function;FN2048;İade\n" +
		`function,FN4096,"Ödeme, iade"` + "\n" +
		"channel,mob,Mobil 2\n" +
		"region,EU,Avrupa\n" +
		"channel,WEB\n" +
		"channel,A,B,C,D\n"
	lines := ParseImport(text)
	if len(lines) != 8 {
		t.Fatalf("satır sayısı %d: %+v", len(lines), lines)
	}
	if l := lines[0]; l.Line != 2 || l.Kind != Channel || l.Code != "MOB" || l.Name != "Mobil" || l.HasNote || l.Error != "" {
		t.Fatalf("csv: %+v", l)
	}
	if l := lines[1]; l.Kind != Function || l.Code != "FN1024" || l.Note != "önemli" || !l.HasNote || l.Error != "" {
		t.Fatalf("tsv: %+v", l)
	}
	if l := lines[2]; l.Code != "FN2048" || l.Name != "İade" || l.Error != "" {
		t.Fatalf("noktalı virgül: %+v", l)
	}
	if l := lines[3]; l.Name != "Ödeme, iade" || l.Error != "" {
		t.Fatalf("tırnak: %+v", l)
	}
	if l := lines[4]; !strings.Contains(l.Error, "2. satırda") {
		t.Fatalf("büyük/küçük harf duyarsız çift: %+v", l)
	}
	if l := lines[5]; !strings.Contains(l.Error, "tür") {
		t.Fatalf("bilinmeyen tür: %+v", l)
	}
	if l := lines[6]; !strings.Contains(l.Error, "en az 3") {
		t.Fatalf("eksik alan: %+v", l)
	}
	if l := lines[7]; !strings.Contains(l.Error, "en çok 4") {
		t.Fatalf("fazla alan: %+v", l)
	}
	if Invalid(lines) != 4 || CountLines(text) != 9 {
		t.Fatalf("invalid %d count %d", Invalid(lines), CountLines(text))
	}
	// başlıksız metin de olur
	if l := ParseImport("channel,MOB,Mobil"); len(l) != 1 || l[0].Error != "" {
		t.Fatalf("başlıksız: %+v", l)
	}
}

func TestLookupCaseInsensitiveKeepsSpelling(t *testing.T) {
	s, st := New(), newMem()
	if _, err := s.Add(context.Background(), st, Entry{Kind: Channel, Code: "MoB", Name: "Mobil"}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"MOB", "mob", " MoB "} {
		if n, ok := s.Name(Channel, q); !ok || n != "Mobil" {
			t.Fatalf("%q → %q %v", q, n, ok)
		}
	}
	if _, ok := s.Name(Function, "MOB"); ok {
		t.Fatal("tür ayrımı")
	}
	r := s.Names([]Key{{Channel, "mob"}, {Function, "FN1"}})
	if !r[0].Found || r[0].Stored != "MoB" || r[0].Code != "mob" || r[1].Found {
		t.Fatalf("toplu: %+v", r)
	}
	if _, err := s.Add(context.Background(), st, Entry{Kind: Channel, Code: "mob", Name: "x"}); !errors.Is(err, ErrExists) {
		t.Fatalf("çift ekleme: %v", err)
	}
}

func TestUpdateDeleteList(t *testing.T) {
	ctx, s, st := context.Background(), New(), newMem()
	for _, e := range []Entry{{Channel, "MOB", "Mobil", ""}, {Channel, "WEB", "İnternet", ""}, {Function, "FN1024", "Sipariş Oluşturma", ""}} {
		if _, err := s.Add(ctx, st, e); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Update(ctx, st, Key{Channel, "web"}, Entry{Kind: Channel, Code: "WEB2", Name: "Web"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Name(Channel, "WEB"); ok {
		t.Fatal("eski kod kalmamalı")
	}
	if _, err := s.Update(ctx, st, Key{Channel, "WEB2"}, Entry{Kind: Channel, Code: "MOB", Name: "x"}); !errors.Is(err, ErrExists) {
		t.Fatalf("çakışma: %v", err)
	}
	if _, err := s.Update(ctx, st, Key{Channel, "YOK"}, Entry{Kind: Channel, Code: "YOK", Name: "x"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("yok: %v", err)
	}
	items, total := s.List("mob", "", 0, 10)
	if total != 1 || items[0].Code != "MOB" {
		t.Fatalf("kod araması %v %d", items, total)
	}
	if _, total = s.List("sipariş", Function, 0, 10); total != 1 {
		t.Fatal("ad araması + tür")
	}
	if items, total = s.List("", "", 1, 1); total != 3 || len(items) != 1 {
		t.Fatalf("sayfalama %v %d", items, total)
	}
	if err := s.Delete(ctx, st, Key{Channel, "mob"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, st, Key{Channel, "mob"}); !errors.Is(err, ErrNotFound) {
		t.Fatal("ikinci silme 404")
	}
	if c, _, _ := s.Stats(); c != 2 {
		t.Fatalf("sayı %d", c)
	}
}

func TestMergeVsReplace(t *testing.T) {
	cur := []Entry{{Channel, "MOB", "Mobil", "not"}, {Channel, "WEB", "Web", ""}, {Function, "FN1", "Bir", ""}}
	lines := ParseImport("channel,mob,Mobil Uygulama\nchannel,WEB,Web\nfunction,FN1024,Sipariş Oluşturma\n")
	next, c := PlanImport(cur, lines, false)
	if c != (ImportCounts{Added: 1, Updated: 1, Unchanged: 1}) || len(next) != 4 {
		t.Fatalf("merge %+v %d", c, len(next))
	}
	if next[0].Note != "not" || next[0].Code != "mob" || next[0].Name != "Mobil Uygulama" {
		t.Fatalf("merge not korunur, yazım güncellenir: %+v", next[0])
	}
	next, c = PlanImport(cur, lines, true)
	if c != (ImportCounts{Added: 1, Updated: 1, Unchanged: 1, Removed: 1}) || len(next) != 3 {
		t.Fatalf("replace %+v %d", c, len(next))
	}
	// hatalı satırlar plana girmez
	bad := ParseImport("channel,MOB,Mobil\nx,Y,Z\n")
	if _, c := PlanImport(nil, bad, false); c.Added != 1 {
		t.Fatalf("hatalı satır atlanmalı %+v", c)
	}
}

func TestImportServiceAndNoopWrite(t *testing.T) {
	ctx, s, st := context.Background(), New(), newMem()
	lines := ParseImport("channel,MOB,Mobil\nfunction,FN1024,Sipariş Oluşturma\n")
	c, err := s.Import(ctx, st, lines, false)
	if err != nil || c.Added != 2 || c.Total != 2 || st.puts != 1 {
		t.Fatalf("%+v %v puts=%d", c, err, st.puts)
	}
	if c, err = s.Import(ctx, st, lines, false); err != nil || c.Unchanged != 2 || st.puts != 1 {
		t.Fatalf("değişiklik yoksa yazım yok: %+v %v puts=%d", c, err, st.puts)
	}
	if c, err = s.Import(ctx, st, ParseImport("channel,WEB,Web"), true); err != nil || c.Removed != 2 || c.Total != 1 {
		t.Fatalf("replace %+v %v", c, err)
	}
	if _, ok := s.Name(Function, "FN1024"); ok {
		t.Fatal("replace sonrası eski kayıt kalmamalı")
	}
}

func TestCaps(t *testing.T) {
	ctx, s, st := context.Background(), New(), newMem()
	var b strings.Builder
	for i := 0; i <= MaxEntries; i++ {
		fmt.Fprintf(&b, "function,FN%d,Ad %d\n", i, i)
	}
	lines := ParseImport(b.String())
	if _, err := s.Import(ctx, st, lines, false); !errors.Is(err, ErrCap) || st.puts != 0 {
		t.Fatalf("kayıt tavanı: %v puts=%d", err, st.puts)
	}
	if _, err := s.Import(ctx, st, lines[:MaxEntries], false); err != nil {
		t.Fatalf("tam tavan kabul: %v", err)
	}
	if c, bytes, _ := s.Stats(); c != MaxEntries || bytes > MaxBlobBytes {
		t.Fatalf("%d kayıt %d bayt", c, bytes)
	}
	// bayt tavanı: uzun ad + notla 20.000 kayıt > 3 MiB
	s2 := New()
	b.Reset()
	for i := 0; i < MaxEntries; i++ {
		fmt.Fprintf(&b, "function,FN%d,%s,%s\n", i, strings.Repeat("Ş", MaxNameRunes), strings.Repeat("n", MaxNoteRunes))
	}
	if _, err := s2.Import(ctx, newMem(), ParseImport(b.String()), false); !errors.Is(err, ErrCap) || !strings.Contains(err.Error(), "bayt") {
		t.Fatalf("bayt tavanı: %v", err)
	}
	if c, _, _ := s2.Stats(); c != 0 {
		t.Fatal("tavan aşımında bellek değişmemeli")
	}
}

func TestPersistenceRoundTrip(t *testing.T) {
	ctx, st := context.Background(), newMem()
	a := New()
	if _, err := a.Add(ctx, st, Entry{Kind: Channel, Code: "MOB", Name: "Mobil", Note: "uygulama"}); err != nil {
		t.Fatal(err)
	}
	raw := string(st.m[SettingsKey])
	if !strings.Contains(raw, `"k":"channel","c":"MOB","n":"Mobil","o":"uygulama"`) {
		t.Fatalf("blob biçimi: %s", raw)
	}
	b := New() // öteki pod
	if err := b.LoadPersisted(ctx, st); err != nil {
		t.Fatal(err)
	}
	if n, ok := b.Name(Channel, "mob"); !ok || n != "Mobil" {
		t.Fatal("gidiş-dönüş")
	}
	// aynı bayt: yeniden ayrıştırma yok (durum işaretçisi aynı kalır)
	p := b.state()
	if err := b.LoadPersisted(ctx, st); err != nil || b.state() != p {
		t.Fatal("değişmeyen blob yeniden kurulmamalı")
	}
	// eski damgalı blob (replika gecikmesi) yeniyi ezmez
	old := New()
	old.now = func() time.Time { return time.Unix(0, 1) }
	oldSt := newMem()
	if _, err := old.Add(ctx, oldSt, Entry{Kind: Channel, Code: "OLD", Name: "Eski"}); err != nil {
		t.Fatal(err)
	}
	if err := b.LoadPersisted(ctx, oldSt); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Name(Channel, "OLD"); ok {
		t.Fatal("eski blob uygulanmamalı")
	}
	// boş okuma bellektekini silmez
	if err := b.LoadPersisted(ctx, newMem()); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Name(Channel, "MOB"); !ok {
		t.Fatal("boş okuma sözlüğü silmemeli")
	}
	// yazım hatası: bellek değişmez
	st.fail = errors.New("ch down")
	if _, err := a.Add(ctx, st, Entry{Kind: Channel, Code: "WEB", Name: "Web"}); err == nil {
		t.Fatal("hata dönmeli")
	}
	if _, ok := a.Name(Channel, "WEB"); ok {
		t.Fatal("başarısız yazım belleğe girmemeli")
	}
}
