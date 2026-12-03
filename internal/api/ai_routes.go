package api

import (
	"net/http"

	"github.com/cilcenk/coremetry/internal/auth"
)

// registerAIRoutes — v0.9.1117 (AI Assistant Faz 0.1,
// docs/plans/ai-assistant-design-2026-08-16.md).
//
// api.go BÜYÜMEYECEK kuralının AI ayağı: /api/ai/* (gözlemlenebilirlik),
// /api/settings/ai ve /api/copilot/* kayıtları buraya taşındı —
// registerRAGRoutes emsalinin (rag.go:44) devamı. Route desenleri ve
// gate'ler BİREBİR taşındı; davranış değişikliği yok (mux-collision
// testi TestMuxRoutePatterns korur).
//
// Bilinçli DIŞARIDA kalanlar:
//   - GET /api/shift — AI değil, vardiya VERİ ucu (copilot bloğunun
//     komşusuydu, api.go'da kaldı).
//   - POST /api/admin/clickhouse/optimize-query — ai_calls surface
//     etiketi ("ch-optimize", aiSurfaceFromPath özel durumu) path'e
//     bağlı; namespace taşıması Faz 0.3'ün wrapper işiyle birlikte
//     yapılacak ki /ai süreklilik kırılmasın.
//   - GET /api/{problems,anomalies}/{id}/rootcause/explain — kendi
//     domain bloklarında (problem/anomali) yaşıyorlar; LLM kullanan
//     ama domain'e ait uçlar.

// requireCopilot — LLM isteyen her ucun 503 ön-kapısı, TEK yerde
// (v0.9.1118, Faz 0.2). Bu blok daha önce 20 handler'a kopyalanmıştı
// ve v0.9.1071/1080/1101 üç ayrı kopya-regresyonuydu (kapısız yeni uç
// 500 dönüyor, FE "sunucu arızası" sanıyor — oysa AI'nın
// yapılandırılmamış olması arıza değil). Middleware ile sınıf ölür:
// yeni uç ai_routes.go'da sarılmadan kayıt OLAMAZ (ai_routes_test.go
// kaynak-pini). Mesaj şekli JSON — üç dolaşımdaki varyant teke indi;
// FE zaten status koduna bakıyor (aiErrorHint 503 = "yapılandırılmamış").
//
// Rol gate'iyle sıra: rol ÖNCE (sarımın DIŞINDA) — yetkisiz kullanıcı
// 403 alır, kurulumun AI yapılandırma durumunu 503'ten öğrenemez.
func (s *Server) requireCopilot(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.copilotReady() {
			http.Error(w, `{"error":"AI copilot not available (disabled or not configured)"}`, http.StatusServiceUnavailable)
			return
		}
		h(w, r)
	}
}

// copilotReady — "LLM çağrılabilir mi" sorusunun TEK yazılışı
// (v0.9.1129). Active() zaten nil-güvenli, ama nil kontrolünü de burada
// tutuyoruz ki çağıranlar iki koşulu hatırlamak zorunda kalmasın.
//
// İki meşru tüketici var ve ikisi FARKLI şey yapıyor:
//   - requireCopilot (yukarı): hazır değilse 503 — LLM'siz anlamsız uçlar;
//   - deliverInsight (insight.go): hazır değilse prose'u ATLAR ve
//     cevabı AIOff bayrağıyla döner — kartın deterministik yarısı
//     LLM'den bağımsız.
//
// Handler-içi üçüncü bir kapı YASAK; ai_routes_test.go
// (TestNoInlineCopilotGates) İKİ yazılışı da (`!s.copilot.Active()` ve
// `s.copilotReady()`) tarıyor — bir kapıyı yeni bir isim altında
// kopyalamak testi atlatmasın.
func (s *Server) copilotReady() bool {
	return s.copilot != nil && s.copilot.Active()
}

