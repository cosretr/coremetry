package api

// chat_telemetry_cue_test.go — v0.10.2465 (operator-reported, prod 2026-11-22):
// telemetriyi açıkça soran soru ("son 1 saat … url'inde X içeren … çağrı /
// trace") yüklü envanterde eşleşse de kaynak sorusunu almaz; lookup router'da
// endpoint_lookup(url=X, range_s=pencere). Çıplak envanter terimi soruyu alır.

import (
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/mcptools"
)

func TestExplicitTelemetryAsk(t *testing.T) {
	for _, c := range []struct {
		q    string
		want bool
	}{
		// operatörün sorusu (sentetik parça) + varyantlar
		{"Son 1 saat içerisinde url'inde c1ocp içeren bir servis çağrımı veya trace'i var mı?", true},
		{"son 30 dakikada endpoint'inde c1ocp geçen çağrı var mı", true},
		{"c1ocp içeren trace var mı", true},
		{"url'inde c1ocp içeren istek var mı", true},
		{"orders-api trace'lerinde hata var mı", true},
		{"son 2 saatte c1ocp", true},
		{"4bf92f3577b34da6a3ce929d0e0e4736 trace'i nerede", true},
		{"https://api.example.com/v1/orders çağrılıyor mu", true},
		{"orders-api p95 latency ne durumda", true},
		{"billing-api hata oranı", true},
		// belirsiz / başka kaynak: kaynak sorusu kalır
		{"c1ocp", false},
		{"c1ocp hangi ekipte", false},
		{"c1ocp sunucuları hangi ortamda", false},
		{"c1ocp url'i nedir", false}, // envanterde de URL sütunu olabilir
		{"envanterde c1ocp içeren url var mı", false},
		{"wikide trace nasıl açılır", false},
		{"trace nedir", false},
		{"opentelemetry trace nasıl eklenir", false},
		// v0.10.2569 — prod eval ChatDetail soruları (kaynak sorusuna düşüyorlardı).
		{"kasa-api 5xx dönen istekleri göster", true},
		{"sepet-svc'de 404 dönen istekler hangi endpoint'te", true},
		{"show me 503 responses for kasa-api", true},
		{"returning 404 for odeme-gw?", true},
		{"4xx oranı kasa-api", true},
		{"kasa-api'de ilk hata ne zaman görüldü", true},
		{"sepet-svc loglarında ilk hata", true},
		{"en eski log satırı hangisi", true},
		{"earliest warning in sepet-svc logs", true},
		{"sepet-svc uyarı logları", true},
		{"odeme-gw bağlantı havuzu doldu mu", true},
		{"sepet-svc datasource kullanımı", true},
		{"kasa-api hikari active connections", true},
		{"connection pool exhausted on kasa-api?", true},
		{"odeme-gw thread sayısı arttı mı", true},
		{"bu pod'un logları", true},
		{"hata var mı", true},
		{"son 5xx'ler", true},
		{"thread durumu nasıl", true},
		{"geçen salı odeme-gw'de sorun var mıydı", true},
		// v0.10.2591 — prod eval ev-mxbqr8i9-e2f4: saat aralığı, hafta sonu,
		// servis + exception tipi kaynak sorusuna düşüyordu.
		{"saat 14 ile 16 arası kasa-api", true},
		{"14:00-16:00 arası kasa-api", true},
		{"hafta sonu kasa-api'de bir şey oldu mu", true},
		{"kasa-api'de \"NullPointerException\" ilk ne zaman çıktı", true},
		{"NullPointerException nedir", false},
		{"en çok lag olan kafka consumer group hangisi", true},
		{"3 gün önce kasa-api nasıldı", true},
		{"önceki gün odeme-gw yavaş mıydı", true},
		{"2 gün önce sabah kasa-api", true},
		{"geçen cuma akşam sepet-svc", true},
		{"geçen pazartesi kasa-api deploy'u", true},
		{"kasa-api-7d9f8-x2k4p pod'unda ne oluyor", true},
		{"KASA-API-7D9F8-X2K4P nasıl", true},
		{"son durum ne, kasa-api-7d9f8-x2k4p.", true},
		{"log-ajani-b7x2q pod'unun durumu", true},
		{"odeme-gw-0 pod'u neden yeniden başladı", true},
		{"dün gece kasa-api", true},
		{"kasa-api hangi ekipte", false},
		{"kasa-api sahibi kim", false},
		{"orders-api-v2 hangi namespace'te", false},
		{"envanterde hata içeren satırlar", false},
		{"wikide log nasıl açılır", false},
		{"log nedir", false},
		{"srv-app-01 sunucusu hangi ekipte", false},
		{"Sık karşılaşılan cache refresh hataları nelerdir?", false},
		{"ACM cache refresh hatası nasıl çözülür", false},
		{"log saklama süresi ne kadar", false},
		// v0.10.2572 — prod: sunucu künyesi soruları kaynak sorusunda kalır.
		{"lckhsdbp02 sunucu bilgileri cpu memory nedir", false},
		{"WCCO21VV sunucusu detayları", false},
		{"xosdkawp02 sunucu backupı ne zaman alınıyor", false},
		{"pp99 daki 9 saniyelik istekler neden görülmüyor", true},
		{"", false},
	} {
		if got := explicitTelemetryAsk(c.q); got != c.want {
			t.Errorf("explicitTelemetryAsk(%q) = %v, want %v", c.q, got, c.want)
		}
	}
}

