package api

// chat_focus.go — konuşmanın servis dışındaki öznesi: dış sistem, veritabanı,
// kuyruk ya da istisna grubu; ayrıca okunan trace'in hata kaynağı ve
// yaygınlığı. Özne aracın argümanından ya da gövdesinden okunur, modelin
// metninden değil. "Bu kuyruk", "bu hata" diyen devam sorusu onu kullanır.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/mcptools"
)

const (
	focusExternal  = "external"
	focusDatabase  = "database"
	focusQueue     = "queue"
	focusException = "exception"
)

// chatFocus — konuşmanın son öznesi (ChatContext.Focus).
type chatFocus struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	ID      string `json:"id,omitempty"` // istisna: parmak izi; veritabanı: araç hedefi
	Service string `json:"service,omitempty"`
	FirstMs int64  `json:"firstMs,omitempty"`
	LastMs  int64  `json:"lastMs,omitempty"`
}

// focusNameRe — host, kuyruk, veritabanı ve istisna adı (çipe ve araca girer).
var focusNameRe = regexp.MustCompile(`^[\p{L}\p{N}._:/$@-]{2,160}$`)

// focusOf — SAF: başarılı araç çağrısının öznesi (nil = özne yok).
// services: katalog; giden çağrı hedefi bir servisse dış sistem değildir.
func focusOf(tool string, args map[string]any, content string, services []string) *chatFocus {
	var f *chatFocus
	switch tool {
	case mcptools.MessagingFlowName:
		f = &chatFocus{Kind: focusQueue, Name: argStr(args, "topic")}
	case dbHealthToolName:
		id := argStr(args, "database")
		name := id
		if t, ok := mcptools.ParseDBTarget(id); ok && t.DBName != "" && t.DBName != "default" {
			name = t.DBName
		}
		f = &chatFocus{Kind: focusDatabase, Name: name, ID: id}
	case mcptools.LFDependenciesName:
		target := argStr(args, "target")
		if argStr(args, "view") != "outbound" || strings.HasPrefix(target, "/") || containsFold(services, target) {
			return nil
		}
		f = &chatFocus{Kind: focusExternal, Name: target, Service: argStr(args, "service")}
	case "get_exception_samples", "list_exception_groups":
		f = exceptionFocus(content)
	}
	if f == nil || !focusNameRe.MatchString(f.Name) {
		return nil
	}
	return f
}

// exceptionFocus — SAF: örnek gövdesi ya da TEK gruplu liste.
func exceptionFocus(content string) *chatFocus {
	var b struct {
		Fingerprint string `json:"fingerprint"`
		ExType      string `json:"ex_type"`
		Service     string `json:"service"`
		First       string `json:"first_seen_iso"`
		Last        string `json:"last_seen_iso"`
		Groups      []struct {
			Fingerprint string `json:"fingerprint"`
			Type        string `json:"type"`
			Service     string `json:"service"`
			FirstSeen   int64  `json:"firstSeen"`
			LastSeen    int64  `json:"lastSeen"`
		} `json:"groups"`
	}
	if json.Unmarshal([]byte(content), &b) != nil {
		return nil
	}
	ms := func(iso string) int64 {
		t, err := time.Parse(time.RFC3339, iso)
		if err != nil {
			return 0
		}
		return t.UnixMilli()
	}
	if b.ExType != "" {
		return &chatFocus{Kind: focusException, Name: b.ExType, ID: b.Fingerprint, Service: b.Service, FirstMs: ms(b.First), LastMs: ms(b.Last)}
	}
	if len(b.Groups) != 1 {
		return nil
	}
	g := b.Groups[0]
	return &chatFocus{Kind: focusException, Name: g.Type, ID: g.Fingerprint, Service: g.Service, FirstMs: g.FirstSeen / 1e6, LastMs: g.LastSeen / 1e6}
}

var focusKindTR = map[string]string{focusExternal: "dış sistem", focusDatabase: "veritabanı", focusQueue: "kuyruk", focusException: "istisna"}

// focusLineTR — SAF: durum bloğunun satırı.
func focusLineTR(f *chatFocus, loc *time.Location) string {
	if f == nil {
		return ""
	}
	out := "- üzerinde konuşulan " + focusKindTR[f.Kind] + ": " + f.Name
	if f.Service != "" {
		out += " (servis " + f.Service + ")"
	}
	if loc == nil {
		loc = time.UTC
	}
	at := func(ms int64) string { return time.UnixMilli(ms).In(loc).Format("02.01.2006 15:04") }
	if f.FirstMs > 0 {
		out += ", ilk görülme " + at(f.FirstMs)
	}
	if f.LastMs > 0 {
		out += ", son görülme " + at(f.LastMs)
	}
	return out
}

