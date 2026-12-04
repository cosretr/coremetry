package api

// ai_loop_health.go — v0.10.2532 (chat-improvement audit dilim 1): CoSRE
// DÖNGÜ SAĞLIĞI okuma ucu.
//
//   GET /api/ai/loop-health?days=1|7|30   (varsayılan 7)
//
// Neden: loop_stop künyesi (cosre_signals; yazım chat_exchange.go
// recordChatExchange → chat_loop_shape.go) ve cosre_interactions.verify
// kolonu her turda yazılıyordu, ama yalnız başarısız tur dedektörü künyenin
// stop / overflow alanını okuyordu. Tur / çağrı dağılımı, durma nedenleri,
// skill ıskaları, argüman doldurmaları, kesik / boş tur ve doğrulayıcı
// sonuçları hiçbir uçta yoktu. Bu uç ikisini okur, /ai "Döngü sağlığı"
// paneli çizer. YALNIZ okuma: tur davranışına dokunmaz.
//
// v0.10.2533 (dilim 12a): üçüncü okuma scope_check satırları (kapsam kararı
// sayacı; evidence shadow iken "açık olsaydı reddedilecek çağrı payı").
//
// Neden yeni tablo / MV YOK: tur başına tek satır; iki sınırlı okuma
// (chstore/cosre_loop_health.go: zaman + LIMIT + max_execution_time) ve
// 5 dk serveCached (routing-report emsali). Künye Go'da ayrıştırılır
// (cosrelearn.AggregateLoopHealth) — biçim tek yerde.
//
// Rol kapısı YOK (api-route §5): cevap yalnız SAYI ve kapalı küme anahtarı
// taşır (soru metni, e-posta, kimlik yok); viewer da görür. requireCopilot
// ile SARILMAZ (kardeş okumalar gibi): LLM istemez, AI kapalıyken de geçmiş
// turlar okunur. Kayıt: ai_routes.go registerAIRoutes.

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/cosrelearn"
)

const (
	loopHealthRowLimit   = 50000 // loop_stop okuma tavanı; aşılırsa truncated (en yeni kalır)
	loopHealthVerifyRows = 50000 // verify okuma tavanı
)

// LoopHealthVerifyKind — doğrulayıcının iddia türü başına sayaçları.
type LoopHealthVerifyKind struct {
	Kind     string `json:"kind"`
	Checked  int    `json:"checked"`
	Verified int    `json:"verified"`
	Derived  int    `json:"derived"`
	Mismatch int    `json:"mismatch"`
}

// LoopHealthVerify — doğrulayıcı (cosre_interactions.verify) özeti.
type LoopHealthVerify struct {
	// Turns — penceredeki tüm turlar (payda); Ran — verify dolu tur.
	Turns int `json:"turns"`
	Ran   int `json:"ran"`
	// Read — okunan (LIMIT içi) verify satırı; aşağıdaki sayaçlar bunun üstünde.
	Read          int                          `json:"read"`
	MismatchTurns int                          `json:"mismatchTurns"`
	Truncated     int                          `json:"truncated"`
	Checked       int                          `json:"checked"`
	Verified      int                          `json:"verified"`
	Derived       int                          `json:"derived"`
	Mismatch      int                          `json:"mismatch"`
	Kinds         []LoopHealthVerifyKind       `json:"kinds"`
	Tiers         []cosrelearn.LoopHealthCount `json:"tiers"`
	Enforce       []cosrelearn.LoopHealthCount `json:"enforce"`
	// Links — v0.10.2533 (chat-improvement dilim 6): cevaptaki uygulama içi
	// link denetimi (verify kolonunun " links=…" eki).
	Links LoopHealthVerifyLinks `json:"links"`
	// NegClaim — v0.10.2535 (chat-improvement dilim 4): olumsuz iddia
	// denetimi (verify kolonunun " neg=…" eki). Pay = Flagged / Turns.
	NegClaim LoopHealthVerifyNeg `json:"negClaim"`
}

// LoopHealthVerifyNeg — Turns = olumsuz iddia taşıyan tur; Flagged = iddiası
// dayanaksız (kaynak hatalı / kısmi / kırpık / okunmamış) işaretlenen tur.
type LoopHealthVerifyNeg struct {
	Turns   int `json:"turns"`
	Flagged int `json:"flagged"`
}

