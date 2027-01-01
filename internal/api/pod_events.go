package api

// pod_events.go — pod sayfasının "Kubernetes olayları" bölümü: k8s_events
// tablosundan okunur (tabloyu internal/k8sevents doldurur).
//
//	GET /api/clusters/pods/events?entity=pod:<cid>/<ns>/<pod>&from=&to=   viewer
//
// Cevap dört durumu ayırır: bu cluster'da okuma kurulu değil / şu an okunamıyor
// (nedeniyle) / şu andan beri dinleniyor, öncesi eksik olabilir / olay yok.

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/k8sevents"
	"github.com/cilcenk/coremetry/internal/kubeapi"
)

const (
	podEventsTTL     = 60 * time.Second
	podEventsTimeout = 8 * time.Second
)

// podEventsResponse.State değerleri.
const (
	podEventsOK            = "ok"
	podEventsNotConfigured = "not_configured" // kayıt yok ya da API erişimi açık değil
	podEventsUnavailable   = "unavailable"    // kurulu ama şu an yeni olay okunamıyor; Reason söyler
)

// podEventsResponse.Reason — kod, cümle değil (önyüz kendi dilinde kurar).
// "waiting" = k8sevents.StateWaiting.
const (
	podEventsReasonOff         = "off"           // Ayarlar'dan kapatılmış
	podEventsReasonDisabled    = "disabled"      // API erişimi açık ama cluster kaydı kapalı
	podEventsReasonTable       = "table"         // tablo bütün ClickHouse sunucularında hazır değil
	podEventsReasonStale       = "stale"         // okuyan işçi bir süredir durum bildirmiyor
	podEventsReasonUnknown     = "unknown"       // hiç durum yok
	podEventsReasonStore       = "store"         // ClickHouse okunamıyor ya da yazılamıyor
	podEventsReasonAPIError    = "api_error"     // API sunucusu yanıt veriyor, ama hatayla
	podEventsReasonUnreachable = "unreachable"   // API sunucusundan yanıt yok
	podEventsReasonTLS         = "tls"           // sunucuya ulaşıldı, güvenli bağlantı kurulamadı
	podEventsReasonDenied      = "no_permission" // token geçersiz, eksik ya da yetkisiz
)

type podEventRow struct {
	First     int64  `json:"first,omitempty"`
	Last      int64  `json:"last"`
	Type      string `json:"type"`
	Reason    string `json:"reason"`
	Message   string `json:"message"`
	Count     uint32 `json:"count"`
	Component string `json:"component,omitempty"`
}

// podEventsReading — cluster'ın okuma durumu; anahtara bütünüyle girer.
type podEventsReading struct {
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
	// Since — bu andan beri kesintisiz dinleniyor (unix-ns); 0 = bilinmiyor.
	Since int64 `json:"since,omitempty"`
	// RetentionDays — ayarlı saklama; From bundan eskiye gitmez.
	RetentionDays float64 `json:"retentionDays"`
	// Dropped — aralıkta olay kaybı biliniyor (dakikalık sınır ya da kopukluk).
	Dropped bool `json:"dropped"`
}

type podEventsResponse struct {
	podEventsReading
	// Events — State ne olursa olsun tabloda bulunanlar (önceden yazılmış olabilir).
	Events    []podEventRow `json:"events"`
	Truncated bool          `json:"truncated,omitempty"`
	// From, To — sunucunun okuduğu aralık; baş, saklama süresiyle sınırlı.
	From int64 `json:"from,omitempty"`
	To   int64 `json:"to,omitempty"`
}

func init() { registerRoutesExtra("pod-events", (*Server).registerPodEventsRoutes) }

func (s *Server) registerPodEventsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/clusters/pods/events", s.getPodEvents)
}

// podEventsStore — store dikişi (testler sahte geçirir).
type podEventsStore interface {
	K8sObjectEvents(ctx context.Context, cluster, namespace, kind, name string, from, to time.Time) ([]chstore.K8sObjectEvent, bool, error)
}

var podEventsStoreOf = func(s *Server) podEventsStore {
	if s.store == nil {
		return nil
	}
	return s.store
}

// podEventsWindow — SAF: dakikaya yuvarlanmış, başı saklama süresini aşmayan
// aralık. Tamamı silinmiş döneme düşerse boş döner (from = to).
func podEventsWindow(from, to, now time.Time, keep time.Duration) (time.Time, time.Time) {
	from, to = from.Truncate(time.Minute), to.Add(time.Minute-1).Truncate(time.Minute)
	if oldest := now.Add(-keep).Truncate(time.Minute); from.Before(oldest) {
		from = oldest
	}
	if from.After(to) {
		from = to
	}
	return from, to
}

// podEventsKey — SAF: okuma durumu anahtarda; durum değişince eski cevap okunmaz.
func podEventsKey(id string, rd podEventsReading, from, to time.Time) string {
	return "pod:events:v3:" + fnvStr(id, rd.State, rd.Reason, time.Unix(0, rd.Since).UTC().Format(time.RFC3339Nano),
		fmt.Sprint(rd.RetentionDays, rd.Dropped), from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339))
}

