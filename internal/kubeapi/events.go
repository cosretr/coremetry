package kubeapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const eventsPath = "/api/v1/events"

// Event — core/v1 Event'in okunan alanları. Namespace/Kind/Name olayın ANLATTIĞI
// nesnedir; cluster düzeyi nesnede (Node) Namespace boştur.
type Event struct {
	UID, ResourceVersion             string
	Namespace, Kind, Name, ObjectUID string
	Type, Reason, Message            string
	Component, Node                  string
	Count                            uint32
	First, Last                      time.Time
}

// wireEvent — API biçimi. Zamanlar string: bozuk tek alan sayfayı düşürmesin.
type wireEvent struct {
	Metadata struct {
		UID               string `json:"uid"`
		ResourceVersion   string `json:"resourceVersion"`
		CreationTimestamp string `json:"creationTimestamp"`
	} `json:"metadata"`
	InvolvedObject struct {
		Kind      string `json:"kind"`
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
		UID       string `json:"uid"`
	} `json:"involvedObject"`
	Type    string `json:"type"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
	Source  struct {
		Component string `json:"component"`
		Host      string `json:"host"`
	} `json:"source"`
	ReportingComponent string `json:"reportingComponent"`
	Count              int64  `json:"count"`
	FirstTimestamp     string `json:"firstTimestamp"`
	LastTimestamp      string `json:"lastTimestamp"`
	EventTime          string `json:"eventTime"`
	Series             struct {
		Count            int64  `json:"count"`
		LastObservedTime string `json:"lastObservedTime"`
	} `json:"series"`
}

// event — Last = bilinen zamanların en yenisi, Count = max(count, series.count, 1).
func (w *wireEvent) event() Event {
	created := parseTime(w.Metadata.CreationTimestamp)
	occurred := parseTime(w.EventTime)
	first := parseTime(w.FirstTimestamp)
	last := created
	for _, t := range []time.Time{first, occurred, parseTime(w.LastTimestamp), parseTime(w.Series.LastObservedTime)} {
		if t.After(last) {
			last = t
		}
	}
	if first.IsZero() {
		first = occurred
	}
	if first.IsZero() {
		first = created
	}
	if first.IsZero() {
		first = last
	}
	component := w.Source.Component
	if component == "" {
		component = w.ReportingComponent
	}
	return Event{
		UID: w.Metadata.UID, ResourceVersion: w.Metadata.ResourceVersion,
		Namespace: w.InvolvedObject.Namespace, Kind: w.InvolvedObject.Kind,
		Name: w.InvolvedObject.Name, ObjectUID: w.InvolvedObject.UID,
		Type: w.Type, Reason: w.Reason, Message: cutMessage(w.Message),
		Component: component, Node: w.Source.Host,
		Count: uint32(min(max(w.Count, w.Series.Count, 1), math.MaxUint32)),
		First: first, Last: last,
	}
}

func parseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s) // kesirli saniyeyi de okur
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

// cutMessage — 4 KiB'ta, rune ortasından bölmeden keser.
func cutMessage(s string) string {
	if len(s) <= maxMessage {
		return s
	}
	n := maxMessage
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return strings.Clone(s[:n]) // büyük dizgeyi bellekte tutma
}

// ListEvents — bütün namespace'lerin olaylarını sayfa sayfa verir. Dönen sürüm
// WatchEvents'in başlangıcıdır. Sayfalar arasında sürüm eskirse ErrGone: baştan
// listelenir (page'e verilmiş olaylar tekrar gelir, çağıran uid ile ayıklar).
func (c *Client) ListEvents(ctx context.Context, page func([]Event) error) (string, error) {
	var rv, cont string
	for first := true; ; first = false {
		q := url.Values{"limit": {strconv.Itoa(listPageLimit)}}
		if cont != "" {
			q.Set("continue", cont)
		}
		pctx, cancel := context.WithTimeout(ctx, listTimeout)
		body, err := c.getBody(pctx, eventsPath, q, maxListBytes)
		cancel()
		if err != nil {
			return "", err
		}
		var list struct {
			Metadata struct {
				ResourceVersion string `json:"resourceVersion"`
				Continue        string `json:"continue"`
			} `json:"metadata"`
			Items []wireEvent `json:"items"`
		}
		if err := json.Unmarshal(body, &list); err != nil {
			return "", c.notAPI()
		}
		if first {
			// İlk sayfanın sürümü: izleme buradan başlarsa arada olay kaçmaz.
			rv = list.Metadata.ResourceVersion
		}
		if len(list.Items) > 0 {
			events := make([]Event, len(list.Items))
			for i := range list.Items {
				events[i] = list.Items[i].event()
			}
			if err := page(events); err != nil {
				return "", err
			}
		}
		next := list.Metadata.Continue
		if next == "" {
			if rv == "" {
				return "", c.errf(CodeAPIError, "API sunucusu liste sürümü vermedi")
			}
			return rv, nil
		}
		if next == cont {
			return "", c.errf(CodeAPIError, "API sunucusu aynı sayfayı yineliyor")
		}
		cont = next
	}
}

func (c *Client) notAPI() error {
	return c.errf(CodeAPIError, "yanıt Kubernetes API biçiminde değil; adresin web konsolu değil API sunucusu olduğunu doğrulayın")
}

// WatchEvents — resourceVersion'dan sonraki olayları on'a verir. Sunucu süre
// dolunca kapatır: (lastRV, nil) döner, çağıran oradan sürdürür. lastRV hata
// hâlinde de geçerlidir ve yalnız on'un kabul ettiği olaya kadar ilerler.
// ErrGone'da sürüm işe yaramaz, yeniden listelenir. alive (nil olabilir) izleme
// kabul edilince ve gelen her satırda çağrılır. current yalnız yer iminde (BOOKMARK)
// true: sunucu o ana kadarki her olayı verdi. 200 tek başına bunu söylemez, ardından
// 410 gelebilir.
func (c *Client) WatchEvents(ctx context.Context, resourceVersion string, alive func(current bool), on func(Event) error) (string, error) {
	if alive == nil {
		alive = func(bool) {}
	}
	lastRV := resourceVersion
	wctx, cancel := context.WithTimeout(ctx, c.watchLimit)
	defer cancel()
	q := url.Values{
		"watch":               {"1"},
		"allowWatchBookmarks": {"true"},
		"timeoutSeconds":      {strconv.Itoa(int(WatchFor / time.Second))},
	}
	if resourceVersion != "" {
		q.Set("resourceVersion", resourceVersion)
	}
	resp, err := c.get(wctx, eventsPath, q)
	if err != nil {
		return lastRV, err
	}
	defer resp.Body.Close()
	alive(false)

	br := bufio.NewReaderSize(resp.Body, 64<<10)
	var buf []byte
	for {
		line, tooLong, readErr := readLine(br, buf[:0])
		buf = line
		if readErr != nil && readErr != io.EOF {
			return lastRV, c.netErr(wctx, readErr)
		}
		// Sınırı aşan satır atlanır: hata dönseydi aynı sürümden yeniden
		// bağlanan çağıran hep aynı satıra takılırdı.
		if line = bytes.TrimSpace(line); len(line) > 0 && !tooLong {
			rv, bookmark, err := c.watchLine(line, on)
			if err != nil {
				return lastRV, err
			}
			if rv != "" {
				lastRV = rv
			}
			alive(bookmark)
		}
		if readErr == io.EOF {
			return lastRV, nil
		}
	}
}

// watchLine — tek izleme nesnesi; ilerlenecek sürümü ve yer imi olup olmadığını döner.
func (c *Client) watchLine(line []byte, on func(Event) error) (rv string, bookmark bool, err error) {
	var env struct {
		Type   string          `json:"type"`
		Object json.RawMessage `json:"object"`
	}
	if err := json.Unmarshal(line, &env); err != nil || env.Type == "" {
		return "", false, c.notAPI()
	}
	if env.Type == "ERROR" {
		var st struct {
			Code int `json:"code"`
		}
		_ = json.Unmarshal(env.Object, &st) // kod yoksa 0: genel hata
		if st.Code == 0 {
			return "", false, c.errf(CodeAPIError, "API sunucusu izlemeyi hatayla bitirdi")
		}
		return "", false, c.statusErr(st.Code)
	}
	var w wireEvent
	if err := json.Unmarshal(env.Object, &w); err != nil {
		return "", false, c.notAPI()
	}
	if env.Type == "ADDED" || env.Type == "MODIFIED" {
		if err := on(w.event()); err != nil {
			return "", false, err
		}
	}
	return w.Metadata.ResourceVersion, env.Type == "BOOKMARK", nil // BOOKMARK ve DELETED yalnız sürümü ilerletir
}

// readLine — satırı dst'ye ekler; maxLineBytes'ı aşanın kalanını okuyup atar.
func readLine(br *bufio.Reader, dst []byte) (line []byte, tooLong bool, err error) {
	for {
		part, err := br.ReadSlice('\n')
		if !tooLong && len(dst)+len(part) > maxLineBytes {
			tooLong, dst = true, dst[:0]
		}
		if !tooLong {
			dst = append(dst, part...)
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return dst, tooLong, err
		}
	}
}

// Access — Check'in sonucu. Status: HTTP kodu, yanıt hiç gelmediyse 0.
type Access struct {
	Resource  string
	OK        bool
	Status    int
	ErrorCode string
	Error     string
}

// Check — token olayları okuyabiliyor mu: limit=1 ile listeler. Okunan tek kaynak
// olaylardır; okunmayan kaynak burada da sınanmaz.
func (c *Client) Check(ctx context.Context) Access {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	a := Access{Resource: "events"}
	body, err := c.getBody(ctx, eventsPath, url.Values{"limit": {"1"}}, maxCheckBytes)
	var list struct {
		Kind string `json:"kind"`
	}
	if err == nil && (json.Unmarshal(body, &list) != nil || !strings.HasSuffix(list.Kind, "List")) {
		err = c.notAPI()
	}
	if err != nil {
		a.Error = err.Error()
		a.ErrorCode, a.Status = CodeOf(err)
		return a
	}
	a.OK, a.Status = true, http.StatusOK
	return a
}