// LoopHealthVerifyLinks — link denetimi toplamları; Turns = denetimin link
// bulduğu tur.
type LoopHealthVerifyLinks struct {
	Turns    int `json:"turns"`
	Checked  int `json:"checked"`
	Replaced int `json:"replaced"`
	Dropped  int `json:"dropped"`
	Bare     int `json:"bare"`
}

// LoopHealthReport — ucun cevabı.
type LoopHealthReport struct {
	Days      int  `json:"days"`
	Truncated bool `json:"truncated"`
	cosrelearn.LoopHealth
	// Verify — nil: verify kolonu yok (iki-boot) ya da okuma başarısız.
	Verify *LoopHealthVerify `json:"verify"`
	// Scope — v0.10.2533 (dilim 12a): kapsam kararı (scope_check); nil =
	// okuma başarısız. Pay = out / eval (gölgede "açık olsaydı reddedilirdi").
	Scope *cosrelearn.ScopeCheckHealth `json:"scope"`
	// ArgMode — v0.10.2553: sohbetin bugünkü araç argümanı doğrulama kipi
	// (off | warn | enforce; ai.toolArgValidation.chat). Sayaçlar
	// (sums.arg_checked / arg_bad, cats.arg_bad_tools) yalnız kip off
	// değilken yazılır; off'ta panel "—" gösterir.
	ArgMode     string `json:"argMode"`
	GeneratedAt int64  `json:"generatedAt"`
}

func loopHealthKey(days int) string { return fmt.Sprintf("ai:loop-health:v4:d=%d", days) } // v2: scope alanı; v3: verify.negClaim; v4: argMode + arg_* sayaçları

func (s *Server) aiLoopHealth(w http.ResponseWriter, r *http.Request) {
	days := routingReportDays(r.URL.Query().Get("days")) // aynı sabit basamaklar: 1 | 7 | 30
	s.serveCached(w, r, loopHealthKey(days), 5*time.Minute, func(ctx context.Context) (any, error) {
		to := time.Now()
		from := to.Add(-time.Duration(days) * 24 * time.Hour)
		sigs, err := s.store.CosreLoopStopDetails(ctx, from, to, loopHealthRowLimit)
		if err != nil {
			return nil, err
		}
		recs := make([]cosrelearn.LoopStopRecord, len(sigs))
		for i, g := range sigs {
			recs[i] = cosrelearn.LoopStopRecord{At: g.CreatedAt, Detail: g.Detail}
		}
		rep := LoopHealthReport{Days: days, Truncated: len(sigs) >= loopHealthRowLimit,
			LoopHealth: cosrelearn.AggregateLoopHealth(recs, cosreSignalDetailMax), GeneratedAt: to.Unix(),
			ArgMode: chstore.CurrentAIToolArgValidation().Chat} // v0.10.2553
		turns, ran, compacts, ok, verr := s.store.CosreVerifyCompacts(ctx, from, to, loopHealthVerifyRows)
		if verr == nil && ok {
			v := aggregateVerifyCompacts(compacts)
			v.Turns, v.Ran = int(turns), int(ran)
			rep.Verify = &v
		}
		if sc, serr := s.store.CosreScopeCheckDetails(ctx, from, to, loopHealthRowLimit); serr == nil {
			scr := make([]cosrelearn.LoopStopRecord, len(sc))
			for i, g := range sc {
				scr[i] = cosrelearn.LoopStopRecord{At: g.CreatedAt, Detail: g.Detail}
			}
			agg := cosrelearn.AggregateScopeChecks(scr)
			rep.Scope = &agg
		}
		return rep, nil
	})
}

// parseVerifyCompact — SAF: verifyResult.compact() (+ " truncated",
// " enforce=<kip>"; answerVerifyTurn.finish) → katman, tür sayaçları.
// Biçim: "v1 tier=<t> <tür>=denetlenen/doğrulanan/türetilen/uyuşmayan …".
func parseVerifyCompact(c string) (tier string, kinds []LoopHealthVerifyKind, truncated bool, enforce string, ok bool) {
	f := strings.Fields(c)
	if len(f) == 0 || f[0] != "v1" {
		return "", nil, false, "", false
	}
	for _, tok := range f[1:] {
		if tok == "truncated" {
			truncated = true
			continue
		}
		k, v, has := strings.Cut(tok, "=")
		if !has {
			continue
		}
		switch k {
		case "tier":
			tier = v
		case "enforce":
			enforce = v
		case "links", "neg": // v0.10.2535 / v0.10.2535 — tür değil (parseVerifyLinks / parseVerifyNeg)
			continue
		default:
			p := strings.Split(v, "/")
			if len(p) != 4 {
				continue
			}
			var n [4]int
			bad := false
			for i := range p {
				x, err := strconv.Atoi(p[i])
				if err != nil || x < 0 {
					bad = true
					break
				}
				n[i] = x
			}
			if !bad {
				kinds = append(kinds, LoopHealthVerifyKind{Kind: k, Checked: n[0], Verified: n[1], Derived: n[2], Mismatch: n[3]})
			}
		}
	}
	return tier, kinds, truncated, enforce, true
}

