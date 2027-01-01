package api

// v0.10.1072 — problem_priority.inboxKeepSourcePriority ayarının PUT kuralları.
// Liste yalnız bildirim önceliğini ve Problem birleşmesinde sahipliği besler;
// ekran önceliğini değiştirmez (inbox_view_priority.go).

import (
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// TestValidateInboxKeepPatterns — PUT doğrulaması (chstore'daki tek kural).
// Geniş kalıp ("*:*", "*-*") yalnız-yıldız kontrolünü atlatıyordu; artık
// literal önek + en az 3 literal karakter şart. Sayı tavanı normalize
// (tekilleştirilmiş, boşsuz) liste üzerinde.
func TestValidateInboxKeepPatterns(t *testing.T) {
	dups := make([]string, 0, 25)
	for i := 0; i < 25; i++ {
		dups = append(dups, "builtin-*", "")
	}
	ok := [][]string{nil, {}, chstore.DefaultInboxKeepSourcePriority(), {"", "  "}, {"slo:checkout:*"}, dups}
	for _, in := range ok {
		if err := chstore.ValidateInboxKeepSourcePriority(in); err != nil {
			t.Errorf("%q reddedildi: %v", in, err)
		}
	}
	many := make([]string, 0, 21)
	for i := 0; i < 21; i++ {
		many = append(many, "rule-"+strings.Repeat("x", i+1))
	}
	bad := [][]string{{"*"}, {" ** "}, {"*:*"}, {"*-*"}, {"*error_rate"}, {"a*b"}, {"ab*"},
		{strings.Repeat("a", 129)}, many}
	for _, in := range bad {
		if err := chstore.ValidateInboxKeepSourcePriority(in); err == nil {
			t.Errorf("%q kabul edildi", in)
		}
	}
}

// TestPutProblemPriorityKeepsStoredList — PUT gövdesi KAYITLI değerin
// üstüne çözülür: alanı göndermeyen istemci kayıtlı listeyi (operatörün
// `[]` ile kapattığı dahil) varsayılana döndürmez.
func TestPutProblemPriorityKeepsStoredList(t *testing.T) {
	custom := []string{"db-health:*"}
	empty := []string{}
	cases := []struct {
		name   string
		stored *[]string
		body   string
		want   []string
	}{
		{"alan yok → kayıtlı özel liste kalır", &custom, `{"bigBreachRatio":3,"staleCriticalHours":4}`, custom},
		{"alan yok → kayıtlı [] kalır (istisna kapalı)", &empty, `{"bigBreachRatio":3,"staleCriticalHours":4}`, []string{}},
		{"alan var → gövde kazanır", &custom, `{"bigBreachRatio":3,"staleCriticalHours":4,"inboxKeepSourcePriority":["builtin-*"]}`, []string{"builtin-*"}},
		{"açık null → varsayılan", &custom, `{"bigBreachRatio":3,"staleCriticalHours":4,"inboxKeepSourcePriority":null}`, chstore.DefaultInboxKeepSourcePriority()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			stored := chstore.ProblemPriorityConfig{BigBreachRatio: 2, StaleCriticalHours: 4, InboxKeepSourcePriority: c.stored}
			got, err := decodeProblemPriorityPut(stored, strings.NewReader(c.body))
			if err != nil {
				t.Fatal(err)
			}
			list := chstore.NormalizeProblemPriority(got).InboxKeepSourcePriorityList()
			if strings.Join(list, ",") != strings.Join(c.want, ",") || len(list) != len(c.want) {
				t.Fatalf("liste = %q, want %q", list, c.want)
			}
			if got.BigBreachRatio != 3 {
				t.Errorf("gövde alanı uygulanmadı: %+v", got)
			}
		})
	}
	// Decode kayıtlı değerin dizisini yerinde ezmez.
	if custom[0] != "db-health:*" {
		t.Errorf("kayıtlı dilim yerinde değişti: %q", custom)
	}
	// Alanı hiç göndermeyen gövde staleCriticalHours'ı da KAYITLI değerde tutar.
	got, _ := decodeProblemPriorityPut(chstore.ProblemPriorityConfig{BigBreachRatio: 2, StaleCriticalHours: 0}, strings.NewReader(`{"bigBreachRatio":3}`))
	if got.StaleCriticalHours != 0 {
		t.Errorf("kayıtlı staleCriticalHours 0 (kapalı) ezildi: %v", got.StaleCriticalHours)
	}
}
