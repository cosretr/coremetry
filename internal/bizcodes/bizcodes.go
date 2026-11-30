// Package bizcodes — v0.10.2514 (operatör kararı 2026-11-30): iş kodları
// sözlüğü. İsteklerde taşınan kanal kodu ve fonksiyon kodu için kod → kısa ad
// eşlemesi; ekranlar ve CoSRE çıplak kod yerine "MOB · Mobil" diyebilsin.
//
// Neden ayrı paket ve system_settings blobu (CLAUDE.md değişmez 6):
//   - Bugün kod → ad için deterministik, ucuz bir okuma yok; tek yol
//     (anomaly.resolveBusinessCodes) bütün rag_chunks'ı tarar ve ad değil
//     serbest metin döner. O yol DEĞİŞMEDİ; bu paket ondan bağımsız.
//   - Kayıt sayısı kanal için birkaç düzine, fonksiyon için bilinmiyor
//     (binlerce olabilir): tasarım tavanı 20.000 kayıt. Tek JSON blobu
//     `business_codes` anahtarında; yazımda iki tavan (MaxEntries,
//     MaxBlobBytes) 400 ile uygulanır.
//   - MaxBlobBytes = 3 MiB gerekçesi: blob sıkı anahtarlı ({"k","c","n","o"});
//     tipik bir kayıt (tür 8 + kod 8 + ad 25 + JSON 30) ≈ 70 B → 20.000 kayıt
//     ≈ 1,4 MB; uzun Türkçe adlar ve notlarla gerçekçi üst uç ≈ 3 MB. Daha
//     büyüğü istenmez: system_settings'in TAMAMI her pod'da ayar yenileyicinin
//     anlık görüntüsüyle (chstore.SettingsSnapshot, nesil değişince ya da en
//     geç 60 s'de bir) okunur ve kopyalanır; 3 MiB bu okumayı onlarca ms'de
//     tutar. Bu tavanın ötesi ayrı tablo ister (operatör kararı gerekir).
//   - Bellek içi dizin yüklemede / kayıtta yeniden kurulur; arama O(1) harita,
//     çizim ya da istek başına sorgu YOK. Yenileyici her 30 s'de LoadPersisted
//     çağırır; ham baytın özeti değişmediyse ayrıştırma bile yapılmaz.
//
// Eşleme: kod kırpılır, büyük/küçük harf duyarsız (strings.ToLower) eşlenir;
// kayıtlı yazım gösterim için korunur. (tür, kod) başına tek ad.
package bizcodes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"
)

// SettingsKey — system_settings anahtarı.
const SettingsKey = "business_codes"

// Tavanlar.
const (
	MaxEntries   = 20000
	MaxBlobBytes = 3 << 20
	MaxCodeRunes = 64
	MaxNameRunes = 80
	MaxNoteRunes = 200
)

// Kind — kodun türü.
type Kind string

const (
	Channel  Kind = "channel"
	Function Kind = "function"
)

// ParseKind — "channel"/"kanal", "function"/"fonksiyon" (büyük/küçük harf duyarsız).
func ParseKind(s string) (Kind, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "channel", "kanal":
		return Channel, true
	case "function", "fonksiyon":
		return Function, true
	}
	return "", false
}

// Entry — bir sözlük kaydı.
type Entry struct {
	Kind Kind   `json:"kind"`
	Code string `json:"code"`
	Name string `json:"name"`
	Note string `json:"note,omitempty"`
}

// Key — (tür, kod) çifti.
type Key struct {
	Kind Kind   `json:"kind"`
	Code string `json:"code"`
}

// Resolved — toplu çözümün bir satırı (Code istenen yazım; Stored kayıtlı yazım).
type Resolved struct {
	Kind   Kind   `json:"kind"`
	Code   string `json:"code"`
	Found  bool   `json:"found"`
	Name   string `json:"name,omitempty"`
	Stored string `json:"stored,omitempty"`
}

// Hata sınıfları (API eşlemesi: Invalid/Cap → 400, Exists → 409, NotFound → 404).
var (
	ErrInvalid  = errors.New("geçersiz kayıt")
	ErrCap      = errors.New("sözlük tavanı aşıldı")
	ErrExists   = errors.New("kayıt zaten var")
	ErrNotFound = errors.New("kayıt yok")
)

