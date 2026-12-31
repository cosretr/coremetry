package logstore

import "testing"

// `_exists_:level` kısa adı değer aramasıyla aynı alanlara açılır; gerçek
// alan yolu, joker ve tırnak içi metin aynen kalır.
func TestExpandShorthandExists(t *testing.T) {
	s := &ESStore{}
	s.fields.SpanID = "ctx.span"
	const span = "(_exists_:ctx.span OR _exists_:span.id OR _exists_:span_id OR _exists_:spanId OR _exists_:SpanId)"
	for _, c := range []struct{ in, want string }{
		{"_exists_:span", span},
		{"NOT _exists_:span AND (_exists_:span)", "NOT " + span + " AND (" + span + ")"},
		{"_exists_:span.id", "_exists_:span.id"},
		{"_exists_:span*", "_exists_:span*"},
		{`x:"_exists_:span"`, `x:"_exists_:span"`},
	} {
		if got := s.expandShorthand(c.in); got != c.want {
			t.Errorf("expandShorthand(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
