package chstore

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Hazır panoların Türkçe metinleri ↔ önyüz çeviri tablosu
// (frontend/src/lib/dashboardSeedText.json). Önyüz çeviriyi yalnız kayıtlı
// metin `tr` ile BİREBİR aynıysa gösterir (kullanıcının düzenlediği pano
// değişmez); preset metni değişip tablo unutulursa burası kırılır.
func TestDashboardSeedTextMatchesPresets(t *testing.T) {
	raw, err := os.ReadFile("../../frontend/src/lib/dashboardSeedText.json")
	if err != nil {
		t.Fatal(err)
	}
	var table map[string]map[string]struct{ TR, EN string }
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	used := 0
	for _, d := range presetDashboards() {
		texts := map[string]string{"description": d.Description}
		var ps []struct {
			ID, Title string
			Config    struct{ Text string }
		}
		if err := json.Unmarshal(d.Panels, &ps); err != nil {
			t.Fatal(err)
		}
		for _, p := range ps {
			texts[p.ID] = p.Title
			if p.Config.Text != "" {
				texts[p.ID] = p.Config.Text
			}
		}
		for id, text := range texts {
			e, ok := table[d.ID][id]
			if !ok {
				if strings.ContainsAny(text, "çğışöüÇĞİŞÖÜ") {
					t.Errorf("%s/%s çevrilmemiş: %q", d.ID, id, text)
				}
				continue
			}
			used++
			if e.TR != text {
				t.Errorf("%s/%s preset metni değişti: %q", d.ID, id, text)
			}
			if e.EN == "" || strings.ContainsAny(e.EN, "çğışöüÇĞİŞÖÜ") {
				t.Errorf("%s/%s EN: %q", d.ID, id, e.EN)
			}
		}
	}
	total := 0
	for _, m := range table {
		total += len(m)
	}
	if used != total {
		t.Errorf("tabloda karşılığı olmayan satır var: %d kullanıldı, %d satır", used, total)
	}
}