// indexKey — SAF: eşleme anahtarı (tür + kırpılmış, küçük harfli kod).
func indexKey(k Kind, code string) string {
	return string(k) + "\x00" + strings.ToLower(strings.TrimSpace(code))
}

func hasControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// Normalize — SAF: alanları kırpar ve doğrular. Hata metni ekranda gösterilir.
func Normalize(e Entry) (Entry, error) {
	k, ok := ParseKind(string(e.Kind))
	if !ok {
		return e, fmt.Errorf("%w: tür channel ya da function olmalı (kanal / fonksiyon da olur)", ErrInvalid)
	}
	e.Kind = k
	e.Code = strings.TrimSpace(e.Code)
	e.Name = strings.TrimSpace(e.Name)
	e.Note = strings.TrimSpace(e.Note)
	switch {
	case e.Code == "":
		return e, fmt.Errorf("%w: kod boş", ErrInvalid)
	case utf8.RuneCountInString(e.Code) > MaxCodeRunes:
		return e, fmt.Errorf("%w: kod en çok %d karakter", ErrInvalid, MaxCodeRunes)
	case e.Name == "":
		return e, fmt.Errorf("%w: ad boş", ErrInvalid)
	case utf8.RuneCountInString(e.Name) > MaxNameRunes:
		return e, fmt.Errorf("%w: ad en çok %d karakter", ErrInvalid, MaxNameRunes)
	case utf8.RuneCountInString(e.Note) > MaxNoteRunes:
		return e, fmt.Errorf("%w: not en çok %d karakter", ErrInvalid, MaxNoteRunes)
	case hasControl(e.Code) || hasControl(e.Name) || hasControl(e.Note):
		return e, fmt.Errorf("%w: kontrol karakteri (sekme, satır sonu) olamaz", ErrInvalid)
	}
	return e, nil
}

// stored — blobdaki sıkı kayıt.
type stored struct {
	K string `json:"k"`
	C string `json:"c"`
	N string `json:"n"`
	O string `json:"o,omitempty"`
}

type blob struct {
	UpdatedAt int64    `json:"updatedAt"`
	Entries   []stored `json:"entries"`
}

// state — değişmez anlık görüntü (atomik takas).
type state struct {
	entries   []Entry // tür, sonra küçük harfli kod sırasıyla
	idx       map[string]int
	bytes     int
	updatedAt int64
	sum       uint64
}

func sortEntries(es []Entry) {
	sort.SliceStable(es, func(i, j int) bool {
		if es[i].Kind != es[j].Kind {
			return es[i].Kind < es[j].Kind
		}
		return strings.ToLower(es[i].Code) < strings.ToLower(es[j].Code)
	})
}

// newState — kayıtları sıralar ve dizini kurar (çiftlerde sonuncu kazanır).
func newState(es []Entry, bytes int, updatedAt int64, sum uint64) *state {
	dedup := make(map[string]int, len(es))
	out := make([]Entry, 0, len(es))
	for _, e := range es {
		k := indexKey(e.Kind, e.Code)
		if i, ok := dedup[k]; ok {
			out[i] = e
			continue
		}
		dedup[k] = len(out)
		out = append(out, e)
	}
	sortEntries(out)
	idx := make(map[string]int, len(out))
	for i, e := range out {
		idx[indexKey(e.Kind, e.Code)] = i
	}
	return &state{entries: out, idx: idx, bytes: bytes, updatedAt: updatedAt, sum: sum}
}

func digest(b []byte) uint64 {
	h := fnv.New64a()
	h.Write(b)
	return h.Sum64()
}

// encode — SAF: kayıtlar → blob baytları.
func encode(es []Entry, updatedAt int64) ([]byte, error) {
	b := blob{UpdatedAt: updatedAt, Entries: make([]stored, len(es))}
	for i, e := range es {
		b.Entries[i] = stored{K: string(e.Kind), C: e.Code, N: e.Name, O: e.Note}
	}
	return json.Marshal(b)
}

// Store — system_settings'in dar kapısı (*chstore.Store bunu karşılar).
type Store interface {
	GetSetting(ctx context.Context, key string) ([]byte, error)
	PutSetting(ctx context.Context, key string, value []byte) error
}

// Service — sözlüğün süreç içi kopyası.
type Service struct {
	mu  sync.Mutex // yazımları sıraya koyar; okuma kilitsiz (atomik)
	cur atomic.Pointer[state]
	now func() time.Time
}

