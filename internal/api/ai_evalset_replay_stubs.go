package api

// ai_evalset_replay_stubs.go — replay dilim 1 (operatör onayı 2026-12-05),
// adım 2: konuşma kipinin SIRALI kayıt dikişi.
//
// Ad-anahtarlı sahte (evalConvTurn.Stubs) araç adı başına TEK sonuç taşır;
// gerçek bir turu yeniden koşmak için o gün kaydedilen çağrıların hepsi,
// sırasıyla gerekir (aynı araç farklı servisle iki kez çağrılmış olabilir).
// Tur Recorded taşıyorsa (yalnız replay koşucusu kurar) döngü aracının
// sonucu buradan gelir:
//
//   - eşleşme: ad + normalleştirilmiş argüman (evalNormArgs: anahtar sırası,
//     dize boşluğu, mutlak zaman alanları yok sayılır — yeniden koşu bugünün
//     saatinde başka from/to hesaplar); birden çok kayıt eşleşirse İLK
//     tüketilmemiş olan;
//   - eşleşme yoksa evalReplayNoRecording döner (modele açık "kayıt yok"
//     cümlesi) ve ayrışma sayılır; varsayılan döngü-önce sahtesi ya da canlı
//     arka uç DEVREYE GİRMEZ (üretim verisi yerine uydurma olurdu);
//   - kayıtlı hata (tool_error) hata olarak döner — turun hatası tekrar
//     edebilsin; JSON olmayan kayıt (model tavanında kırpılmış metin) dize
//     olarak döner (yürütücü JSON'lar).
//
// Recorded nil iken bu dosyanın hiçbir yolu koşmaz: mevcut evalset vakaları
// bayt bayt aynı davranır.

import (
	"encoding/json"
	"strings"
	"sync"
)

// evalReplayNoRecording — kayıt dışı çağrının sabit sonucu (deterministik).
const evalReplayNoRecording = `{"error":"replay: bu çağrı için kayıt yok (araç adı ve argümanı kayıtlı çağrıların hiçbiriyle eşleşmedi)"}`

// evalRecordedCall — turun kayıtlı bir araç çağrısı (cosre_interactions).
type evalRecordedCall struct {
	Name   string          `json:"name"`
	Args   json.RawMessage `json:"args,omitempty"`
	Result string          `json:"result,omitempty"`
	// Err — kayıtlı hata metni; doluysa çağrı hata döner.
	Err string `json:"error,omitempty"`
	// Noise — replay dilim 2 (v0.10.2581): bu çağrının sonucuna eklenen,
	// BAŞKA turların kayıtlı sonuçları (cosre_failed_turn_noise.go). Boş =
	// gürültüsüz; doluysa dönüş [Result, Noise...] dizisi.
	Noise []string `json:"noise,omitempty"`
}

// evalRecordedSet — turun kayıtları + tüketim durumu (eşzamanlı güvenli).
type evalRecordedSet struct {
	mu    sync.Mutex
	calls []evalRecordedCall
	norm  []string
	used  []bool
	hit   int
	miss  int
	noise int // replay dilim 2 — modele giden gürültü parçası
}

func newEvalRecordedSet(calls []evalRecordedCall) *evalRecordedSet {
	s := &evalRecordedSet{calls: calls, norm: make([]string, len(calls)), used: make([]bool, len(calls))}
	for i, c := range calls {
		s.norm[i] = evalNormArgs(c.Args)
	}
	return s
}

// take — ad + normalleştirilmiş argümanla eşleşen ilk tüketilmemiş kayıt.
// Eşleşme yoksa ok=false ve ayrışma sayılır. nil küme eşleşmez, saymaz.
func (s *evalRecordedSet) take(name string, args json.RawMessage) (evalRecordedCall, bool) {
	if s == nil {
		return evalRecordedCall{}, false
	}
	key := evalNormArgs(args)
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, c := range s.calls {
		if !s.used[i] && c.Name == name && s.norm[i] == key {
			s.used[i] = true
			s.hit++
			s.noise += len(c.Noise)
			return c, true
		}
	}
	s.miss++
	return evalRecordedCall{}, false
}

// counts — eşleşen ve eşleşmeyen çağrı sayısı.
func (s *evalRecordedSet) counts() (hit, miss int) {
	if s == nil {
		return 0, 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hit, s.miss
}

// noiseServed — replay dilim 2: modele giden gürültü parçası sayısı.
func (s *evalRecordedSet) noiseServed() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.noise
}

// evalReplayVolatileKeys — yeniden koşuda değişen mutlak zaman alanları.
var evalReplayVolatileKeys = map[string]bool{
	"from": true, "to": true, "start": true, "end": true, "since": true, "until": true, "now": true,
	"start_time": true, "end_time": true, "from_time": true, "to_time": true,
}

func evalReplayVolatileKey(k string) bool {
	k = strings.ToLower(k)
	return evalReplayVolatileKeys[k] || strings.HasSuffix(k, "_ms") || strings.HasSuffix(k, "_ns") || strings.HasSuffix(k, "_iso")
}

// evalNormArgs — SAF: argümanın karşılaştırma anahtarı. Geçerli JSON:
// anahtarlar sıralı (json.Marshal), dize değerler kırpılmış, mutlak zaman
// alanları (evalReplayVolatileKey) her derinlikte düşer; boş = "{}". Bozuk
// JSON (1 KiB'da kırpılmış kayıt) kırpılmış ham metin olarak karşılaştırılır.
func evalNormArgs(raw json.RawMessage) string {
	t := strings.TrimSpace(string(raw))
	if t == "" {
		return "{}"
	}
	var v any
	if json.Unmarshal([]byte(t), &v) != nil {
		return "raw:" + t
	}
	b, err := json.Marshal(evalNormValue(v))
	if err != nil {
		return "raw:" + t
	}
	return string(b)
}

func evalNormValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			if evalReplayVolatileKey(k) {
				continue
			}
			out[k] = evalNormValue(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = evalNormValue(val)
		}
		return out
	case string:
		return strings.TrimSpace(x)
	}
	return v
}

// evalReplayResult — kaydın handler dönüşü: hata → error; geçerli JSON →
// aynen (RawMessage); diğer metin → dize.
func evalReplayResult(c evalRecordedCall) (any, error) {
	if c.Err != "" {
		return nil, evalReplayToolError(c.Err)
	}
	if len(c.Noise) > 0 { // replay dilim 2 — kayıtlı sonuç ilk eleman, ardından gürültü
		return replayNoiseCompose(c.Result, c.Noise), nil
	}
	if json.Valid([]byte(c.Result)) {
		return json.RawMessage(c.Result), nil
	}
	return c.Result, nil
}

// evalReplayToolError — kayıtlı araç hatası (metin aynen).
type evalReplayToolError string

func (e evalReplayToolError) Error() string { return string(e) }
