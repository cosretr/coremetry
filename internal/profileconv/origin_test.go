package profileconv

import (
	"os"
	"regexp"
	"testing"
)

// Tablo önyüz testinden okunur: renk ile CoSRE kanıtı aynı ayrımı kullanır.
func TestFrameOriginMatchesFrontend(t *testing.T) {
	b, err := os.ReadFile("../../frontend/src/lib/profileMethods.test.ts")
	if err != nil {
		t.Fatal(err)
	}
	rows := regexp.MustCompile(`\['([^']+)', '(app|library|runtime)'\]`).FindAllStringSubmatch(string(b), -1)
	if len(rows) < 14 {
		t.Fatalf("önyüz tablosu okunamadı: %d satır", len(rows))
	}
	for _, r := range rows {
		if got := FrameOrigin(r[1]); string(got) != r[2] {
			t.Errorf("%s → %s, önyüz %s", r[1], got, r[2])
		}
	}
}
