package mcptools

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcp"
)

func TestYearSlip(t *testing.T) {
	ist := time.FixedZone("", 3*3600)
	now := time.Date(2027, 1, 2, 9, 0, 0, 0, ist)
	for _, c := range []struct {
		name string
		from time.Time
		want string
	}{
		{"geçen yılın aynı günü", time.Date(2026, 1, 1, 22, 0, 0, 0, ist), "2027-01-01T22:00:00+03:00"},
		{"aralık geçen yılındır", time.Date(2025, 12, 31, 18, 0, 0, 0, ist), "2026-12-31T18:00:00+03:00"},
		{"doğru yıl", time.Date(2026, 12, 31, 18, 0, 0, 0, ist), ""},
		{"yılı düzeltmek de yetmiyor", time.Date(2026, 6, 1, 0, 0, 0, 0, ist), ""},
		{"bugün", time.Date(2027, 1, 2, 8, 0, 0, 0, ist), ""},
	} {
		got, ok := yearSlip(c.from, now, "7d", 30)
		if (c.want != "") != ok || ok && got.Format(time.RFC3339) != c.want {
			t.Errorf("%s: %v %v, istenen %q", c.name, got, ok, c.want)
		}
	}
	// Saklama süresi pencereyi kapsıyorsa bir yıl öncesi gerçek bir istektir.
	if _, ok := yearSlip(now.AddDate(-1, 0, 0), now, "400d", 30); ok {
		t.Error("saklanan pencere yıl hatası sayıldı")
	}
}

func TestComparePeriodsWrongYear(t *testing.T) {
	wall := time.Date(2027, 1, 2, 9, 0, 0, 0, time.UTC)
	a := comparePeriodsArgs{Service: "checkout", FromISO: "2026-01-02T05:00:00+03:00", ToISO: "2026-01-02T06:00:00+03:00"}
	chat := WithChatReads(context.Background())
	_, err := runComparePeriods(chat, Deps{}, nil, a, wall)
	if err == nil {
		t.Fatal("sohbette yanlış yıl hata dönmeli")
	}
	te := mcp.ClassifyToolError(err)
	if te.Error != mcp.ToolErrBadArgs || !te.Retryable || !strings.Contains(te.Hint, "aynı gün ve saat 2027-01-02T02:00:00Z") {
		t.Errorf("hata: %+v", te)
	}
	// Referans penceresi de denetlenir.
	b := comparePeriodsArgs{Service: "checkout", FromISO: "2027-01-02T05:00:00Z", ToISO: "2027-01-02T06:00:00Z",
		RefFromISO: "2026-01-01T05:00:00Z", RefToISO: "2026-01-01T06:00:00Z"}
	if _, err = runComparePeriods(chat, Deps{}, nil, b, wall); err == nil || !strings.Contains(err.Error(), "ref_from_iso") {
		t.Errorf("referans: %v", err)
	}
	// Dış istemcinin sözleşmesi değişmez: istek geçerli kalır.
	if _, err = runComparePeriods(context.Background(), Deps{}, nil, a, wall); err != nil {
		t.Errorf("dış istemci hata aldı: %v", err)
	}
}

func TestOpenProblemRefs(t *testing.T) {
	rows := make([]chstore.Problem, 0, openProblemRefsMax+3)
	for i := 0; i < openProblemRefsMax+3; i++ {
		rows = append(rows, chstore.Problem{ID: string(rune('a' + i)), Service: "orders-api", RuleName: "r"})
	}
	got := openProblemRefs(rows)
	if len(got) != openProblemRefsMax || got[0]["problem_id"] != chstore.ProblemDisplayID("a") || got[0]["service"] != "orders-api" {
		t.Errorf("kimlikler: %v", got)
	}
	if !chstore.IsProblemDisplayID(got[0]["problem_id"].(string)) {
		t.Error("dönen kimlik get_problem'e verilebilir olmalı")
	}
}