// focusDeixisRe — "bu kuyruk", "aynı veritabanında", "o hata".
var focusDeixisRe = map[string]*regexp.Regexp{
	focusQueue:     regexp.MustCompile(`(^|\s)(bu|o|şu|aynı)\s+(kuyru|topic|konu)`),
	focusDatabase:  regexp.MustCompile(`(^|\s)(bu|o|şu|aynı)\s+(veritaban|db|database)`),
	focusExternal:  regexp.MustCompile(`(^|\s)(bu|o|şu|aynı)\s+(dış|host|sistem|adres|hedef)`),
	focusException: regexp.MustCompile(`(^|\s)(bu|o|şu|aynı)\s+(hata|istisna|exception)(?:\p{L}{0,3})(\s|$)`),
}

// focusAsked — SAF: soru taşınan özneyi işaret ediyor mu.
func focusAsked(q string, f *chatFocus) bool {
	if f == nil || focusDeixisRe[f.Kind] == nil {
		return false
	}
	low := normalizeGuidedMsg(q)
	return focusDeixisRe[f.Kind].MatchString(low) && !hasHowToShape(guidedTokens(low))
}

// focusCall — SAF: işaret edilen öznenin okuması.
func focusCall(f *chatFocus, rangeS int64) (string, map[string]any) {
	switch f.Kind {
	case focusQueue:
		return mcptools.MessagingFlowName, map[string]any{"topic": f.Name, "range_s": rangeS}
	case focusDatabase:
		id := f.ID
		if id == "" {
			id = f.Name
		}
		return dbHealthToolName, map[string]any{"database": id, "range_s": rangeS}
	case focusExternal:
		if f.Service != "" { // hedefli okuma çağıran servis ister
			return mcptools.LFDependenciesName, map[string]any{"service": f.Service, "view": "outbound", "target": f.Name, "range_s": rangeS}
		}
	case focusException:
		if f.ID != "" {
			return "get_exception_samples", map[string]any{"fingerprint": f.ID, "range_s": pastedExcRangeS, "limit": pastedExcSamples}
		}
	}
	return "", nil
}

// traceErrorLineTR — SAF: explain_trace gövdesinden hatanın kaynağı ve
// yaygınlığı ("" = hata yok ya da kanıt yok).
func traceErrorLineTR(tool, content string) string {
	if tool != mcptools.ExplainTraceName {
		return ""
	}
	var b struct {
		Evidence struct {
			Origin     *traceEvOrigin     `json:"origin"`
			Chain      []traceEvHop       `json:"chain"`
			Prevalence *traceEvPrevalence `json:"prevalence"`
		} `json:"evidence"`
	}
	if json.Unmarshal([]byte(content), &b) != nil {
		return ""
	}
	e, out := b.Evidence, ""
	if len(e.Chain) > 0 && e.Chain[0].Failed {
		h := e.Chain[0]
		out = "hatanın kaynağı " + strings.TrimSpace(h.Service+" "+clipRunes(h.Call, 80))
		if h.Error != "" {
			out += " (" + clipRunes(strings.Join(strings.Fields(h.Error), " "), 100) + ")"
		}
	} else if e.Origin != nil && e.Origin.Service != "" {
		out = "hatanın kaynağı " + e.Origin.Service
	}
	if p := e.Prevalence; out != "" && p != nil && p.Kind == tracePrevError {
		out += fmt.Sprintf("; aynı işlem %d dk içinde %d çağrıda %d hata verdi", p.WindowMin, p.Calls, p.Errors)
	}
	return out
}

// noteFocus — SAF: araç sonucunun öznesi ve trace hatası duruma.
func noteFocus(c ChatContext, tool string, args map[string]any, content string, services []string) ChatContext {
	if f := focusOf(tool, args, content, services); f != nil {
		c.Focus = f
	}
	if tool == mcptools.ExplainTraceName {
		c.TraceErr = traceErrorLineTR(tool, content)
	}
	return c
}

// withoutFocus — SAF: konu değişti (başka servis, düzeltme, temizleme).
func withoutFocus(c ChatContext) ChatContext {
	c.Focus, c.TraceErr = nil, ""
	return c
}
