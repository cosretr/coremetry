package logstore

import (
	"strings"
	"testing"
)

// 2026-12-31 — kısa ad parantez içindeki son terimse değer `)` işaretini de
// yutuyor, her yazımda çoğalan parantez sorguyu bozuyordu.
func TestExpandShorthandKeepsParens(t *testing.T) {
	s := &ESStore{}
	svc := func(v string) string {
		return "(service.name:" + v + " OR service_name:" + v + " OR serviceName:" + v + " OR ServiceName:" + v + ")"
	}
	for q, want := range map[string]string{
		`(service:x)`:                `(` + svc("x") + `)`,
		`service:x`:                  svc("x"),
		`service:(a OR b)`:           svc("(a OR b)"),
		`(foo:1 OR service:"a b")`:   `(foo:1 OR ` + svc(`"a b"`) + `)`,
		`service:a\(b\) AND bar`:     svc(`a\(b\)`) + ` AND bar`,
		`((service:x) AND foo:bar*)`: `((` + svc("x") + `) AND foo:bar*)`,
	} {
		if got := s.expandShorthand(q); got != want {
			t.Errorf("%s\n got %s\nwant %s", q, got, want)
		}
	}
	for _, q := range []string{`(trace:a OR level:warn)`, `level:(error OR warn)`, `(pod:y OR (host:z))`} {
		got := s.expandShorthand(q)
		if o, c := strings.Count(got, "("), strings.Count(got, ")"); o != c {
			t.Errorf("%s: %d açık, %d kapalı: %s", q, o, c, got)
		}
	}
}
