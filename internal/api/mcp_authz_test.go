package api

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// v0.9.1136 (AI Faz 3.1, K7) — MCP yetki katmanının testleri.
//
// Olay/gerekçe: kapı (v0.9.14) yalnız KİMLİĞİ okuyordu (rate limit
// için); Claims.Role'e hiç bakmıyordu. mcp.go ve api.go yorumları
// "roller REST'te olduğu gibi MCP'de de geçerli" diyordu — yanlıştı.
// Somut sapma: GET /api/anomalies/active editor-kapılıydı, aynı
// satırları döndüren list_anomalies MCP'de kapısızdı.
//
// Üç sınıf pinlenir:
//  1. karar fonksiyonu (roleRank/roleSatisfies) — bilinmeyen rol ve
//     yazım-hatalı MinRole dâhil;
//  2. SIRA — rol reddi rate bütçesini TÜKETMEZ (mutasyon: iki bloğu
//     yer değiştir → bu test kırmızı);
//  3. spec filtresi — modele MinRole'ü aşan tool GÖSTERİLMEZ ve
//     çağrılamaz.
//
// Artı A7 kararının kaynak pini (REST ucu viewer'a indi).

func TestRoleSatisfiesMatrix(t *testing.T) {
	cases := []struct {
		name    string
		role    string
		minRole string
		want    bool
	}{
		{"viewer × açık tool", auth.RoleViewer, "", true},
		{"viewer × editor tool", auth.RoleViewer, auth.RoleEditor, false},
		{"viewer × admin tool", auth.RoleViewer, auth.RoleAdmin, false},
		{"editor × açık tool", auth.RoleEditor, "", true},
		{"editor × editor tool", auth.RoleEditor, auth.RoleEditor, true},
		{"editor × admin tool", auth.RoleEditor, auth.RoleAdmin, false},
		{"admin × açık tool", auth.RoleAdmin, "", true},
		{"admin × editor tool", auth.RoleAdmin, auth.RoleEditor, true},
		{"admin × admin tool", auth.RoleAdmin, auth.RoleAdmin, true},
		// Custom roller viewer'ın ALT kümesidir (auth.go:77-81) — açık
		// okumaları geçer, editor eşiğini geçmez. Bugünkü kapısız MCP
		// davranışını korur.
		{"custom rol × açık tool", "db-team", "", true},
		{"custom rol × editor tool", "db-team", auth.RoleEditor, false},
		// Kimliksiz: hiçbir kapıdan geçmez, MinRole "" olsa bile.
		{"boş rol × açık tool", "", "", false},
		{"boş rol × editor tool", "", auth.RoleEditor, false},
		// Yazım hatalı MinRole = KAPALI yön (fail-closed), admin bile.
		{"admin × yazım hatalı MinRole", auth.RoleAdmin, "editr", false},
		{"viewer × yazım hatalı MinRole", auth.RoleViewer, "Editor", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := roleSatisfies(tc.role, tc.minRole); got != tc.want {
				t.Fatalf("roleSatisfies(%q,%q)=%v, want %v", tc.role, tc.minRole, got, tc.want)
			}
		})
	}
}

func TestRoleRankOrdering(t *testing.T) {
	if !(roleRank(auth.RoleAdmin) > roleRank(auth.RoleEditor) &&
		roleRank(auth.RoleEditor) > roleRank(auth.RoleViewer) &&
		roleRank(auth.RoleViewer) == 0) {
		t.Fatalf("sıralama bozuk: admin=%d editor=%d viewer=%d",
			roleRank(auth.RoleAdmin), roleRank(auth.RoleEditor), roleRank(auth.RoleViewer))
	}
	if roleRank("") >= 0 {
		t.Fatalf("boş rol negatif olmalı, got %d", roleRank(""))
	}
	if roleRank("db-team") != roleRank(auth.RoleViewer) {
		t.Fatalf("custom rol viewer seviyesinde olmalı, got %d", roleRank("db-team"))
	}
}

