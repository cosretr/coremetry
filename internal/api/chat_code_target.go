package api

// chat_code_target.go — v0.10.2542 (operatör isteği ve onayı 2026-12-04:
// "gerekirse servis ismi yerine REST endpoint method adresinden de bulsun;
// birden fazla repo çıkarsa da kullanıcıya hangi repoya bakması gerektiğini
// sorabilir").
//
// Kod turunun HEDEF çözümü. Yalnız AÇIK kod turunda (ct.On: hap, teklif
// onayı) ve bağımsız sohbette koşar; panel takibi, evalset ve hapsız tur
// buraya girmez — kapılar chat_code_turn.go'nunkiler.
//
//  1. ENDPOINT → servis / depo. Kaynak YALNIZ kullanıcının KENDİ son mesajı
//     (lastUserText; teklif / seçim kabulünde sunucunun sakladığı özgün soru):
//     endpointMention (chat_endpoint_prefetch.go) metot + yol çıkarır. Önce
//     telemetri: operasyon kataloğu adayları (opCatalogCandidates +
//     endpointCatalogTokens) ve matchEndpoint (şablon eşleşmesi
//     routeTemplateEqual: /orders/123 ↔ /orders/{id}). Baskın servis kuralı
//     (≥3× çağrı) kodda UYGULANMAZ: geçit / BFF / arka uç aynı yolu sunar,
//     birden çok servis = soru. Ekran servisi adaylardaysa o seçilir (zaten
//     kapsamda). Telemetride aday yoksa ve kod araması açıksa yolun metni
//     organizasyon kod aramasıyla (devops.EndpointRepoCandidates →
//     searchWithRecency) aranır; aday (proje, depo) çiftleri.
//  2. TEK aday → bu turun kod kapsamına girer (resolvedCodeScope tohumu) ve
//     depo bağlaması ctx'e yazılır (codeTargetsKey; sourceRepoFor okur).
//     Model servis / depo SEÇEMEZ: kapsamı genişleten tek yol kullanıcının
//     metnindeki endpoint ve sunucunun çözdüğü aday. Model metni, araç sonucu
//     ve log satırındaki endpoint kapsam DEĞİLDİR
//     (TestInjectedLogEndpointCannotOpenScope).
//  3. BİRDEN ÇOK aday → LLM'siz soru: "Hangi depoya bakayım?" (data-question
//     kind code_target, en çok codeTargetOptionsMax seçenek, fazlası more).
//     Seçenek kimlikleri (t1…tN) sunucunun kapalı kümesi; bekleyen soruya
//     bağlıdır (chatPendingAsk.Targets) — bekleyen soru yoksa seçim yok
//     sayılır. Seçim konuşmaya yazılır (ChatContext.CodeTargets, ≤8): aynı
//     endpoint bir daha sorulmaz.
//  4. PROJE belirsizliği (v0.10.2538 "aynı adlı depo birden çok projede"):
//     hedefin deposu için devops.ProjectChoices ≥2 proje dönerse aynı kartla
//     proje sorulur. Seçilen proje YALNIZ bu konuşmanın kod turlarında
//     kullanılır; katalog pini YAZILMAZ.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/devops"
)

const (
	pendingKindCodeTarget = "code_target"
	// codeTargetOptionsMax — karttaki en çok seçenek (uistream.QuestionMaxOptionsFor).
	codeTargetOptionsMax = 4
	// codeTargetsMemoMax — konuşmada hatırlanan en çok seçim.
	codeTargetsMemoMax = 8
	// codeTargetCandMax — çözümün tuttuğu en çok aday (soru metni için sayım).
	codeTargetCandMax = 20
)

// codeTarget — çözülen ya da seçilen kod hedefi.
type codeTarget struct {
	// Key — read_source_code / repo_overview / search_code'un service argümanı:
	// telemetri adayında servis adı, kod araması adayında depo adı.
	Key     string `json:"key"`
	Service string `json:"service,omitempty"`
	Repo    string `json:"repo,omitempty"`
	Project string `json:"project,omitempty"`
	Label   string `json:"label"`
	// Via — çözümün kaynağı: telemetry | code_search | project | chosen.
	Via string `json:"via,omitempty"`
}

