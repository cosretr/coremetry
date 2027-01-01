package k8sevents

import (
	"context"
	"encoding/json"
	"log"
	"slices"
	"sync/atomic"
	"time"

	"github.com/cilcenk/coremetry/internal/cache"
)

// Durum paylaşımı: izleyici yalnız liderde koşar, soruyu her api podu cevaplar.
// Evaluator kalp atışıyla aynı yol (evaluator/heartbeat.go): yalnız son değeri
// anlamlı, TTL'li tek Redis anahtarı; tazeliği okuyan yorumlar. Redis yoksa
// (tek pod) süreç içi kopya okunur.

const (
	statusKey          = "coremetry:k8sevents:status"
	statusTTL          = 24 * time.Hour
	statusRedisTimeout = 2 * time.Second

	// StaleAfter — bundan eski durum "okuyucu cevap vermiyor" demektir.
	StaleAfter = 90 * time.Second
)

// Cluster durumları.
const (
	StateListening    = "listening"     // izleme açık
	StateNoPermission = "no_permission" // 401 / 403
	StateUnreachable  = "unreachable"   // bağlanılamadı ya da yanıt bozuk
	StateWaiting      = "waiting"       // henüz bağlanılmadı
)

// CodeStore — ErrorCode'a kubeapi kodlarının eki: ClickHouse okunamadı ya da yazılamadı.
const CodeStore = "store"

// ClusterStatus — bir cluster'ın okuma durumu. Sayaçlar bu liderliğin başından beri.
type ClusterStatus struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
	// Error — son hata, düz cümle; token, adres ya da sunucu metni taşımaz.
	// ErrorCode onun kodu (kubeapi.Code* ya da CodeStore), HTTPStatus varsa yanıt kodu.
	Error      string `json:"error,omitempty"`
	ErrorCode  string `json:"errorCode,omitempty"`
	HTTPStatus int    `json:"status,omitempty"`
	// LastContact — sunucunun son yanıtı; kapsama ölçüsü DEĞİL (Covered).
	LastContact time.Time `json:"lastContact,omitzero"`
	// Since — bu andan beri kesintisiz dinleniyor; öncesinde olay eksik olabilir.
	Since time.Time `json:"since,omitzero"`
	// Covered — bu ana kadarki olaylar eksiksiz alındı: son olay, yer imi,
	// biten liste ya da süresi dolup hatasız kapanan izleme. Kopukluk buradan ölçülür.
	Covered time.Time `json:"covered,omitzero"`
	// Losses — olay kaybının bilindiği aralıklar (sel sınırı, kopukluk), eskiden yeniye.
	Losses []Loss `json:"losses,omitempty"`
	// Received — kuyruğa alınan; Flooded — dakikalık sınır yüzünden yazılmayan;
	// OutOfRange — zamanı saklama ufkunun dışında olduğu için yazılmayan.
	Received   uint64 `json:"received"`
	Flooded    uint64 `json:"flooded"`
	OutOfRange uint64 `json:"outOfRange"`
}

// Status — liderin son yayını.
type Status struct {
	UpdatedAt time.Time       `json:"updatedAt"`
	Host      string          `json:"host"`
	Clusters  []ClusterStatus `json:"clusters"`
	Queued    int             `json:"queued"`
	Capacity  int             `json:"capacity"`
	Written   uint64          `json:"written"`
	// Lost — durma anında yazılamadan bırakılan satır.
	Lost uint64 `json:"lost"`
	// WriteFailing — ClickHouse yazımı ŞU AN başarısız; olaylar bekletiliyor.
	WriteFailing bool `json:"writeFailing"`
}

// Loss — [From, To] arasında olay kaybı var.
type Loss struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

// maxLosses — cluster başına tutulan aralık; aşılınca en yakın ikisi birleşir
// (kayıp unutulmaz, aralığı genişler).
const maxLosses = 50

// addLoss — SAF: yeni dilim döner (eskisi okuyanlarla paylaşılır). Dakikaya
// yuvarlanır, bitişikler birleşir, keep'ten eskiler düşer.
func addLoss(ls []Loss, from, to, keep time.Time) []Loss {
	add := Loss{From: from.UTC().Truncate(time.Minute), To: to.UTC().Truncate(time.Minute).Add(time.Minute)}
	for _, l := range ls {
		if !l.From.After(add.From) && !l.To.Before(add.To) {
			return ls
		}
	}
	all := append(slices.Clone(ls), add)
	slices.SortFunc(all, func(a, b Loss) int { return a.From.Compare(b.From) })
	out := all[:0]
	for _, l := range all {
		if l.To.Before(keep) {
			continue
		}
		if n := len(out); n > 0 && !l.From.After(out[n-1].To) {
			if l.To.After(out[n-1].To) {
				out[n-1].To = l.To
			}
			continue
		}
		out = append(out, l)
	}
	for len(out) > maxLosses {
		best := 1
		for i := 2; i < len(out); i++ {
			if out[i].From.Sub(out[i-1].To) < out[best].From.Sub(out[best-1].To) {
				best = i
			}
		}
		out[best-1].To = out[best].To
		out = slices.Delete(out, best, best+1)
	}
	return out
}

// LostIn — [from, to] ile kesişen kayıp var mı.
func (c ClusterStatus) LostIn(from, to time.Time) bool {
	return slices.ContainsFunc(c.Losses, func(l Loss) bool { return l.From.Before(to) && l.To.After(from) })
}

// Stale — SAF.
func (s *Status) Stale(now time.Time) bool { return now.Sub(s.UpdatedAt) > StaleAfter }

// Cluster — id'nin durumu; yoksa false.
func (s *Status) Cluster(id string) (ClusterStatus, bool) {
	if s != nil {
		for _, c := range s.Clusters {
			if c.ID == id {
				return c, true
			}
		}
	}
	return ClusterStatus{}, false
}

var local atomic.Pointer[Status]

// PublishStatus — pod belleğine ve Redis'e. Redis hatası işi durdurmaz.
func PublishStatus(ctx context.Context, c cache.Cache, st *Status) {
	local.Store(st)
	if cache.IsNoop(c) {
		return
	}
	blob, err := json.Marshal(st)
	if err != nil {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, statusRedisTimeout)
	defer cancel()
	if err := c.Set(rctx, statusKey, blob, statusTTL); err != nil && ctx.Err() == nil {
		log.Printf("[k8s-events] durum Redis'e yazılamadı: %v", err)
	}
}

// LoadStatus — son yayın; hiç yoksa ya da okunamadıysa bu podun kendi kopyası,
// o da yoksa nil ("bilinmiyor", "çalışmıyor" DEĞİL).
func LoadStatus(ctx context.Context, c cache.Cache) *Status {
	if !cache.IsNoop(c) {
		rctx, cancel := context.WithTimeout(ctx, statusRedisTimeout)
		defer cancel()
		if blob, ok, err := c.Get(rctx, statusKey); err == nil && ok {
			var st Status
			if json.Unmarshal(blob, &st) == nil {
				return &st
			}
		}
	}
	return local.Load()
}