// Kapının red metinleri: gereken rolü ve mevcut rolü ADIYLA söyler
// (modele okunur gider), yanlış-yapılandırma ayrı metinle görünür.
func TestMCPGateDenialMessages(t *testing.T) {
	s := &Server{}
	editorCall := mcp.GateCall{Kind: "tool", Name: "hypothetical_write_tool", MinRole: auth.RoleEditor}

	err := s.mcpGateDecide(auth.RoleViewer, "u1", editorCall, time.Now())
	if err == nil {
		t.Fatal("viewer editor-tool'u geçmemeliydi")
	}
	for _, want := range []string{"hypothetical_write_tool", "editor", "viewer"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("red metni %q içermiyor: %q", want, err)
		}
	}

	if err := s.mcpGateDecide("", "", editorCall, time.Now()); err == nil ||
		!strings.Contains(err.Error(), "authentication required") {
		t.Errorf("kimliksiz çağrı için 'authentication required' beklendi, got %v", err)
	}

	bad := mcp.GateCall{Kind: "tool", Name: "typo_tool", MinRole: "editr"}
	if err := s.mcpGateDecide(auth.RoleAdmin, "u1", bad, time.Now()); err == nil ||
		!strings.Contains(err.Error(), "unrecognized MinRole") {
		t.Errorf("yazım hatalı MinRole için yapılandırma reddi beklendi, got %v", err)
	}
}

// MUTASYON PİNİ — rol SORUSU rate sorusundan ÖNCE gelir. İki yönlü
// assert, çünkü tek yön mutasyonu kaçırıyor:
//
//	(a) rol reddi bütçe TÜKETMEZ — rol bloğunu rate sayacının ALTINA
//	    (b.count++ sonrasına) taşırsan bu yarısı kırmızı;
//	(b) bütçe DOLUYKEN rol reddi hâlâ ROL gerekçesini söyler — rol
//	    bloğunu rate LİMİT kontrolünün altına taşırsan bu yarısı
//	    kırmızı (yetkisiz istemci "rate limited" görür, sebebi
//	    görünmez olur).
func TestMCPGateRoleCheckPrecedesRate(t *testing.T) {
	denied := mcp.GateCall{Kind: "tool", Name: "editor_only", MinRole: auth.RoleEditor}
	open := mcp.GateCall{Kind: "tool", Name: "list_services"}
	at := time.Now()

	t.Run("rol reddi bütçe yakmaz", func(t *testing.T) {
		s := &Server{}
		for i := 0; i < mcpRateLimit+5; i++ {
			if err := s.mcpGateDecide(auth.RoleViewer, "viewer-1", denied, at); err == nil {
				t.Fatalf("çağrı %d reddedilmeliydi", i)
			}
		}
		if err := s.mcpGateDecide(auth.RoleViewer, "viewer-1", open, at); err != nil {
			t.Fatalf("rol reddi bütçe yakmış (sıra ters çevrilmiş): %v", err)
		}
	})

	t.Run("bütçe dolu olsa da gerekçe ROL", func(t *testing.T) {
		s := &Server{}
		for i := 0; i < mcpRateLimit; i++ {
			if err := s.mcpGateDecide(auth.RoleViewer, "viewer-2", open, at); err != nil {
				t.Fatalf("bütçe içi çağrı %d reddedildi: %v", i, err)
			}
		}
		err := s.mcpGateDecide(auth.RoleViewer, "viewer-2", denied, at)
		if err == nil {
			t.Fatal("rol reddi beklendi")
		}
		if strings.Contains(err.Error(), "rate limited") {
			t.Fatalf("rate sorusu rolün ÖNÜNE geçmiş: %v", err)
		}
		if !strings.Contains(err.Error(), auth.RoleEditor) {
			t.Fatalf("gerekçe rolü söylemeli: %v", err)
		}
	})
}

