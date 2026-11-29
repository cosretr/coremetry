package copilot

// evidence_rules_prompt.go — v0.10.2493 (docs/audit/cosre-convergence-audit.md
// C8, kararlar K7 b, K8 a, K14): serbest döngü istemine kanıt disiplini eki.
// Ayarla (cosre_conversation.evidenceRules), varsayılan KAPALI: kapalıyken
// istem bayt bayt eskisi (api chat_evidence_rules.go).
//
// Dört kural (Risk 6, aşırı iddia): yüzey sinyali ≠ neden (iş reddi altyapı
// arızası değildir), kanıt derinliği (çağıranın gördüğü hata çağrılanın iç
// durumunu kanıtlamaz), güven üç kademe yüksek / orta / düşük (repodaki sözlük:
// hipotez bandı high / medium / low; yalnız neden doğrudan kanıtlı değilse) ve
// boş sonuç olası nedeniyle bulgu.
//
// Mevcut kurallarla uzlaşma (hiçbiri silinmedi, ek yalnız onları inceltir):
//   - systemChat "Emin değilsen güven seviyeni ve nedenini belirt." → kademe
//     sözlüğünü verir; üslup varyantında o cümle düşer, ek yine geçerli.
//   - chatStyleCore "Emin değilsen düz söyle (…), etiket koyma." → güven
//     "cümle içinde" söylenir: başlık / etiket değil.
//   - chatDeepAddendum "birden çok olası açıklama varsa karşılaştır ve
//     hangisini neden öne aldığını söyle" → ek yalnız AYNI kanıta iki açıklama
//     uyduğunda (kanıt birini öne çıkarmıyorsa) ikisini de yazdırır.
//   - "Sonuç boşsa argümanı değiştir … ve bunu cevabında belirt", "Tool hata,
//     zaman aşımı ya da boş sonuç dönerse tam olarak bunu … söyle",
//     "telemetri yok ≠ workload yok" → ek olası neden listesini ekler.
//   - "likely_source yoksa kaynak ADLANDIRMA" → derinlik kuralının özel hâli.
//   - "planı yazma" / "ne yaptığını anlatma" kurallarına dokunulmaz (K8 a).

// Metin prompts.go'da (chatEvidenceRulesAddendum; istem sürüm kaydı yalnız o
// dosyayı tarar).

// ChatEvidenceRulesAddendum — kanıt disiplini eki (yalnız ayar açıkken eklenir).
func ChatEvidenceRulesAddendum() string { return chatEvidenceRulesAddendum }
