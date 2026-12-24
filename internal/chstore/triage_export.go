package chstore

// TriageExportTables — v0.10.2692: "Hepsi, son 30 gün" paketinin tabloları
// (internal/api/triage_export_bundle.go). Döküm DumpAIExportTable ile: sütunlar
// system.columns'tan, tam sadakat, günlük dilimler.
//
// problems updated_at ile süzülür: 30 günden önce açılmış ama hâlâ AÇIK (her
// tikte tazelenen) Problem dışarıda kalmasın. exception_groups last_seen ile:
// aylar önce doğup bugün de süren grup "kronik mi yeni mi" sorusunun yarısı.
// notification_log bilerek yok (alıcı ve gövde önizlemesi taşır).
var TriageExportTables = []AIExportTable{
	{Name: "exception_groups", TimeCol: "last_seen", Final: true},
	{Name: "problems", TimeCol: "updated_at", Final: true},
	{Name: "ml_events", TimeCol: "started_at", Final: true},
	{Name: "anomaly_events", TimeCol: "started_at", Final: true},
	{Name: "anomaly_verdicts", TimeCol: "created_at", Final: true},
}
