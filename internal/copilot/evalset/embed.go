// Package evalset — v0.10.940 (Settings › AI › Değerlendirme paneli): donmuş
// replay vakaları BINARY'YE GÖMÜLÜ.
//
// Neden gömülü: panel koşuyu sunucuda başlatır, ama çalışma imajı yalnız
// binary + config.yaml taşır (Dockerfile) — diskten okumak imkânsız. JSON'lar
// derleme bağlamında zaten var (.dockerignore yalnız *.md'yi dışlar), yani
// gömmek imaja ek adım istemez; ~44 KB.
//
// Neden bu dizinde ayrı bir paket (copilot paketinde `//go:embed evalset/*.json`
// DEĞİL): go:embed üst dizine uzanamaz, internal/api buraya erişemez; copilot
// paketine koymak fikstürü prompt kodunun derleme birimine bağlardı. Tek
// tüketici internal/api (ai_evalset_core.go loadEvalsetCases) — hem panel hem
// `-tags evalset` CLI koşumu aynı gömülü kümeyi okur, yani TestEvalsetFixturesValid
// artık GEMİYE BİNENİ doğrular.
package evalset

import "embed"

// FS — bu dizindeki *.json fikstürleri (README.md hariç).
//
//go:embed *.json
var FS embed.FS

// ConversationFS — v0.10.2322 (H1): konuşma kipi kümesi (conversation/*.json,
// şema coremetry.evalset.conversation/1). FS'ten AYRI: "tümü" koşusu bu
// turları içermez; ChatConversation yüzeyi açıkça seçilince yüklenir (api
// ai_evalset_conversation.go). v0.10.2533 — döngü-önce seti (loopfirst.json)
// günlük koşuya da girer (api ai_evalset_daily_cover.go).
//
//go:embed conversation/*.json
var ConversationFS embed.FS

// RealFS — v0.10.2468: "Gerçek sorular" kümesinin TOHUMU (real/*.json; router
// fikstürlerinden ve prod tarzı sorulardan, servis adları sentetik +
// bindService). FS'ten AYRI: "tümü" koşusuna girmez; RealQuestions açıkça
// seçilince yüklenir (api ai_evalset_real.go). Admin'in panelden terfi
// ettirdiği turlar koşu anında eklenir. v0.10.2533 — tohum günlük koşuya da
// girer (terfi edilenler girmez).
//
//go:embed real/*.json
var RealFS embed.FS

// DetailFS — v0.10.2533 (chat-improvement dilim 2): detay soruları
// (detail/*.json; chat_slots_test.go'nun 33 araç sorusundan ve dilim 8
// bağlam satırlarından ajan vakaları, v0.10.2531 argümanlarının vakalarıyla;
// beklenen araç ve argümanıyla). Ayrı dizin, ama api loadEvalsetCases gömülü kümeye ekler:
// "Tümü"de, ChatDetail yüzeyi olarak tek başına ve günlük koşuda koşar.
//
//go:embed detail/*.json
var DetailFS embed.FS