// codeTargetKey — SAF: hatırlama anahtarı.
func codeTargetKey(method, path string) string {
	return "ep:" + strings.ToUpper(strings.TrimSpace(method)) + " " + strings.ToLower(strings.TrimSpace(path))
}

func codeProjectKey(repo string) string { return "proj:" + strings.ToLower(strings.TrimSpace(repo)) }

// endpointLabelOf — SAF: "POST /x" (fiil yoksa yalnız yol).
func endpointLabelOf(method, path string) string { return strings.TrimSpace(method + " " + path) }

// codeTargetsFromMatch — SAF: matchEndpoint sonucunun servisleri (tekil;
// baskın + alternatifler ya da seçenekler). Ekran servisi aralarındaysa
// yalnız o.
func codeTargetsFromMatch(m endpointMatch, screen string) []codeTarget {
	var gs []endpointGroup
	if m.Pick != nil {
		gs = append(gs, *m.Pick)
		gs = append(gs, m.Alternatives...)
	} else {
		gs = m.Choices
	}
	var out []codeTarget
	seen := map[string]bool{}
	for _, g := range gs {
		if g.Service == "" || seen[g.Service] {
			continue
		}
		seen[g.Service] = true
		out = append(out, codeTarget{Key: g.Service, Service: g.Service, Label: g.Service, Via: "telemetry"})
	}
	if screen = strings.TrimSpace(screen); screen != "" {
		for _, t := range out {
			if t.Service == screen {
				return []codeTarget{t}
			}
		}
	}
	return out
}

// codeTargetsFromRepos — SAF: kod araması adayları.
func codeTargetsFromRepos(rs []devops.RepoCandidate) []codeTarget {
	out := make([]codeTarget, 0, len(rs))
	for _, r := range rs {
		if len(out) >= codeTargetCandMax {
			break
		}
		out = append(out, codeTarget{Key: r.Repo, Repo: r.Repo, Project: r.Project, Label: r.Project + " / " + r.Repo, Via: "code_search"})
	}
	return out
}

// codeSearchTextForPath — SAF: kod aramasının metni. İlk şablon / kimlik
// parçasından önceki literal önek (en az bir ≥2 karakterlik parça); önek
// yoksa en uzun literal parça. Tırnaklı (tam ifade araması).
func codeSearchTextForPath(path string) string {
	segs := strings.Split(strings.Trim(path, "/"), "/")
	var lit []string
	for _, s := range segs {
		if isPlaceholderSegment(s) || isIDSegment(s) {
			break
		}
		lit = append(lit, s)
	}
	text := ""
	for _, s := range lit {
		if len(s) >= 2 {
			text = "/" + strings.Join(lit, "/")
			break
		}
	}
	if text == "" {
		for _, s := range segs {
			if !isPlaceholderSegment(s) && !isIDSegment(s) && len(s) > len(text) {
				text = s
			}
		}
	}
	if len(text) < 2 {
		return ""
	}
	return `"` + text + `"`
}

// codeTargetQuestion — SAF: kartın tel gövdesi ve bekleyen sorunun seçenek
// kimlikleri. subject = endpoint ya da depo.
func codeTargetQuestion(subject, text string, cands []codeTarget) (questionPayload, []string) {
	n := min(len(cands), codeTargetOptionsMax)
	q := questionPayload{Kind: pendingKindCodeTarget, Text: text, Subject: subject, AllowFree: true, More: len(cands) - n}
	ids := make([]string, 0, n)
	for i, c := range cands[:n] {
		id := fmt.Sprintf("t%d", i+1)
		ids = append(ids, id)
		q.Options = append(q.Options, questionOption{ID: id, Label: c.Label})
	}
	return q, ids
}

// codeTargetAskTR — SAF: sorunun düz metni (balon + arşiv).
func codeTargetAskTR(subject string, total int, project bool) string {
	what := fmt.Sprintf("%s için %d aday buldum", subject, total)
	if project {
		what = fmt.Sprintf("%s deposu %d projede var", subject, total)
	}
	s := what + "; hangi depoya bakayım?"
	if total > codeTargetOptionsMax {
		s += fmt.Sprintf(" (+%d daha — soruyu daraltabilirsin)", total-codeTargetOptionsMax)
	}
	return s
}