// New — boş sözlük.
func New() *Service {
	s := &Service{now: time.Now}
	s.cur.Store(newState(nil, 0, 0, 0))
	return s
}

// Default — süreç sözlüğü: main.go yükler, API ve Go çağıranlar okur.
var Default = New()

// Name — Default üzerinden kod → ad.
func Name(kind Kind, code string) (string, bool) { return Default.Name(kind, code) }

// Names — Default üzerinden toplu çözüm.
func Names(keys []Key) []Resolved { return Default.Names(keys) }

func (s *Service) state() *state { return s.cur.Load() }

// Lookup — O(1): kayıt (kayıtlı yazımla).
func (s *Service) Lookup(kind Kind, code string) (Entry, bool) {
	if s == nil || strings.TrimSpace(code) == "" {
		return Entry{}, false
	}
	st := s.state()
	i, ok := st.idx[indexKey(kind, code)]
	if !ok {
		return Entry{}, false
	}
	return st.entries[i], true
}

// Name — O(1): kod → ad.
func (s *Service) Name(kind Kind, code string) (string, bool) {
	e, ok := s.Lookup(kind, code)
	return e.Name, ok
}

// Names — toplu çözüm; sıra girdiyle aynı.
func (s *Service) Names(keys []Key) []Resolved {
	out := make([]Resolved, len(keys))
	for i, k := range keys {
		out[i] = Resolved{Kind: k.Kind, Code: k.Code}
		if e, ok := s.Lookup(k.Kind, k.Code); ok {
			out[i].Found, out[i].Name, out[i].Stored = true, e.Name, e.Code
		}
	}
	return out
}

// Stats — kayıt sayısı, blob baytı, son yazım (UnixNano).
func (s *Service) Stats() (count, bytes int, updatedAt int64) {
	st := s.state()
	return len(st.entries), st.bytes, st.updatedAt
}

// Count — tür başına kayıt sayısı.
func (s *Service) Count(kind Kind) int {
	n := 0
	for _, e := range s.state().entries {
		if e.Kind == kind {
			n++
		}
	}
	return n
}

// Entries — tüm kayıtların kopyası (sıralı).
func (s *Service) Entries() []Entry { return append([]Entry(nil), s.state().entries...) }

// List — sunucu tarafı arama + sayfalama. q: kod ya da ad alt dizgisi (büyük/
// küçük harf duyarsız); kind "" = hepsi. 20.000 kayıtta doğrusal tarama < 1 ms.
func (s *Service) List(q string, kind Kind, offset, limit int) ([]Entry, int) {
	q = strings.ToLower(strings.TrimSpace(q))
	var match []Entry
	for _, e := range s.state().entries {
		if kind != "" && e.Kind != kind {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(e.Code), q) && !strings.Contains(strings.ToLower(e.Name), q) {
			continue
		}
		match = append(match, e)
	}
	total := len(match)
	if offset < 0 {
		offset = 0
	}
	if offset >= total {
		return []Entry{}, total
	}
	end := total
	if limit > 0 && offset+limit < end {
		end = offset + limit
	}
	return append([]Entry(nil), match[offset:end]...), total
}

// LoadPersisted — boot + yenileyici + peer sinyali. Ham bayt özeti aynıysa
// iş yok; bellektekinden ESKİ damgalı blob (replika gecikmesi) atlanır.
func (s *Service) LoadPersisted(ctx context.Context, store Store) error {
	if s == nil || store == nil {
		return nil
	}
	raw, err := store.GetSetting(ctx, SettingsKey)
	if err != nil {
		return err
	}
	return s.apply(raw)
}

func (s *Service) apply(raw []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.state()
	if len(raw) == 0 {
		return nil // hiç yazılmamış ya da replika henüz görmedi: bellektekini koru
	}
	sum := digest(raw)
	if sum == cur.sum {
		return nil
	}
	var b blob
	if err := json.Unmarshal(raw, &b); err != nil {
		return fmt.Errorf("business_codes decode: %w", err)
	}
	if b.UpdatedAt < cur.updatedAt {
		return nil
	}
	es := make([]Entry, 0, len(b.Entries))
	for _, r := range b.Entries {
		e, err := Normalize(Entry{Kind: Kind(r.K), Code: r.C, Name: r.N, Note: r.O})
		if err != nil {
			continue // okuma yolu bozuk satırı sessizce düşer (yazım yolu 400 verir)
		}
		es = append(es, e)
	}
	s.cur.Store(newState(es, len(raw), b.UpdatedAt, sum))
	return nil
}