// podEventsAccess — kayıttaki API erişimi.
type podEventsAccess struct{ Found, Enabled, On bool }

// podEventsReasonOf — SAF: işçinin hata kodu → sayfanın nedeni.
func podEventsReasonOf(c k8sevents.ClusterStatus) string {
	switch c.ErrorCode {
	case kubeapi.CodeNoPermission, kubeapi.CodeTokenExpired:
		return podEventsReasonDenied
	case kubeapi.CodeAPIError, kubeapi.CodeRedirect:
		return podEventsReasonAPIError
	case kubeapi.CodeUnknownCA, kubeapi.CodeCertHost, kubeapi.CodeCertExpired, kubeapi.CodeNotTLS:
		return podEventsReasonTLS
	case kubeapi.CodeUnreachable, kubeapi.CodeDNS, kubeapi.CodeTimeout, kubeapi.CodeRefused:
		return podEventsReasonUnreachable
	case k8sevents.CodeStore:
		return podEventsReasonStore
	case kubeapi.CodeNoAddress, kubeapi.CodeTokenRef, kubeapi.CodeBadToken, kubeapi.CodeBadCA:
		return k8sevents.StateWaiting // kurulumu eksik; ayrıntı Ayarlar kartında
	}
	return c.State
}

// podEventsReadingOf — SAF: kayıt + genel anahtar + tablo + işçinin son durumu → cevap.
func podEventsReadingOf(a podEventsAccess, cur chstore.K8sEventsState, st *k8sevents.Status, cid string, from, to, now time.Time) podEventsReading {
	out := podEventsReading{State: podEventsNotConfigured, RetentionDays: cur.Retention.Hours() / 24}
	c, known := st.Cluster(cid)
	out.Dropped = c.LostIn(from, to)
	if !a.Found || !a.On {
		return out
	}
	out.State = podEventsUnavailable
	if !c.Since.IsZero() {
		out.Since = c.Since.UnixNano()
	}
	switch {
	case !a.Enabled:
		out.Reason = podEventsReasonDisabled
	case !cur.Settings.Enabled:
		out.Reason = podEventsReasonOff
	case !cur.TableReady:
		out.Reason = podEventsReasonTable
	case st == nil:
		out.Reason = podEventsReasonUnknown
	case st.Stale(now):
		out.Reason = podEventsReasonStale
	case !known:
		out.Reason = k8sevents.StateWaiting // yeni kaydedildi; işçi en geç bir dakikada başlar
	case c.State != k8sevents.StateListening:
		out.Reason = podEventsReasonOf(c)
	case st.WriteFailing:
		out.Reason = podEventsReasonStore
	default:
		out.State = podEventsOK
	}
	return out
}

func (s *Server) getPodEvents(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("entity"))
	ref, ok := entity.ParseID(id)
	if !ok || len(id) > 1024 || ref.Type != entity.TypePod {
		writeJSONError(w, http.StatusBadRequest, "pod entity id required")
		return
	}
	from, to := parseFromTo(r, time.Hour)
	if !to.After(from) {
		writeJSONError(w, http.StatusBadRequest, "from must be before to")
		return
	}
	cur, now := chstore.CurrentK8sEvents(), time.Now()
	from, to = podEventsWindow(from, to, now, cur.Retention)
	var access podEventsAccess
	access.Found, access.Enabled, access.On = s.thanos.KubeAPIAccess(ref.ClusterID)
	rd := podEventsReadingOf(access, cur, k8sevents.LoadStatus(r.Context(), s.cache), ref.ClusterID, from, to, now)
	st := podEventsStoreOf(s)
	// Kayıtsız cluster'ın ve silinmiş dönemin satırı, hazır olmayan tablonun cevabı
	// yoktur: sorgu atılmaz. Kapalı kaydın eski olayları okunur.
	if !access.Found || st == nil || rd.Reason == podEventsReasonTable || !to.After(from) {
		writeJSON(w, podEventsResponse{podEventsReading: rd, Events: []podEventRow{}, From: from.UnixNano(), To: to.UnixNano()})
		return
	}
	s.serveCached(w, r, podEventsKey(id, rd, from, to), podEventsTTL, func(ctx context.Context) (any, error) {
		qctx, cancel := context.WithTimeout(ctx, podEventsTimeout)
		defer cancel()
		evs, truncated, err := st.K8sObjectEvents(qctx, ref.ClusterID, ref.Namespace, "Pod", ref.Name, from, to)
		if err != nil {
			return nil, err
		}
		out := podEventsResponse{podEventsReading: rd, Events: make([]podEventRow, 0, len(evs)), Truncated: truncated, From: from.UnixNano(), To: to.UnixNano()}
		for _, e := range evs {
			row := podEventRow{Last: e.Last.UnixNano(), Type: e.Type, Reason: e.Reason, Message: e.Message, Count: e.Count, Component: e.Component}
			if !e.First.IsZero() {
				row.First = e.First.UnixNano()
			}
			out.Events = append(out.Events, row)
		}
		return out, nil
	})
}