// codeTargetLeadTR — SAF: v2 balonunun cümlesi (soru kısmı kartta).
func codeTargetLeadTR(text string) string {
	if i := strings.Index(text, "; hangi depoya bakayım?"); i > 0 {
		return text[:i] + "."
	}
	return text
}

// codeTargetsCtxKey — bu turun depo bağlamaları (sourceRepoFor okur).
type codeTargetsCtxKey struct{}

func withCodeTarget(ctx context.Context, t codeTarget) context.Context {
	return context.WithValue(ctx, codeTargetsCtxKey{}, &t)
}

// codeTargetFor — ctx'teki hedef bu servis anahtarına mı ait.
func codeTargetFor(ctx context.Context, key string) *codeTarget {
	t, _ := ctx.Value(codeTargetsCtxKey{}).(*codeTarget)
	if t == nil || t.Key != key {
		return nil
	}
	return t
}

// rememberCodeTarget — seçimi konuşmaya yazar (≤8; dolunca yeni seçim
// yazılmaz — sıkı yön: kayıt şişmez).
func (st *chatContextState) rememberCodeTarget(key string, t codeTarget) {
	if st == nil || key == "" {
		return
	}
	if st.ctx.CodeTargets == nil {
		st.ctx.CodeTargets = map[string]codeTarget{}
	}
	if _, ok := st.ctx.CodeTargets[key]; !ok && len(st.ctx.CodeTargets) >= codeTargetsMemoMax {
		return
	}
	st.ctx.CodeTargets[key], st.dirty = t, true
}

func (st *chatContextState) rememberedCodeTarget(key string) (codeTarget, bool) {
	if st == nil || st.ctx.CodeTargets == nil {
		return codeTarget{}, false
	}
	t, ok := st.ctx.CodeTargets[key]
	return t, ok
}

// codeTargetTurn — çözümün sonucu.
type codeTargetTurn struct {
	Target *codeTarget
	Asked  bool // soru kartı yayınlandı; çağıran "done" yayınlayıp döner
}

// chatCodeTargetTier — açık kod turunda (ct.On, bağımsız) hedef çözümü.
func (s *Server) chatCodeTargetTier(ctx context.Context, emit func(string, any), req *chatRequest, cst *chatContextState) codeTargetTurn {
	var out codeTargetTurn
	q := lastUserText(req.Messages)
	screen := strings.TrimSpace(req.Context.Service)
	var tgt *codeTarget
	if method, path, ok := endpointMention(q); ok {
		key := codeTargetKey(method, path)
		label := endpointLabelOf(method, path)
		if t, ok := cst.rememberedCodeTarget(key); ok {
			t.Via = "chosen"
			tgt = &t
		} else {
			cands := s.endpointCodeTargets(ctx, method, path, screen)
			switch {
			case len(cands) == 1:
				tgt = &cands[0]
			case len(cands) > 1:
				if !s.canRemember(cst) {
					emit("step", map[string]string{"label": "Kod hedefi: " + label + " için birden çok aday var; seçim hatırlanamadığı için sorulmadı"})
					return out
				}
				s.askCodeTarget(ctx, emit, cst, key, label, q, codeTargetAskTR(label, len(cands), false), cands)
				out.Asked = true
				return out
			default:
				emit("step", map[string]string{"label": "Kod hedefi: " + label + " telemetride ve kod aramasında bulunamadı"})
			}
		}
		if tgt != nil {
			emit("step", map[string]string{"label": "Kod hedefi: " + label + " → " + tgt.Label + " (" + codeTargetViaTR(tgt.Via) + ")"})
		}
	}
	// Proje belirsizliği: hedefin (yoksa ekran servisinin) deposu.
	key := screen
	if tgt != nil {
		key = tgt.Key
	}
	if key != "" && (tgt == nil || tgt.Project == "") && s.devops != nil && s.devops.Configured() {
		if t, asked := s.codeProjectChoice(ctx, emit, cst, key, tgt, q); asked {
			out.Asked = true
			return out
		} else if t != nil {
			tgt = t
		}
	}
	out.Target = tgt
	return out
}

