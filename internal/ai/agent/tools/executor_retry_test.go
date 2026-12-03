package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// v0.10.2533 (chat-improvement dilim 5) — yeniden denenebilir hatadan
// sonra özdeş çağrıya BİR yürütme hakkı. Hata ipucu (backend_unavailable)
// modele "BİR kez daha dene" diyor; muhafız ise işareti yürütmeden önce
// koyduğu için bu tekrar repeated_call alıyordu (sohbette "önbellekten").
//
// Tablo: her satır aynı (ad, argüman) çağrısının art arda sonuçlarını
// (handler dönüşü sırası) ve beklenen Kind dizisini tutar.
func TestExecutorRetryOnceTable(t *testing.T) {
	refused := errors.New("dial tcp 10.0.0.1:9200: connect: connection refused") // backend_unavailable, retryable
	badArgs := errors.New("decode args: unexpected EOF")                         // bad_args, retryable değil
	cases := []struct {
		name    string
		on      bool
		returns []error // handler'ın sırayla dönüşü (nil = başarı)
		want    []string
		runs    int
	}{
		{"kapalı: hatadan sonra tekrar reddedilir (bugünkü yol)", false, []error{refused, nil}, []string{KindError, KindRepeated, KindRepeated}, 1},
		{"açık: yeniden denenebilir hata → bir tekrar yürür, sonra muhafız", true, []error{refused, nil}, []string{KindError, KindOK, KindRepeated}, 2},
		{"açık: ikinci yeniden denenebilir hata yeni hak açmaz", true, []error{refused, refused, nil}, []string{KindError, KindError, KindRepeated, KindRepeated}, 2},
		{"açık: başarının tekrarı bugünkü gibi reddedilir", true, []error{nil}, []string{KindOK, KindRepeated}, 1},
		{"açık: yeniden denenemez hata hak açmaz", true, []error{badArgs, nil}, []string{KindError, KindRepeated}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runs := 0
			x := NewExecutor(map[string]Handler{"query_logs": func(context.Context, json.RawMessage) (any, error) {
				i := runs
				runs++
				if i < len(tc.returns) && tc.returns[i] != nil {
					return nil, tc.returns[i]
				}
				return map[string]any{"ok": true}, nil
			}}, nil, Hooks{}).WithRetryOnce(tc.on)
			var got []string
			for i := range tc.want {
				// anahtar sırası değişse de aynı çağrı (kanonik anahtar)
				args := json.RawMessage(`{"service":"svc-a","range_s":600}`)
				if i%2 == 1 {
					args = json.RawMessage(`{"range_s":600,"service":"svc-a"}`)
				}
				if w := x.WouldRepeat("query_logs", args); w != (i > 0 && tc.want[i] == KindRepeated) {
					t.Errorf("çağrı %d: WouldRepeat=%v, Call ile uyuşmuyor", i, w)
				}
				oc := x.Call(context.Background(), "query_logs", args)
				got = append(got, oc.Kind)
				if oc.Kind == KindRepeated && (oc.Executed || oc.Content != RepeatedCallJSON) {
					t.Errorf("çağrı %d: tekrar yürütülmemeli: %+v", i, oc)
				}
			}
			if fmt.Sprint(got) != fmt.Sprint(tc.want) || runs != tc.runs {
				t.Fatalf("kinds %v (handler %d kez), want %v (%d kez)", got, runs, tc.want, tc.runs)
			}
		})
	}
	// Farklı argümanın hakkı ayrı: bir anahtarın hakkı ötekini açmaz.
	x := NewExecutor(map[string]Handler{"t": func(context.Context, json.RawMessage) (any, error) { return nil, refused }}, nil, Hooks{}).WithRetryOnce(true)
	x.Call(context.Background(), "t", json.RawMessage(`{"a":1}`))
	x.Call(context.Background(), "t", json.RawMessage(`{"a":2}`))
	x.Call(context.Background(), "t", json.RawMessage(`{"a":2}`)) // a=2 hakkını kullandı
	if oc := x.Call(context.Background(), "t", json.RawMessage(`{"a":2}`)); oc.Kind != KindRepeated {
		t.Fatalf("a=2 ikinci tekrar reddedilmeli: %+v", oc)
	}
	if oc := x.Call(context.Background(), "t", json.RawMessage(`{"a":1}`)); oc.Kind != KindError || !strings.Contains(oc.Content, `"retryable":true`) {
		t.Fatalf("a=1 hakkı ayrı: %+v", oc)
	}
}
