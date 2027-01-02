package api

// copilot_service_exceptions.go — v0.10.1252 (operatör: "problem yerine
// exceptions / teknik hatalar desin"). Servisli exception sorusu
// ("X teknik hataları?", "X exception'ları") servisin exception gruplarını
// okur — takım kipinin (guidedMyTeamBundle "exceptions") tek-servis ikizi,
// aynı okuma (GetExceptions, type-service gruplama, pencere sınırlı).

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// hasServiceExceptionSignal — SAF: exception / istisna / "teknik hata".
func hasServiceExceptionSignal(toks []string) bool {
	if tokenHasPrefix(toks, "exception", "istisna") {
		return true
	}
	return tokenHasPrefix(toks, "teknik") && tokenHasPrefix(toks, "hata")
}

// v0.10.1486 — route alır: örnek trace + stack tablosu route.AnswerTail'e,
// örnek trace çipleri route.ExcSampleLinks'e yazılır
// (copilot_service_exc_samples.go).
func (s *Server) guidedServiceExceptionsBundle(ctx context.Context, emit func(string, any), route *guidedRoute, from, to time.Time) (string, string, error) {
	service := route.Service
	rd := serviceExcReadFn(s)
	if rd == nil {
		return "", "", errors.New("exception okuyucusu yok")
	}
	n := emitGuidedStep(emit, "list_exceptions", `{"service":`+jsonStr(service)+`}`)
	// v0.10.2666 — log kaynaklı gruplar paralel (copilot_log_exceptions.go);
	// span gruplarından SONRA, örnek stack'lerden ÖNCE yazılır (sonuç tavanı
	// kesse de span grupları ve log bölümü önde kalır).
	logExc := s.startLogExc(ctx, emit, logExcScope{Service: service, Env: route.Env, From: from, To: to})
	exs, err := rd.GetExceptions(ctx, chstore.ExceptionFilter{
		Services: []string{service}, GroupBy: "type-service", From: from, To: to, Limit: 30,
	})
	if err != nil {
		emitGuidedStepResult(emit, n, "list_exceptions", "", err)
		logExc.wait()
		return "", "", err
	}
	loc := viewerLocFrom(ctx)
	if loc == nil {
		loc = time.UTC
	}
	ev := renderServiceExceptionsIn(service, exs, excWindowTR(ctx, from, to), loc) // v0.10.2587 — ilk / son görülme
	emitGuidedStepResult(emit, n, "list_exceptions", ev, nil)
	if logExc != nil {
		ev += renderLogExcSectionTR(logExc.wait(), loc)
	}
	if len(exs) > 0 {
		refs := excSampleRefs(exs)
		var stacks map[string]string
		var stErr error
		sn, read := 0, len(refs) > 0
		if read {
			sn = emitGuidedStep(emit, "exception_sample_stacks", fmt.Sprintf(`{"service":%s,"samples":%d}`, jsonStr(service), len(refs)))
			stacks, stErr = s.readServiceExcStacks(ctx, rd, service, refs)
		}
		rows := buildExcSampleRows(exs, stacks, stErr, s.serviceExcAppPrefixes())
		if read {
			emitGuidedStepResult(emit, sn, "exception_sample_stacks", excSampleEvidenceTR(rows), stErr)
		}
		route.AnswerTail = renderServiceExcSamplesTR(service, rows, len(exs))
		route.ExcSampleLinks = excSampleLinks(rows)
		ev += "\n" + excSampleEvidenceTR(rows)
	}
	return ev, fmt.Sprintf("%s exception grupları (teknik hatalar, %s)", service, excWindowTR(ctx, from, to)), nil
}

// noExceptionScopeNoteTR — QA 2026-12-19: exception grubu olmaması hatasızlık
// değildir; span hata oranı / hata logları bu okumada yok. Not olmadan anlatım
// %5 span hatalı bir servise "Sağlıklı — exception yok" dedi.
const noExceptionScopeNoteTR = "Not: bu okuma yalnız exception gruplarıdır; span hata oranı ve hata logları burada yok — exception olmaması servisin hatasız ya da sağlıklı olduğunu göstermez, sağlık hükmü verme.\n"

// renderServiceExceptionsTR — SAF (zaman bilgisiz; eski çıktı bayt bayt).
func renderServiceExceptionsTR(service string, exs []chstore.ExceptionRow, rangeS int64) string {
	return renderServiceExceptionsAt(service, exs, rangeS, nil)
}

// renderServiceExceptionsAt — SAF (v0.10.2587; operatör: "hata ilk ne zaman
// görüldü"): loc verilirse her gruba penceredeki ilk ve son görülme zamanı
// (görüntüleyenin saat dilimi) eklenir. "İlk" = PENCERE İÇİNDEKİ ilk; daha
// eskisi için pencere (range_s, ≤ 7 gün) genişletilir.
func renderServiceExceptionsAt(service string, exs []chstore.ExceptionRow, rangeS int64, loc *time.Location) string {
	return renderServiceExceptionsIn(service, exs, "son "+fmtAgoTR(rangeS), loc)
}

// excWindowTR — okunan pencere: v2'de geçmişte bittiyse saatleriyle ("dün" için "son 1gün" yazılmaz).
func excWindowTR(ctx context.Context, from, to time.Time) string {
	if cosreV2Marked(ctx) {
		return slowWindowTR(from, to, time.Now(), viewerLocFrom(ctx))
	}
	return "son " + fmtAgoTR(int64(to.Sub(from).Seconds()))
}

func renderServiceExceptionsIn(service string, exs []chstore.ExceptionRow, window string, loc *time.Location) string {
	var b strings.Builder
	if len(exs) == 0 {
		fmt.Fprintf(&b, "%s servisinde %s içinde teknik hata (exception) yok.\n", service, window)
		b.WriteString(noExceptionScopeNoteTR)
		return b.String()
	}
	total := uint64(0)
	for _, e := range exs {
		total += uint64(e.Count)
	}
	fmt.Fprintf(&b, "%s teknik hataları (exception grupları, %s): %d grup, toplam %d kez; en çok görülen önce:\n", service, window, len(exs), total)
	for i, e := range exs {
		if i >= 15 {
			fmt.Fprintf(&b, "… ve %d grup daha.\n", len(exs)-15)
			break
		}
		fmt.Fprintf(&b, "- %s · %d kez", e.Type, e.Count)
		if loc != nil && e.FirstSeen > 0 && e.LastSeen > 0 {
			fmt.Fprintf(&b, " · ilk %s · son %s", excSeenTR(e.FirstSeen, loc), excSeenTR(e.LastSeen, loc))
		}
		if e.Message != "" {
			fmt.Fprintf(&b, " · %s", truncate(e.Message, 160))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// excSeenTR — SAF: ns → "06.12 03:37" (görüntüleyenin saat dilimi).
func excSeenTR(ns int64, loc *time.Location) string {
	return time.Unix(0, ns).In(loc).Format("02.01 15:04")
}