func codeTargetViaTR(via string) string {
	switch via {
	case "telemetry":
		return "telemetri"
	case "code_search":
		return "kod araması"
	case "chosen":
		return "konuşmadaki seçim"
	case "project":
		return "seçilen proje"
	}
	return via
}

// endpointCodeTargets — telemetri > kod araması.
func (s *Server) endpointCodeTargets(ctx context.Context, method, path, screen string) []codeTarget {
	if s.store != nil || opCatalogSeam != nil {
		if cands, err := s.opCatalogCandidates(ctx, endpointCatalogTokens(path), opCandidateLimit); err == nil {
			if ts := codeTargetsFromMatch(matchEndpoint(method, path, cands, ""), screen); len(ts) > 0 {
				return ts
			}
		}
	}
	if s.devops == nil || !s.devops.CodeSearchEnabled() {
		return nil
	}
	text := codeSearchTextForPath(path)
	if text == "" {
		return nil
	}
	if ok, _ := s.sourceRateAllow(ctx, sourceRateSearch); !ok {
		return nil
	}
	rs, err := s.devops.EndpointRepoCandidates(ctx, text)
	if err != nil {
		return nil
	}
	return codeTargetsFromRepos(rs)
}

// codeProjectChoice — hedefin deposu birden çok projedeyse: hatırlanan
// seçim ya da soru.
func (s *Server) codeProjectChoice(ctx context.Context, emit func(string, any), cst *chatContextState, key string, tgt *codeTarget, q string) (*codeTarget, bool) {
	var res devops.RepoResolution
	if tgt != nil && tgt.Repo != "" {
		res = devops.RepoResolution{Repo: tgt.Repo}
	} else {
		r, miss, _ := s.sourceRepoFor(ctx, key)
		if miss != "" {
			return nil, false
		}
		res = r
	}
	pk := codeProjectKey(res.Repo)
	if t, ok := cst.rememberedCodeTarget(pk); ok {
		t.Key, t.Via = key, "project"
		if tgt != nil {
			t.Service, t.Label = tgt.Service, tgt.Label
		}
		emit("step", map[string]string{"label": "Kod hedefi: " + res.Repo + " → proje " + t.Project + " (konuşmadaki seçim)"})
		return &t, false
	}
	projects := s.devops.ProjectChoices(ctx, res.Repo, res.Project)
	if len(projects) < 2 || !s.canRemember(cst) {
		return nil, false
	}
	svc := key
	if tgt != nil {
		svc = tgt.Service
	}
	cands := make([]codeTarget, 0, len(projects))
	for _, p := range projects {
		cands = append(cands, codeTarget{Key: key, Service: svc, Repo: res.Repo, Project: p, Label: p + " / " + res.Repo, Via: "project"})
	}
	s.askCodeTarget(ctx, emit, cst, pk, res.Repo, q, codeTargetAskTR(res.Repo, len(cands), true), cands)
	return nil, true
}

// askCodeTarget — LLM'siz soru: düz metin cevap + kart + bekleyen soru.
func (s *Server) askCodeTarget(ctx context.Context, emit func(string, any), cst *chatContextState, key, subject, question, text string, cands []codeTarget) {
	qp, ids := codeTargetQuestion(subject, text, cands)
	chatExchangeFrom(ctx).noteRoute("code_target_ask")
	// v2: soru kartta (başlık katalogdan); balonda yalnız bağlam cümlesi.
	// v1 / kart çizemeyen istemci: düz metin sorunun tamamı.
	bubble := text
	if cosreV2Marked(ctx) {
		bubble = codeTargetLeadTR(text)
	}
	emit("answer", map[string]any{"text": bubble, "sources": []any{}, "links": []guidedAnswerLink{}, "allowedLinks": []string{}})
	if cosreV2Marked(ctx) {
		emit(chatQuestionEventKind, qp)
	}
	kept := cands[:len(ids)]
	cst.setPending(&chatPendingAsk{Kind: pendingKindCodeTarget, Question: clipRunes(strings.TrimSpace(question), chatPendingQuestionMax),
		Entity: key, Options: ids, Targets: append([]codeTarget(nil), kept...), AskedAt: time.Now().UnixNano()})
}