// Rate limiti geçen çağrılar için hâlâ ısırıyor (v0.9.14 sözleşmesi
// gevşemedi) ve kimlik başına ayrı bütçe.
func TestMCPGateRateStillBitesPerIdentity(t *testing.T) {
	s := &Server{}
	at := time.Now()
	open := mcp.GateCall{Kind: "tool", Name: "list_services"}

	for i := 0; i < mcpRateLimit; i++ {
		if err := s.mcpGateDecide(auth.RoleViewer, "a", open, at); err != nil {
			t.Fatalf("bütçe içi çağrı %d reddedildi: %v", i, err)
		}
	}
	err := s.mcpGateDecide(auth.RoleViewer, "a", open, at)
	if err == nil || !strings.Contains(err.Error(), "rate limited") {
		t.Fatalf("bütçe aşımı 'rate limited' vermeliydi, got %v", err)
	}
	if err := s.mcpGateDecide(auth.RoleViewer, "b", open, at); err != nil {
		t.Fatalf("ikinci kimliğin bütçesi ayrı olmalı: %v", err)
	}
}

// Kimliksiz context = red. mcpCallGate'in context okuma yolunu
// (auth.FromContext) gerçek entry point üzerinden pinler.
func TestMCPCallGateMissingClaimsDenied(t *testing.T) {
	s := &Server{}
	err := s.mcpCallGate(context.Background(), mcp.GateCall{Kind: "tool", Name: "list_services"})
	if err == nil || !strings.Contains(err.Error(), "authentication required") {
		t.Fatalf("claims'siz çağrı reddedilmeliydi, got %v", err)
	}
}

// Spec filtresi — property: süzülmüş kümede rolü AŞAN hiçbir tool
// kalmaz; admin her şeyi görür; viewer tam olarak MinRole>"" olanları
// kaybeder. Gerçek kayıt defteri + sentetik editor/admin tool'la
// koşar (bugün 33 tool'un tamamı "" olduğu için sentetik olmadan
// property boş yere yeşil kalırdı).
func TestToolsForRoleFiltersByMinRole(t *testing.T) {
	registry := append(mcptools.ToolList(mcptools.Deps{}),
		mcp.Tool{Name: "synthetic_editor_tool", MinRole: auth.RoleEditor},
		mcp.Tool{Name: "synthetic_admin_tool", MinRole: auth.RoleAdmin},
	)

	for _, role := range []string{auth.RoleViewer, auth.RoleEditor, auth.RoleAdmin, "db-team", ""} {
		got := toolsForRole(registry, role)
		for _, tool := range got {
			if !roleSatisfies(role, tool.MinRole) {
				t.Fatalf("rol %q için sızan tool: %s (MinRole %q)", role, tool.Name, tool.MinRole)
			}
		}
		names := map[string]bool{}
		for _, tool := range got {
			names[tool.Name] = true
		}
		switch role {
		case auth.RoleAdmin:
			if len(got) != len(registry) {
				t.Errorf("admin tüm tool'ları görmeli: %d/%d", len(got), len(registry))
			}
		case auth.RoleEditor:
			if names["synthetic_admin_tool"] || !names["synthetic_editor_tool"] {
				t.Errorf("editor kümesi yanlış: %v", names)
			}
		case auth.RoleViewer, "db-team":
			if names["synthetic_editor_tool"] || names["synthetic_admin_tool"] {
				t.Errorf("%s kümesinde yükseltilmiş tool var: %v", role, names)
			}
			// Viewer MinRole>"" olanların TAMAMINI kaybeder; gerçek kayıt
			// defterinde yükseltilmiş tool YOK (v0.10.1052 — read_source_code
			// v0.10.1050'deki editor'den viewer tabanına indi), yalnız iki sentetik.
			elevated := 0
			for _, tool := range registry {
				if tool.MinRole != "" {
					elevated++
				}
			}
			if elevated != 2 || len(got) != len(registry)-elevated {
				t.Errorf("%s N-%d tool görmeli: %d/%d", role, elevated, len(got), len(registry))
			}
		case "":
			if len(got) != 0 {
				t.Errorf("kimliksiz hiçbir tool görmemeli: %d", len(got))
			}
		}
	}
}

