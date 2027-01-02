package api

// chat_page_focus.go — açık sayfanın öznesi: "bu kuyrukta sorun var mı", "düne
// göre nasıl burası", "hangi hatalar var burda". Kuyruk, veritabanı, endpoint
// ve pod sayfasında soru özneyi adıyla yazmaz; sunucu sayfadan okur. Model
// aksi hâlde servisin bütününü ya da genel problem listesini anlatıyordu.

import (
	"context"
	"regexp"
	"strings"
	"time"

	agentctx "github.com/cilcenk/coremetry/internal/ai/agent/context"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// pageFocus — SAF: sayfanın kuyruğu ya da veritabanı (nil = yok).
func pageFocus(p *agentctx.PageContext) *chatFocus {
	if p == nil {
		return nil
	}
	var f *chatFocus
	switch {
	case strings.TrimSpace(p.Topic) != "": // "payment.initiated · kafka · (default)"
		name, _, _ := strings.Cut(p.Topic, " · ")
		f = &chatFocus{Kind: focusQueue, Name: strings.TrimSpace(name)}
	case strings.TrimSpace(p.Database) != "":
		f = &chatFocus{Kind: focusDatabase, Name: p.Database, ID: p.Database}
		if t, ok := mcptools.ParseDBTarget(p.Database); ok && t.DBName != "" && t.DBName != "default" {
			f.Name = t.DBName
		}
	}
	if f == nil || !focusNameRe.MatchString(f.Name) {
		return nil
	}
	return f
}

// pageSubjectAsk — SAF: soru ekrandaki öznenin durumunu, hatasını, hızını ya
// da kıyasını soruyor ve başka bir ad, liste ya da yol tarifi istemiyor.
func pageSubjectAsk(q, baseline string) bool {
	low := normalizeGuidedMsg(q)
	toks := guidedTokens(low)
	if len(toks) == 0 || hasHowToShape(toks) || hasLogSignal(toks) || hasDeploySignal(toks) || smallTalkAsk(q) || pastedErrorAsk(q) ||
		extractTraceID(low) != "" || namesIdentifier(q) || scopeWiderThanPage(q) || productSlowAsk(q) || externalHostsAsk(q) ||
		tokenHasPrefix(toks, "kuyruklar", "topicler", "veritabanlar", "servis", "sorgu", "ifade", "tablo", "trace", "alarm", "incident") {
		return false
	}
	return baseline != "" || hasHealthSignal(toks) || hasErrorSignal(toks) || hasProblemSignal(toks) || hasLatencyAsk(low)
}

// pageFocusCall — SAF: sayfa öznesinin okuması. Veritabanı sağlığı sorusunu
// chat_db_health_prefetch.go okur; burada yalnız düne göre kıyas (araç dünün
// aynı aralığını zaten okur).
func pageFocusCall(in subjectPrefetchIn, rangeS int64) (string, map[string]any) {
	f := in.PageFocus
	if f == nil || (in.Service != "" && dbNameInText(in.Question, in.Service)) || !pageSubjectAsk(strings.ReplaceAll(in.Question, f.Name, " "), in.Baseline) {
		return "", nil
	}
	if f.Kind == focusDatabase && in.Baseline != "yesterday" {
		return "", nil
	}
	return focusCall(f, rangeS)
}

// flowBaselineShift — SAF: kuyruk kıyasının geriye kayması (0 = kıyas yok).
func flowBaselineShift(base string, rangeS int64) time.Duration {
	switch base {
	case "yesterday":
		return 24 * time.Hour
	case "last_week":
		return 7 * 24 * time.Hour
	case "previous":
		return time.Duration(rangeS) * time.Second
	}
	d, _ := compareShift(base)
	return d
}

// podPageAsk — SAF: soru açık pod'u soruyor; başka bir servisin adı yazıldıysa
// pod sayfası onun yerine geçmez ("auth-service nasıl").
func podPageAsk(in subjectPrefetchIn) bool {
	if in.Pod == "" || in.PodService == "" {
		return false
	}
	q := strings.ReplaceAll(strings.ReplaceAll(in.Question, in.Pod, " "), in.PodService, " ")
	if namesIdentifier(q) || in.Service != "" && !strings.EqualFold(in.Service, in.PodService) && dbNameInText(q, in.Service) {
		return false
	}
	return podSubjectAsk(q)
}

// podSubjectAsk — SAF: pod sayfasında pod'un durumu, belleği, limiti, restart'ı.
func podSubjectAsk(q string) bool {
	low := normalizeGuidedMsg(q)
	toks := guidedTokens(low)
	if hasHowToShape(toks) || hasLogSignal(toks) || hasErrorSignal(toks) || scopeWiderThanPage(q) || productSlowAsk(q) || extractTraceID(low) != "" {
		return false
	}
	return podStateAsk(q) || hasHealthSignal(toks) || hasProblemSignal(toks) || hasResourceSignal(toks)
}

// podStateAsk — SAF: soru pod'un kaynağı ya da yaşam döngüsü hakkında; HTTP
// grafiği cevaba bir şey katmaz.
func podStateAsk(q string) bool {
	toks := guidedTokens(normalizeGuidedMsg(q))
	return tokenHasPrefix(toks, "restart", "yeniden", "oom", "bellek", "belleğ", "memory", "ram", "cpu", "işlemci", "limit", "faz", "phase", "crash") &&
		!tokenHasPrefix(toks, "grafi", "chart", "istek", "trafik", "çiz")
}

// latencyOnlyAsk — SAF: gecikme soruldu, hata sorulmadı; hata oranı grafiği çizilmez.
func latencyOnlyAsk(q string) bool {
	low := normalizeGuidedMsg(q)
	return hasLatencyAsk(low) && !hasErrorSignal(guidedTokens(low))
}

type pageEndpointKey struct{}

// pageEndpoint — endpoint sayfasının "METOT /yol" metni ve servisi.
type pageEndpoint struct{ Path, Service string }

// withPageEndpoint — endpoint sayfasının öznesi ön getirmeye bağlamdan geçer.
func withPageEndpoint(ctx context.Context, p *agentctx.PageContext) context.Context {
	if p == nil || p.Page != "endpoint" {
		return ctx
	}
	op := strings.TrimSpace(p.Operation)
	if _, path, ok := endpointMention(op); !ok || path == "" {
		return ctx
	}
	return context.WithValue(ctx, pageEndpointKey{}, pageEndpoint{Path: op, Service: strings.TrimSpace(p.Service)})
}

// pageEndpointMention — SAF: soru sayfadaki endpoint'i soruyorsa onun anma
// metni ("" = değil). Sorudaki servis adı sayfayı yener.
func pageEndpointMention(ctx context.Context, q, baseline string, services []string) string {
	p, ok := ctx.Value(pageEndpointKey{}).(pageEndpoint)
	if !ok || !pageSubjectAsk(q, baseline) || serviceWordName(q, services) != "" {
		return ""
	}
	return strings.TrimSpace(p.Path + " " + p.Service)
}

// errorListAsk — SAF: "hangi hatalar var", "en sık hangi hata".
func errorListAsk(q string) bool {
	toks := guidedTokens(normalizeGuidedMsg(q))
	return hasErrorSignal(toks) && tokenHasPrefix(toks, "hangi", "ne", "neler", "nedir", "mesaj", "sık", "çok")
}

// livePresetWindow — SAF: pencere, sayfanın göreli aralığının ("1h") açıklama
// turunda sabitlenmiş hâli mi. Öyleyse takip sorusu canlı pencereyi okur;
// seçilmiş geçmiş pencere (custom, başka uzunluk, aralıktan eski bitiş) kalır.
func livePresetWindow(p *agentctx.PageContext, rangeS, toMs int64, now time.Time) bool {
	if p == nil || p.TimeRange == nil || toMs <= 0 || rangeS <= 0 {
		return false
	}
	m := presetRangeRe.FindStringSubmatch(p.TimeRange.Preset)
	if m == nil {
		return false
	}
	n := int64(atoiOr(m[1], 0)) * map[string]int64{"m": 60, "h": 3600, "d": 86400}[m[2]]
	diff := n - rangeS
	return n > 0 && diff > -120 && diff < 120 && now.Sub(time.UnixMilli(toMs)) < time.Duration(rangeS)*time.Second
}

var presetRangeRe = regexp.MustCompile(`^(\d{1,3})([mhd])$`)

const fleetSlowShown = 10

// fleetSlowAsk — SAF: "en yavaş servis hangisi", "hangi servisler yavaş".
func fleetSlowAsk(q string) bool {
	toks := guidedTokens(normalizeGuidedMsg(q))
	return serviceSortAsk(q) == "p99_ms" && tokenHasPrefix(toks, "servis") && hasTok(toks, "hangi", "hangisi", "hangileri") &&
		!hasErrorSignal(toks) && !hasHowToShape(toks) && !hasWhySignal(toks) && !namesIdentifier(q) && !externalHostsAsk(q) &&
		!tokenHasPrefix(toks, "operasyon", "endpoint", "trace", "sorgu", "takım", "ekip", "veritaban", "kuyru")
}

// fleetSlowedAsk — SAF: "hangi servisler yavaşladı": sıralama değil değişim.
func fleetSlowedAsk(q string) bool {
	return fleetSlowAsk(q) && tokenHasPrefix(guidedTokens(normalizeGuidedMsg(q)), "yavaşla", "gecikmeye", "uzadı", "arttı")
}

// problemSlowFollowUp — SAF: problem kapsamında servisin yavaşlığı soruluyor;
// problemin "neden"i değil, öznesi belli.
func problemSlowFollowUp(q, service string) bool {
	return service != "" && serviceSlowAsk(q, service) && !namesIdentifier(q) && !scopeWiderThanPage(q) && !productSlowAsk(q)
}