func TestLookupAskValueAndURLFragment(t *testing.T) {
	for _, c := range []struct {
		q, tool, key, val, rangeS string
	}{
		// çıplak değer → traces_search (cluster → env → namespace → url çözümü araçta)
		{"Son 1 saat içerisinde url'inde c1ocp içeren bir servis çağrımı veya trace'i var mı?", mcptools.TracesSearchName, "value", "c1ocp", "3600"},
		{"son 30 dakikada endpoint'inde c1ocp geçen çağrı var mı", mcptools.TracesSearchName, "value", "c1ocp", "1800"},
		{"c1ocp içeren trace var mı", mcptools.TracesSearchName, "value", "c1ocp", ""},
		{"c1ocp'te trace var mı", mcptools.TracesSearchName, "value", "c1ocp", ""},
		{"son 2 saatte c1 cluster'ında çağrı var mı", mcptools.TracesSearchName, "value", "c1", "7200"},
		// yol biçimli parça → endpoint_lookup url
		{"son 15 dk url'i /v1/orders içeren hatalı çağrılar", mcptools.EndpointLookupName, "url", "/v1/orders", "900"},
	} {
		a := lookupAskFor(c.q)
		if a.Tool != c.tool {
			t.Fatalf("%q → %q (%s), want %s", c.q, a.Tool, a.Why, c.tool)
		}
		if a.Args[c.key] != c.val || a.Args["range_s"] != c.rangeS {
			t.Errorf("%q args = %v, want %s=%q range_s=%q", c.q, a.Args, c.key, c.val, c.rangeS)
		}
	}
	// komşu: geçen hafta pencere ifadesi, parça değil; v0.10.2449 domain dalı aynen.
	if f := lookupURLFragment(guidedTokens(normalizeGuidedMsg("geçen hafta trace var mı"))); f != "" {
		t.Errorf("geçen hafta parça sayıldı: %q", f)
	}
	if a := lookupAskFor("api.example.com bu domainin çözdüğü podu soruyorum"); a.Tool != mcptools.EndpointLookupName || a.Args["domain"] != "api.example.com" || a.Args["url"] != "" {
		t.Errorf("domain dalı değişti: %+v", a)
	}
	if hint := lookupLoopPromptTR(lookupAskFor("c1ocp içeren trace var mı")); !strings.Contains(hint, "traces_search(value=c1ocp)") {
		t.Errorf("ipucu: %s", hint)
	}
}

func TestLiveServiceTelemetryAsk(t *testing.T) {
	svcs, envs := []string{"kasa-api", "sepet-svc"}, []string{"prod"}
	for _, c := range []struct {
		q    string
		want bool
	}{
		{"kasa-api sağlığı nasıl?", true},
		{"kasa-api hangi bağımlılıkları var?", true},
		{"kasa-api kafka kuyruğunda birikme var mı", true},
		{"kasa-api için aynı tabloyu dünle karşılaştır", true},
		{"kasa-api", false},                      // çıplak ad: kaynak sorusu kalır
		{"envanterde kasa-api sağlığı", false},   // kaynağı adıyla anan
		{"kasa-api nedir", false},                // tanım
		{"bilinmeyen-svc sağlığı nasıl?", false}, // katalogda yok
	} {
		if got := liveServiceTelemetryAsk(c.q, svcs, envs); got != c.want {
			t.Errorf("%q: %v, beklenen %v", c.q, got, c.want)
		}
	}
}