// Bugünkü duruş: 33 tool'un tamamı MinRole "" (salt-okunur + REST eşi
// viewer'a açık). Bir tool'a MinRole eklendiğinde bu test bilinçli
// olarak kırmızı yanar — REST eşinin kapısıyla eşleştiğini doğrula ve
// listeyi güncelle (mcptools/tools.go başlığındaki sözleşme).
//
// KAPSAM ÇİVİSİ (v0.9.1146): sayım da burada. Yeni bir tool eklenip bu
// dosya hiç açılmazsa yukarıdaki "hepsi viewer" cümlesi TARAMA olarak
// hâlâ yeşil kalır ama İNCELEME yapılmamış olur — sayı, yeni tool'un
// REST eşinin kapısına bakılmasını ZORUNLU kılan tek sinyal.
// mcptools/discovery_test.go'daki sayım kardeşi (aynı sayı, ayrı paket).
func TestAllShippedToolsAreViewerLevel(t *testing.T) {
	tools := mcptools.ToolList(mcptools.Deps{})
	// v0.9.1227 — 33: get_operation_health'in REST eşi GET /api/endpoints
	// kapısız (viewer-açık, api.go:690), MinRole "" ona eşit.
	// v0.9.1233 — 34: get_exception_samples'ın REST eşi
	// GET /api/exception-groups/{fp}/samples de kapısız (api.go:850;
	// aynı ailenin YAZMA uçları RequireAnyRole(editorRoles) ile sarılı,
	// tool yalnız okuma yapıyor), MinRole "" ona eşit.
	// v0.9.1244 — 36: list_teams'in REST eşi GET /api/services-metadata
	// (api.go:726) ve get_team_services'inki GET /api/services?ownerTeam=…
	// (api.go:576) de kapısız — takım atamaları Service Catalog'da her
	// role zaten görünür; ikisi de MinRole "". Takım AYARLARI (PUT
	// /api/settings/team-aliases) admin-kapılı KALDI: tool'lar alias
	// tablosunu bir çözümleyici olarak kullanıyor, İÇERİĞİNİ yayınlamıyor.
	// v0.10.468 — 36 → 39: entity_catalog.go (list_namespaces / list_workloads /
	// list_pods); REST eşleri GET /api/entities, /api/entity/services,
	// /api/services/{name}/pods — RequireRole'süz (viewer tabanı) → MinRole "".
	// v0.10.469 — 39 → 40: resolve_entity (katalog okuması, viewer).
	// v0.10.472 — 40 → 42: describe_attributes / find_attribute_by_value (REST eşleri
	// /api/attribute-keys, /api/services/{name}/attrs viewer).
	// v0.10.474 — 42 → 43: trace_stats (REST eşi /api/traces/aggregate viewer).
	// v0.10.475 — 43 → 44: build_link (saf link üretici, okuma yok).
	// v0.10.478 — 44 → 47: set/get/clear_context (kişisel sohbet durumu, viewer).
	// v0.10.545 — 47 → 48: list_deployments (REST eşi GET /api/changes, viewer).
	// v0.10.809 — product_guide (viewer; REST eşi yok, salt statik rehber).
	// v0.10.993 — 60 → 61: bubble_up (REST eşi GET /api/spans/bubbleup RequireRole'süz → MinRole ""; yalnız dış MCP,
	// sohbet kataloğu mcptools.ChatToolList ile 60'ta kalır).
	// v0.10.1050 — 61 → 62: read_source_code — REST eşi yok; sohbet-yalnız (dış
	// MCP'de kayıtlı değil), yalnız panel trace takibinde, oturum kullanıcısına ve
	// DevOps bağlıyken. v0.10.1050'de MinRole editor'dü (tek istisna); v0.10.1052
	// (operatör: "Kod okuma aracı viewer'lara da açılsın") "" — istisna YOK.
	// v0.10.1122 — 62 → 64: search_wiki / read_wiki_page — REST eşi yok; sohbet-yalnız (dış MCP'de kayıtlı
	// değil), oturum kullanıcısına ve wiki bilgisi açık + DevOps bağlıyken; MinRole "" (viewer).
	// v0.10.1133 — 64 → 65: resolve_oracle_operation — REST eşi GET /api/oracle/operations rol kapısız → MinRole "";
	// salt okuma (oracle_error_log kopyası), dış MCP'de kayıtlı, sohbette yalnız etkin Oracle kaynağı varken.
	// v0.10.1189 — 65 → 66: similar_incidents (CoSRE öğrenme Faz 3, vaka hafızası; salt okuma, REST eşi GET /api/cases/lookup kapısız → MinRole ""; onaysız taslak confirmed:false + uyarı).
	// v0.10.1207 — 66 → 67: resolve_business_code (kanal/fonksiyon kodu, operasyon, endpoint → servis; salt okuma, REST eşi yok → MinRole "").
	// v0.10.1208 — 67 → 68: search_code (Azure DevOps Code Search, servisin deposunda; koşullu + yalnız sohbet, salt okuma).
	// v0.10.1271 — 68 → 71: query_metrics / query_traces / query_logs (CoSRE adım 2; aile/enum tabanlı, kanıt zarflı; salt okuma, REST eşi yok → MinRole ""; sohbet + dış MCP).
	// v0.10.1275 — 71 → 72: pivot_from_trace (CoSRE adım 6; trace → pod → JVM → log + playbook, tek deterministik bileşik çağrı; salt okuma, REST eşi GET /api/trace-pods/metrics kapısız → MinRole ""; sohbet + dış MCP).
	// v0.10.1276 — 72 → 73: service_health_sweep (CoSRE adım 7; servisin pod / operasyon / fonksiyon / JVM taraması + sorunluların logları, tek deterministik bileşik çağrı; salt okuma, REST eşi yok → MinRole ""; sohbet + dış MCP).
	// v0.10.1284 — 73 → 74: explain_log_spike (AI SRE Faz 1a; log artışını ne açıklıyor — tepe + önceki pencereyle pod / seviye / desen payı, tek deterministik bileşik çağrı; salt okuma, REST eşleri /api/logs/timeseries + /api/logs/fieldstats viewer → MinRole ""; sohbet + dış MCP).
	// CoSRE faz D — 74 → 75: compare_baseline (ne değişti / neden yavaşladı; yalnız 5 dk MV, servis/endpoint vs önceki dönem / dün / geçen hafta + grafik bloğu; salt okuma, REST eşi yok → MinRole ""; sohbet + dış MCP).
	// v0.10.2449 — 75 → 80: endpoint_lookup / trace_where / repo_lookup / messaging_flow / downstream_calls (CoSRE endpoint, trace-nerede, repo, Kafka, aşağı bağımlılık soruları; salt okuma, REST eşi yok → MinRole ""; sohbet + dış MCP).
	// v0.10.2453 — 80 → 81: dependency_path (çok-atlamalı bağımlılık yolu, taban kıyası, olası kaynak, etki alanı; salt okuma, REST eşi yok → MinRole ""; sohbet + dış MCP).
	// v0.10.2465 — 81 → 82: traces_search (çıplak değer → cluster/env/namespace çözümü + Traces toplamları + deep link; salt okuma, REST eşi yok → MinRole ""; sohbet + dış MCP).
	// v0.10.2540 — 82 → 83: repo_overview (kod turunun depo özeti; koşullu + YALNIZ sohbet, dış MCP'de yok; salt okuma, MinRole "" — read_source_code ile aynı kapı).
	// 2026-12-29 — 83 → 84: find_db_table_usage (tablo adı → uygulama / bağlantı / çağrı sayısı; YALNIZ dış MCP, salt okuma; aynı veri /databases ve trace detayında viewer'a açık → MinRole "").
	if len(tools) != 84 { // v0.10.944 — 57 → 60: list_log_fields / list_metric_labels / compare_periods (CoSRE araştırma asistanı; üçü de viewer, REST eşleri /api/logs/fields, /api/metrics label okumaları ve servis RED kıyası kapısız)
		t.Errorf("katalog %d tool (84 bekleniyordu) — yeni tool'un REST eşinin kapısını (auth.RequireRole/"+
			"RequireAnyRole) kontrol et, MinRole'ü ona eşitle, sonra bu sayıyı güncelle", len(tools))
	}
	for _, tool := range tools {
		if tool.MinRole != "" {
			t.Errorf("%s MinRole=%q — REST eşinin kapısıyla eşleştiğini doğrula, sonra bu testi güncelle",
				tool.Name, tool.MinRole)
		}
	}
}

