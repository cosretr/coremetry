package api

import (
	"strings"
	"testing"
	"time"
)

func TestSanitizePresencePage(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"/service?name=orders", "/service?name=orders"},
		{"  /trace/4bf9  ", "/trace/4bf9"},
		{"https://x/y", ""},
		{"/a\nb", ""},
		{"", ""},
	} {
		if got := sanitizePresencePage(c.in); got != c.want {
			t.Errorf("%q → %q, want %q", c.in, got, c.want)
		}
	}
	long := "/" + strings.Repeat("ş", 300)
	if got := sanitizePresencePage(long); len(got) > presencePageMaxBytes || !strings.HasPrefix(got, "/ş") {
		t.Errorf("uzun yol rune sınırında kesilmeli: %d bayt", len(got))
	}
}

func TestShouldWritePage(t *testing.T) {
	pt := &pageTracker{last: map[string]presencePage{}}
	t0 := time.Unix(1_800_000_000, 0)
	if !pt.shouldWritePage("u", "/a", t0) {
		t.Fatal("ilk sayfa yazılır")
	}
	if pt.shouldWritePage("u", "/b", t0.Add(3*time.Second)) {
		t.Error("10 sn dolmadan sayfa değişimi yazılmaz")
	}
	if !pt.shouldWritePage("u", "/b", t0.Add(11*time.Second)) {
		t.Error("10 sn sonra değişim yazılır")
	}
	if pt.shouldWritePage("u", "/b", t0.Add(40*time.Second)) {
		t.Error("aynı sayfa dakikadan önce yeniden yazılmaz")
	}
	if !pt.shouldWritePage("u", "/b", t0.Add(72*time.Second)) {
		t.Error("aynı sayfa dakikada bir tazelenir")
	}
	if pt.shouldWritePage("", "/b", t0) || pt.shouldWritePage("u", "", t0) {
		t.Error("boş kullanıcı / sayfa yazılmaz")
	}
}

func TestShapePresencePagesOnlineWindow(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UnixNano()
	got := shapePresencePages(map[string]presencePage{
		"fresh": {Page: "/problems", At: now - int64(time.Minute)},
		"stale": {Page: "/logs", At: now - int64(10*time.Minute)},
	}, now)
	if _, ok := got["stale"]; ok || got["fresh"].Page != "/problems" {
		t.Errorf("yalnız çevrimiçi penceresi: %+v", got)
	}
}
