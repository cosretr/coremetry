package api

import (
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestServiceAttrValuesKeyCarriesEveryInput(t *testing.T) {
	rel := chstore.AttrWindow{Since: time.Hour}
	at := time.Unix(1_800_000_000, 0)
	abs := chstore.AttrWindow{From: at, To: at.Add(time.Hour), Since: time.Hour}
	base := serviceAttrValuesKey("cart", "http.route", rel, 200, "")
	if base != serviceAttrValuesKey("cart", "http.route", rel, 200, "") {
		t.Fatal("aynı girdi farklı anahtar üretti")
	}
	seen := map[string]string{"temel": base}
	for name, k := range map[string]string{
		"servis":         serviceAttrValuesKey("order", "http.route", rel, 200, ""),
		"alan":           serviceAttrValuesKey("cart", "url.path", rel, 200, ""),
		"süre":           serviceAttrValuesKey("cart", "http.route", chstore.AttrWindow{Since: 6 * time.Hour}, 200, ""),
		"mutlak pencere": serviceAttrValuesKey("cart", "http.route", abs, 200, ""),
		"tavan":          serviceAttrValuesKey("cart", "http.route", rel, 50, ""),
		"arama":          serviceAttrValuesKey("cart", "http.route", rel, 200, "pay"),
		"servissiz":      attrValuesKey("http.route", "1h", time.Time{}, time.Time{}, 200, ""),
		"ayırıcılı":      serviceAttrValuesKey(`cart":q="x`, "http.route", rel, 200, ""),
	} {
		for other, o := range seen {
			if k == o {
				t.Errorf("%s ile %s aynı anahtar: %s", name, other, k)
			}
		}
		seen[name] = k
	}
}

func TestAttrValuesLike(t *testing.T) {
	for in, want := range map[string]string{"pay": "%pay%", "pay*": "pay%", "p?y": "p_y"} {
		if got := attrValuesLike(in); got != want {
			t.Errorf("%q → %q, beklenen %q", in, got, want)
		}
	}
}