// codeTargetReplyClass — SAF: kart seçeneği (kapalı küme, birebir) ya da
// serbest metin = seçeneğin etiketi / anahtarı (harf duyarsız). Başka metin →
// düşer.
func codeTargetReplyClass(p *chatPendingAsk, option, reply string, v2 bool) (int, bool) {
	if p == nil {
		return -1, false
	}
	if v2 && option != "" {
		for i, id := range p.Options {
			if id == option && i < len(p.Targets) {
				return i, true
			}
		}
	}
	r := strings.TrimSpace(strings.Trim(strings.TrimSpace(reply), ".!?"))
	for i, t := range p.Targets {
		if i >= len(p.Options) {
			break
		}
		if strings.EqualFold(r, t.Label) || strings.EqualFold(r, t.Key) || (t.Project != "" && t.Via == "project" && strings.EqualFold(r, t.Project)) {
			return i, true
		}
	}
	return -1, false
}

// chatCodeTargetReply — bekleyen soru code_target ise bu turun seçimini
// yorumlar: seçim hatırlanır ve özgün soru yeniden yürür. Başka türdense
// dokunmaz.
func (s *Server) chatCodeTargetReply(ctx context.Context, emit func(string, any), req *chatRequest, cst *chatContextState) {
	if cst == nil || cst.ctx.Pending == nil || cst.ctx.Pending.Kind != pendingKindCodeTarget {
		return
	}
	p, ok := cst.takePending(time.Now())
	if !ok {
		return
	}
	i, picked := codeTargetReplyClass(p, req.Context.ClarifyOption, lastUserText(req.Messages), cosreV2Marked(ctx))
	if !picked {
		if x := chatExchangeFrom(ctx); x != nil {
			x.noteStep(map[string]any{"tool": clarifyReplyTool, "args": `{"kind":"code_target","reply":"dropped"}`, "i": -1}, time.Now())
		}
		return
	}
	t := p.Targets[i]
	t.Via = "chosen"
	cst.rememberCodeTarget(p.Entity, t)
	n := emitGuidedStep(emit, clarifyReplyTool, `{"kind":"code_target","reply":"`+p.Options[i]+`"}`)
	emitGuidedStepResult(emit, n, clarifyReplyTool, "bekleyen soru (code_target): "+clipRunes(p.Question, 200)+"\ncevap: "+t.Label+" — özgün soru bu hedefle yeniden cevaplanıyor", nil)
	req.Messages = replaceLastUserText(req.Messages, p.Question)
}

// codeTargetPromptTR — SAF: hedef çözüldüyse döngü isteminin tek satırı; yoksa "".
func codeTargetPromptTR(t *codeTarget) string {
	if t == nil {
		return ""
	}
	return copilot.CodeTargetLine(t.Key, t.Label) + "\n\n"
}

// codeTargetResolution — sourceRepoFor'un hedef bağlaması: kod araması
// adayında depo + proje aynen; proje seçiminde ResolveRepo'nun deposu
// korunur, proje seçilenle değişir.
func codeTargetResolution(t *codeTarget, res devops.RepoResolution) devops.RepoResolution {
	switch {
	case t == nil:
		return res
	case t.Via == "code_search" || (t.Repo != "" && t.Service == ""):
		return devops.RepoResolution{Repo: t.Repo, Source: "endpoint_search", Project: devops.ProjectHint{Value: t.Project, Source: "conversation"}}
	case t.Project != "" && t.Repo != "" && strings.EqualFold(res.Repo, t.Repo):
		res.Project = devops.ProjectHint{Value: t.Project, Source: "conversation"}
	}
	return res
}

// codeTargetIf — SAF: koşul tutmazsa nil.
func codeTargetIf(ok bool, t *codeTarget) *codeTarget {
	if !ok {
		return nil
	}
	return t
}

// codeTargetKeyOf — SAF: hedefin kapsam anahtarı ("" = hedef yok).
func codeTargetKeyOf(t *codeTarget) string {
	if t == nil {
		return ""
	}
	return t.Key
}