func (s *Server) registerAIRoutes(mux *http.ServeMux) {
	// ── AI gözlemlenebilirliği (/ai sayfası) — admin-gated okumalar ──
	mux.HandleFunc("GET /api/ai/calls", auth.RequireRole(auth.RoleAdmin, s.listAICalls))
	mux.HandleFunc("GET /api/ai/calls/{id}", auth.RequireRole(auth.RoleAdmin, s.getAICall))
	mux.HandleFunc("GET /api/ai/stats", auth.RequireRole(auth.RoleAdmin, s.aiStats))
	// v0.10.1153 — CoSRE etkileşimleri: her tur bir satır, altında model
	// çağrıları; LLM'siz cevaplar dahil (ai_exchanges.go).
	mux.HandleFunc("GET /api/ai/exchanges", auth.RequireRole(auth.RoleAdmin, s.listAIExchanges))
	// v0.10.1646 — sunucu taraflı kullanıcı seçicisi + süzgeçli CSV (aynı kapı).
	mux.HandleFunc("GET /api/ai/exchanges/users", auth.RequireRole(auth.RoleAdmin, s.listAIExchangeUsers))
	mux.HandleFunc("GET /api/ai/exchanges/csv", auth.RequireRole(auth.RoleAdmin, s.exportAIExchangesCSV))
	// v0.9.549 — guided router'ın yakalayamadığı sorular (serbest tool
	// döngüsüne düşenler). "Sıradaki intent ne olmalı" ölçüye bağlanıyor.
	mux.HandleFunc("GET /api/ai/router-gaps", auth.RequireRole(auth.RoleAdmin, s.aiRouterGaps))
	mux.HandleFunc("GET /api/ai/series", auth.RequireRole(auth.RoleAdmin, s.aiSeries))
	// v0.9.594 — RCA hakem motorunun KALİTESİ. Kardeşleri transport
	// sağlığını ölçüyor (kaç çağrı, kaç hata, kaç token); bu, cevabın
	// kendisine bakan tek uç.
	mux.HandleFunc("GET /api/ai/rca-quality", auth.RequireRole(auth.RoleAdmin, s.aiRCAQuality))
	mux.HandleFunc("GET /api/ai/rates", auth.RequireRole(auth.RoleAdmin, s.getAIRates))
	mux.HandleFunc("PUT /api/ai/rates", auth.RequireRole(auth.RoleAdmin, s.putAIRates))
	// v0.10.561 — sohbet arşivi saklama süresi (ai_chat_retention.go).
	mux.HandleFunc("GET /api/ai/chat-retention", auth.RequireRole(auth.RoleAdmin, s.getAIChatRetention))
	mux.HandleFunc("PUT /api/ai/chat-retention", auth.RequireRole(auth.RoleAdmin, s.putAIChatRetention))
	// v0.10.1393 — POST /api/ai/feedback (👍/👎 yazma ucu) kaldırıldı:
	// AI yüzeylerinde oy rayı yok (operatör; oy zayıf sinyal). Geçmiş oylar
	// aşağıdaki okumalarla /ai'da görünmeye devam eder (ai_feedback.go).
	// v0.9.423 (CoSRE fikir #6) — 👎 madenciliği: düşük puanlı cevaplar
	// prompt örnekleriyle; yeni guided-intent adayları veriden çıkar.
	mux.HandleFunc("GET /api/ai/feedback/negative", auth.RequireRole(auth.RoleAdmin, s.listNegativeAIFeedback))
	s.registerCosreQualityRoutes(mux) // CoSRE öğrenme Faz 2 — örtük sinyal + kalite görünümü, cosre_quality.go
	// v0.10.1464 — haftalık yanlış-yönlendirme raporu (ai_routing_report.go).
	s.registerAIRoutingReportRoutes(mux)
	// v0.10.2532 — CoSRE döngü sağlığı (ai_loop_health.go): yalnız sayı, viewer görür.
	mux.HandleFunc("GET /api/ai/loop-health", s.aiLoopHealth)

	// ── AI ayarları (Settings→AI sekmesi) ──
	mux.HandleFunc("GET /api/settings/ai", auth.RequireRole(auth.RoleAdmin, s.getAISettings))
	mux.HandleFunc("PUT /api/settings/ai", auth.RequireRole(auth.RoleAdmin, s.putAISettings))
	s.registerAISettingsProfileRoutes(mux)  // v0.10.175 — model profilleri, ai_settings_profiles.go
	s.registerAISettingsThinkingRoutes(mux) // v0.10.2458 — yüzey başına düşünme, ai_settings_thinking.go
	s.registerAIBudgetRoutes(mux)           // v0.10.411 — maliyet/gecikme bütçesi, ai_budget.go
	s.registerAITurnLimitRoutes(mux)        // CoSRE kişi başı tur sınırı, chat_turn_limit.go
	s.registerAIEvalsetRoutes(mux)          // v0.10.423 — 👎 → evalset export, ai_evalset.go

	// ── AI Copilot ──
	mux.HandleFunc("GET    /api/copilot/config", s.copilotConfig)
	// v0.6.53 — in-app agentic chatbot. SSE stream; any authenticated
	// user (the telemetry tools it calls are all read-only).
	mux.HandleFunc("POST   /api/copilot/chat", s.requireCopilot(s.copilotChat))
	// v0.10.1138 — composer `@team:` tamamlaması (chat_scope_names.go).
	mux.HandleFunc("GET    /api/copilot/scope-names", s.requireCopilot(s.copilotScopeNames))
	mux.HandleFunc("POST   /api/copilot/explain-trace/{id}", s.requireCopilot(s.copilotExplainTrace))
	// v0.5.255 — natural-language → DSL filter converter. /explore
	// gets a "✦ Natural language" input that feeds this endpoint.
	mux.HandleFunc("POST   /api/copilot/nl-to-query", s.requireCopilot(s.copilotNLToQuery))
	mux.HandleFunc("POST   /api/copilot/explain-span/{traceId}", s.requireCopilot(s.copilotExplainSpan))
	mux.HandleFunc("POST   /api/copilot/explain-problem/{id}", s.requireCopilot(s.copilotExplainProblem))
	mux.HandleFunc("POST   /api/copilot/explain-incident/{id}", s.requireCopilot(s.copilotExplainIncident))
	mux.HandleFunc("POST   /api/copilot/explain-anomaly/{id}", s.requireCopilot(s.copilotExplainAnomaly))
	mux.HandleFunc("POST   /api/copilot/explain-service", s.requireCopilot(s.copilotExplainServiceHealth))
	// v0.9.1031 — ServiceCharts AI çekmecesi (onaylı mockup). explain-service
	// (AI triage) DURUYOR: guided chat'in service-health öznesi onu kullanır.
	// Bu yüzey grafiklere özgü ve daha geniş kanıt taşır; ai_calls'ta
	// "explain-charts" olarak AYRI görünür.
	mux.HandleFunc("POST   /api/copilot/explain-charts", s.requireCopilot(s.copilotExplainCharts))
	mux.HandleFunc("POST   /api/copilot/explain-shift", s.requireCopilot(s.explainShift))                     // v0.9.1071 — /shift ✨
	mux.HandleFunc("POST   /api/copilot/explain-alert-noise", s.requireCopilot(s.explainAlertNoise))          // v0.9.1080 — F3.3 gürültü anlatıcısı ✨
	mux.HandleFunc("POST   /api/copilot/explain-log-patterns", s.requireCopilot(s.explainLogPatterns))        // v0.9.1100 — F3.5 desen anlatıcısı ✨
	mux.HandleFunc("POST   /api/copilot/explain-log-spike", s.requireCopilot(s.copilotExplainLogSpike))       // v0.10.1284 — AI SRE Faz 1a: log artışını ne açıklıyor ✨
	mux.HandleFunc("POST   /api/copilot/explain-log", s.requireCopilot(s.copilotExplainLog))                  // v0.10.1291 — CoSRE: tek log satırı ✨ (logstore üzerinden yeniden okur)
	mux.HandleFunc("POST   /api/copilot/explain-logs", s.requireCopilot(s.copilotExplainLogs))                // Log Search 6.3 — "Bu logları açıkla" (desen özeti + seçili satırlar)
	mux.HandleFunc("POST   /api/copilot/logs-nl-query", s.requireCopilot(s.copilotLogsNLQuery))               // Log Search 6.6 — cümle → KQL önerisi (çalıştırmaz)
	mux.HandleFunc("POST   /api/copilot/explain-service-logs", s.requireCopilot(s.copilotExplainServiceLogs)) // Log Search 6.7 — servis log özeti (6.3 ile ortak katman)
	mux.HandleFunc("POST   /api/copilot/runbook/{id}", s.requireCopilot(s.copilotRunbook))
	// v0.9.1198 (Faz 5.5) — probleme bağlı koşudan runbook güncelleme
	// önerisi ({id} = execution). Rol kapısı yok — copilotRunbook emsali.
	mux.HandleFunc("POST   /api/copilot/runbook-update/{id}", s.requireCopilot(s.runbookUpdateSuggest))
	mux.HandleFunc("POST   /api/copilot/compare-traces", s.requireCopilot(s.copilotCompareTraces))
	mux.HandleFunc("POST   /api/copilot/deploy-impact", s.requireCopilot(s.copilotDeployImpact))
	mux.HandleFunc("POST   /api/copilot/explain-slo/{id}", s.requireCopilot(s.copilotExplainSLO))
	// v0.9.414 (operatör istegi) — exception grubu kök-sebep: örnek
	// trace + trace logları + deploy penceresi otomatik prefetch'lenir,
	// kanıt trace/span'leri deterministik döner (copilot_exception.go).
	mux.HandleFunc("POST   /api/copilot/explain-exception/{fp}", s.requireCopilot(s.copilotExplainException))
	mux.HandleFunc("POST   /api/copilot/suggest-service-tags", auth.RequireAnyRole(editorRoles, s.requireCopilot(s.copilotSuggestServiceTags)))
	// v0.9.1197 (Faz 5.4) — incident kanıtından postmortem TASLAĞI.
	// Editör kapılı: taslak, editörün kaydedeceği postmortem alanına
	// düşer (viewer o alanı zaten yazamaz; suggest-service-tags emsali).
	mux.HandleFunc("POST   /api/copilot/draft-postmortem/{id}", auth.RequireAnyRole(editorRoles, s.requireCopilot(s.draftPostmortem)))

	// ── Konuşma kalıcılığı (Faz 4.1, v0.9.1139) ──
	//
	// KİŞİSEL durum: rol kapısı yok (viewer da kendi sohbetini saklar) ve
	// requireCopilot ile SARILMIYOR — geçmişi okumak/silmek LLM istemez,
	// AI kapatıldığında arşiv kaybolmuş görünmemeli (insight route'unun
	// aynı gerekçesi). TestAIConversationRoutesNotCopilotGated pinler.
	//
	// /api/copilot/ DEĞİL /api/ai/ altında: "/api/copilot/ altındaki her
	// şey LLM ister" kuralı istisnasız kalsın (Faz 2.1 kararının aynısı).
	// Gövde saved_views(page='ai-chat') blob'u — invariant #5, yeni şema
	// yok (A1 operatör onayı). Detaylar: ai_conversations.go dosya başı.
	mux.HandleFunc("GET    /api/ai/conversations", s.listAIConversations)
	mux.HandleFunc("POST   /api/ai/conversations", s.upsertAIConversation)
	mux.HandleFunc("GET    /api/ai/conversations/{id}", s.getAIConversation)
	mux.HandleFunc("DELETE /api/ai/conversations/{id}", s.deleteAIConversation)

	// ── Insight kartları (Faz 2.1, v0.9.1129) ──
	//
	// requireCopilot İLE SARILMIYOR ve bu KASITLI — gerekçenin tamamı
	// insight.go'nun dosya başındaki "NEDEN /api/copilot/ DEĞİL"
	// bölümünde. Özeti: kart AI kapalıyken de tam değerli (sinyaller +
	// linkler deterministik), dolayısıyla 503 yanlış cevap olurdu;
	// namespace ayrı ki "/api/copilot/ altındaki her şey LLM ister"
	// kuralı istisnasız kalsın. TestInsightRouteNotCopilotGated bu
	// kararı pinler — sarmak testi kırmızı yakar.
	//
	// GET: okuma. Akan varyant `?stream=1` ile (explain'le aynı bayrak).
	// Rol kapısı yok: projelediği veri (problem/exception) viewer'a açık.
	mux.HandleFunc("GET    /api/insight/{kind}/{id}", s.getInsight)
}
