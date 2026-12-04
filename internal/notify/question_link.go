package notify

import (
	"context"
	"html"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// question_link.go — v0.10.2540 (operatör 2026-12-04): Problem bildirimlerinin
// sonunda "Sorularınız için Zoom kanalı" katılım linki — bildirimi alan ekip
// soru sormak için tıklayıp sohbet kanalına katılır. Bildirimi Zoom'dan
// GÖNDERMEKLE ilgisi yok (o kanal türü ayrı).
//
// Ayar: notify_policy.questionChannelUrl (Settings → Bildirim politikası).
// BOŞSA hiçbir bildirim değişmez (bayt bayt): link yalnız SendProblemAlert'in
// ctx'ine konur; exception P1 anonsu, runbook, test, P3 özeti, CoSRE takip
// mesajı ve incident bildirimleri bu ctx'i taşımaz → satır yok. Webhook
// (makine gövdesi) hiç okumaz.
//
// Konum: problem mesajının sonu — e-posta düz metinde tür altbilgisinin hemen
// altı, HTML'de altbilgi tablosunun son satırı; sohbet kanallarında son öğe.
// CoSRE özet bloğu (withSRE*) ayrı bir ek olarak bunun ARKASINDAN gelir (Zoom
// düzenlemesi metni Text + blok diye kurar; sıra her yolda aynı kalsın).

const (
	questionLead  = "Sorularınız için"
	questionLabel = "Zoom kanalı"
)

type questionLinkKey struct{}

// withQuestionLink — SendProblemAlert: kayıtlı link (normalize edilmiş) ctx'e.
// Incident bildirimleri kapsam dışı (operatör kararı bekliyor).
func withQuestionLink(ctx context.Context, p chstore.Problem) context.Context {
	if p.Kind == chstore.NotifyKindIncident {
		return ctx
	}
	u := chstore.CurrentNotifyPolicy().QuestionChannelURL
	if u == "" {
		return ctx
	}
	return context.WithValue(ctx, questionLinkKey{}, u)
}

// questionURLOf — ctx'teki link; yoksa ya da doğrulamadan geçmiyorsa "".
// (Normalize zaten temizler; burada ikinci kez bakmak kaçışın son kalesi.)
func questionURLOf(ctx context.Context) string {
	u, _ := ctx.Value(questionLinkKey{}).(string)
	u = strings.TrimSpace(u)
	if u == "" || chstore.ValidateQuestionChannelURL(u) != nil {
		return ""
	}
	return u
}

// questionLineText — SAF: düz metin satırı (e-posta düz, Zoom, WhatsApp).
func questionLineText(u string) string {
	if u == "" {
		return ""
	}
	return questionLead + " " + questionLabel + ": " + u
}

// questionRowHTML — SAF: e-posta altbilgi tablosuna son satır (Outlook-güvenli,
// kindFooterHTML ile aynı kurallar: <tr><td>, <a> stilinde padding yok).
func questionRowHTML(u, font string) string {
	if u == "" {
		return ""
	}
	return `<tr><td style="` + font + `;padding:4px 0 0;font-size:11px;color:#9ca3af" align="center">` + questionLead + ` <a href="` +
		html.EscapeString(u) + `" style="` + font + `;color:#6b7280;text-decoration:underline">` + questionLabel + `</a></td></tr>`
}

// questionLineSlack — SAF: Slack / Mattermost mrkdwn ("Zoom kanalı" linkli).
// Bağlantıyı bozabilecek < > | karakterleri doğrulamada reddedilir; & diğer
// bildirim linkleri (runbook, sustur) gibi ham kalır — Mattermost &amp;'ı
// çözmez, Slack ham &'ı bağlantıda kabul eder.
func questionLineSlack(u string) string {
	if u == "" {
		return ""
	}
	return questionLead + " <" + u + "|" + questionLabel + ">"
}

// questionLineMarkdown — SAF: Teams MessageCard markdown. Parantez ve boşluk
// link hedefini erken kapatmasın diye yüzde kodlanır (URL anlamı aynı).
func questionLineMarkdown(u string) string {
	if u == "" {
		return ""
	}
	t := strings.NewReplacer("(", "%28", ")", "%29", " ", "%20").Replace(u)
	return questionLead + " [" + questionLabel + "](" + t + ")"
}

// withQuestionSlack — Slack gövdesinin ilk attachment'ına son alan.
func withQuestionSlack(body map[string]any, u string) map[string]any {
	if u == "" {
		return body
	}
	atts, _ := body["attachments"].([]map[string]any)
	if len(atts) == 0 {
		return body
	}
	fields, _ := atts[0]["fields"].([]map[string]any)
	atts[0]["fields"] = append(fields, map[string]any{"title": "", "value": questionLineSlack(u), "short": false})
	return body
}

// withQuestionTeams — MessageCard'a son bölüm.
func withQuestionTeams(body map[string]any, u string) map[string]any {
	if u == "" {
		return body
	}
	secs, _ := body["sections"].([]map[string]any)
	body["sections"] = append(secs, map[string]any{"text": questionLineMarkdown(u)})
	return body
}

// withQuestionText — Zoom / WhatsApp düz metnine son satır (boş satırla ayrık).
func withQuestionText(text, u string) string {
	if u == "" {
		return text
	}
	return text + "\n\n" + questionLineText(u)
}