// parseVerifyLinks — SAF: " links=denetlenen/değişen/sökülen/çıplak" eki
// (appLinkStats.compact); yoksa ok=false.
func parseVerifyLinks(c string) (appLinkStats, bool) {
	for _, tok := range strings.Fields(c) {
		v, has := strings.CutPrefix(tok, "links=")
		if !has {
			continue
		}
		p := strings.Split(v, "/")
		if len(p) != 4 {
			return appLinkStats{}, false
		}
		var n [4]int
		for i := range p {
			x, err := strconv.Atoi(p[i])
			if err != nil || x < 0 {
				return appLinkStats{}, false
			}
			n[i] = x
		}
		return appLinkStats{Checked: n[0], Replaced: n[1], Dropped: n[2], Bare: n[3]}, true
	}
	return appLinkStats{}, false
}

// parseVerifyNeg — SAF: " neg=ok" | " neg=flag:<tür>:<neden>" eki
// (negVerdict.compact); yoksa ya da tanınmazsa claim=false.
func parseVerifyNeg(c string) (claim, flagged bool) {
	for _, tok := range strings.Fields(c) {
		v, has := strings.CutPrefix(tok, "neg=")
		if !has {
			continue
		}
		switch {
		case v == "ok":
			return true, false
		case strings.HasPrefix(v, "flag:"):
			return true, true
		}
		return false, false
	}
	return false, false
}

// aggregateVerifyCompacts — SAF: verify değerleri → özet (tür sırası verifyKinds).
func aggregateVerifyCompacts(cs []string) LoopHealthVerify {
	var out LoopHealthVerify
	byKind := map[string]*LoopHealthVerifyKind{}
	tiers, enforce := map[string]int{}, map[string]int{}
	for _, c := range cs {
		tier, kinds, tr, enf, ok := parseVerifyCompact(c)
		if !ok {
			continue
		}
		out.Read++
		if tier != "" {
			tiers[tier]++
		}
		if enf != "" {
			enforce[enf]++
		}
		if tr {
			out.Truncated++
		}
		if ls, ok := parseVerifyLinks(c); ok { // v0.10.2533
			out.Links.Turns++
			out.Links.Checked += ls.Checked
			out.Links.Replaced += ls.Replaced
			out.Links.Dropped += ls.Dropped
			out.Links.Bare += ls.Bare
		}
		if claim, flagged := parseVerifyNeg(c); claim { // v0.10.2535
			out.NegClaim.Turns++
			if flagged {
				out.NegClaim.Flagged++
			}
		}
		mm := false
		for _, k := range kinds {
			a := byKind[k.Kind]
			if a == nil {
				a = &LoopHealthVerifyKind{Kind: k.Kind}
				byKind[k.Kind] = a
			}
			a.Checked += k.Checked
			a.Verified += k.Verified
			a.Derived += k.Derived
			a.Mismatch += k.Mismatch
			out.Checked += k.Checked
			out.Verified += k.Verified
			out.Derived += k.Derived
			out.Mismatch += k.Mismatch
			mm = mm || k.Mismatch > 0
		}
		if mm {
			out.MismatchTurns++
		}
	}
	out.Kinds = []LoopHealthVerifyKind{}
	seen := map[string]bool{}
	for _, k := range verifyKinds {
		if a := byKind[k]; a != nil {
			out.Kinds = append(out.Kinds, *a)
			seen[k] = true
		}
	}
	var extra []string // bilinmeyen tür: düşmez, ad sırasıyla sonda
	for k := range byKind {
		if !seen[k] {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	for _, k := range extra {
		out.Kinds = append(out.Kinds, *byKind[k])
	}
	out.Tiers = cosrelearn.SortedLoopHealthCounts(tiers)
	out.Enforce = cosrelearn.SortedLoopHealthCounts(enforce)
	return out
}