// commit — s.mu tutulurken: tavanlar, yazım, takas.
func (s *Service) commit(ctx context.Context, store Store, es []Entry) error {
	if store == nil {
		return errors.New("ayar deposu yok")
	}
	if len(es) > MaxEntries {
		return fmt.Errorf("%w: en çok %d kayıt (istenen %d)", ErrCap, MaxEntries, len(es))
	}
	ts := s.now().UnixNano()
	if cur := s.state(); ts <= cur.updatedAt {
		ts = cur.updatedAt + 1
	}
	st := newState(es, 0, ts, 0)
	raw, err := encode(st.entries, ts)
	if err != nil {
		return err
	}
	if len(raw) > MaxBlobBytes {
		return fmt.Errorf("%w: sözlük %d bayt, tavan %d bayt (ad / notları kısaltın)", ErrCap, len(raw), MaxBlobBytes)
	}
	if err := store.PutSetting(ctx, SettingsKey, raw); err != nil {
		return err
	}
	st.bytes, st.sum = len(raw), digest(raw)
	s.cur.Store(st)
	return nil
}

// Add — yeni kayıt; (tür, kod) varsa ErrExists.
func (s *Service) Add(ctx context.Context, store Store, e Entry) (Entry, error) {
	e, err := Normalize(e)
	if err != nil {
		return e, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.state()
	if _, ok := cur.idx[indexKey(e.Kind, e.Code)]; ok {
		return e, fmt.Errorf("%w: %s %s", ErrExists, e.Kind, e.Code)
	}
	return e, s.commit(ctx, store, append(append([]Entry(nil), cur.entries...), e))
}

// Update — orig (tür, kod) kaydını e ile değiştirir (kod / tür de değişebilir).
func (s *Service) Update(ctx context.Context, store Store, orig Key, e Entry) (Entry, error) {
	e, err := Normalize(e)
	if err != nil {
		return e, err
	}
	origKind, kindOK := ParseKind(string(orig.Kind))
	if !kindOK {
		return e, fmt.Errorf("%w: özgün tür geçersiz", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.state()
	i, found := cur.idx[indexKey(origKind, orig.Code)]
	if !found {
		return e, fmt.Errorf("%w: %s %s", ErrNotFound, origKind, strings.TrimSpace(orig.Code))
	}
	if j, clash := cur.idx[indexKey(e.Kind, e.Code)]; clash && j != i {
		return e, fmt.Errorf("%w: %s %s", ErrExists, e.Kind, e.Code)
	}
	next := append([]Entry(nil), cur.entries...)
	next[i] = e
	return e, s.commit(ctx, store, next)
}

// Delete — kaydı siler.
func (s *Service) Delete(ctx context.Context, store Store, k Key) error {
	kind, ok := ParseKind(string(k.Kind))
	if !ok {
		return fmt.Errorf("%w: tür geçersiz", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.state()
	i, found := cur.idx[indexKey(kind, k.Code)]
	if !found {
		return fmt.Errorf("%w: %s %s", ErrNotFound, kind, strings.TrimSpace(k.Code))
	}
	next := make([]Entry, 0, len(cur.entries)-1)
	next = append(next, cur.entries[:i]...)
	next = append(next, cur.entries[i+1:]...)
	return s.commit(ctx, store, next)
}

// Import — geçerli satırları uygular (merge ya da replace). Satır doğrulaması
// çağıranın işi (ParseImport); burada yalnız plan + tavan + yazım.
func (s *Service) Import(ctx context.Context, store Store, lines []ParsedLine, replace bool) (ImportCounts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next, c := PlanImport(s.state().entries, lines, replace)
	c.Total = len(next)
	if len(next) > MaxEntries {
		return c, fmt.Errorf("%w: içe aktarma sonrası %d kayıt, tavan %d", ErrCap, len(next), MaxEntries)
	}
	if c.Added == 0 && c.Updated == 0 && c.Removed == 0 {
		return c, nil // değişiklik yok: yazım yok
	}
	return c, s.commit(ctx, store, next)
}

// Plan — Import'un kuru koşusu (önizleme sayıları).
func (s *Service) Plan(lines []ParsedLine, replace bool) ImportCounts {
	next, c := PlanImport(s.state().entries, lines, replace)
	c.Total = len(next)
	return c
}