// MUTASYON PİNİ (spec filtresi) — copilot_chat.go tool kümesini role
// göre süzmeyi bırakırsa (toolsForRole çağrısı kalkarsa) burası
// kırmızı. Kaynak pini: filtre, spec listesi VE byName yürütme
// haritasının ikisini de beslemeli — yalnız specleri gizlemek modelin
// adı tahmin edip çağırmasını engellemez.
func TestChatSpecFilterWiredToRole(t *testing.T) {
	b, err := os.ReadFile("copilot_chat.go")
	if err != nil {
		t.Fatalf("copilot_chat.go okunamadı: %v", err)
	}
	src := string(b)
	// v0.10.993 — sohbet ChatToolList okur (dış-yalnız araçlar hariç); ToolList'e dönerse bubble_up sohbete sızar.
	// v0.10.1302 — araç setine göre ChatToolListFor (ChatToolList'in süzülmüş hâli).
	if !strings.Contains(src, "toolsForRole(mcptools.ChatToolListFor(") || strings.Contains(src, "mcptools.ToolList(") {
		t.Error("sohbet tool kümesi role göre SÜZÜLMÜYOR ya da tam kataloğu okuyor — toolsForRole(mcptools.ChatToolListFor(...), role) bekleniyor")
	}
	idxFilter := strings.Index(src, "toolsForRole(")
	idxByName := strings.Index(src, "byName[t.Name] = t.Handler")
	if idxFilter < 0 || idxByName < 0 || idxFilter > idxByName {
		t.Error("filtre byName yürütme haritasından ÖNCE uygulanmalı (gizlemek tek başına yetmez)")
	}
}

// A7 kaynak pini — REST ucu viewer'a indi ve silence YAZMALARI
// editor-kapılı KALDI. İkisi bir arada: sapma tablosu sıfır ve
// invariant #7 (viewer görür, yazmaz) bozulmadı.
func TestAnomaliesActiveIsViewerReadableSilenceWritesGated(t *testing.T) {
	b, err := os.ReadFile("api.go")
	if err != nil {
		t.Fatalf("api.go okunamadı: %v", err)
	}
	var activeLine string
	writes := map[string]string{
		`"POST   /api/anomalies/silences"`:             "",
		`"DELETE /api/anomalies/silences/{id}"`:        "",
		`"POST   /api/anomalies/silences/bulk-delete"`: "",
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.Contains(line, `"GET /api/anomalies/active"`) {
			activeLine = line
		}
		for pat := range writes {
			if strings.Contains(line, pat) {
				writes[pat] = line
			}
		}
	}
	if activeLine == "" {
		t.Fatal("GET /api/anomalies/active route'u bulunamadı")
	}
	if strings.Contains(activeLine, "auth.RequireRole") || strings.Contains(activeLine, "auth.RequireAnyRole") {
		t.Errorf("A7: /api/anomalies/active viewer-okunur olmalı (silence YAZMASI ayrı kapılı): %s",
			strings.TrimSpace(activeLine))
	}
	for pat, line := range writes {
		if line == "" {
			t.Errorf("%s route'u bulunamadı", pat)
			continue
		}
		if !strings.Contains(line, "auth.RequireAnyRole(editorRoles") {
			t.Errorf("silence yazması editor-kapılı KALMALI (A7 gerekçesinin dayanağı): %s",
				strings.TrimSpace(line))
		}
	}
}
