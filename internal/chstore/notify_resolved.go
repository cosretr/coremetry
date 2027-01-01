package chstore

// notify_resolved.go — v0.10.2578 "ÇÖZÜLDÜ" bildirimi (spec:
// docs/notify/resolved-notify-spec.md; operatör kararı 2026-12-05).
//
// Bulgu: dedektörlerin kapanış yolları (~37 MarkResolved çağrısı) bildirimciyi
// çağırmıyor; ÇÖZÜLDÜ yalnız emekli incident'ta gidiyordu ve konu kaydı açık
// kaldığı için aynı imzanın sonraki açılışları "GÜNCELLEME" etiketi alıyor.
//
// Karar: ÇÖZÜLDÜ YALNIZ açılış bildirimi gerçekten gitmiş Problem'e, P3'e
// asla (ekip maili ayrı: açılış mailini alan ekip önceliğe bakılmadan kapanışı da
// alır, notify_team_mail.go TeamMailClosingOf). Kanca dedektörlerde DEĞİL: lider kilitli tek döngü
// (notify/resolved_notify.go) kapanmış satırları problems tablosundan okur —
// bütün kapanış yolları (dedektör, bayat süpürme, toplu "çözüldü") tek yerden.
//
// Kip notify_policy.resolvedNotify (off | shadow | enforce), varsayılan shadow:
//
//	off     okuma yok, kayıt yok
//	shadow  GÖNDERİM YOK; kararlar notification_log'a işaret olarak
//	        (channel_kind='policy', error = resolved_notify:*) + replay'de
//	        okuma anında "resolved" bölümü
//	enforce ÇÖZÜLDÜ mevcut huniden (SendProblemAlert, status=resolved) gider;
//	        ardından resolved_notify:sent işareti
//
// Kural (SAF, ResolvedNotifyVerdict, tablo testli) — karar anı = kapanış +
// flap süresi (varsayılan 15 dk):
//
//	kapanmamış / kapanış anı yok / notify-only       → uygulanmaz
//	pm: satırı motorun kendi nedeniyle kapandı       → uygulanmaz (arıza bitmedi)
//	karar anı gelmedi                                → bekle
//	Problem için başarılı gönderim yok               → not_opened
//	gönderilen en yüksek öncelik P3                  → p3
//	aynı imza kapanış..karar anı içinde yeniden açıldı → flap
//	aynı imzanın başka bir Problem'i karar anında açık → sibling_open
//	aksi                                             → gönder

import (
	"context"
	"sort"
	"time"
)

// ÇÖZÜLDÜ flap süresi sınırları (dk).
const (
	ResolvedNotifyFlapMinDefault = 15
	ResolvedNotifyFlapMinMax     = 120
)

// Kalıcı işaret kodları — notification_log.error (channel_kind='policy',
// related_kind='policy', related_id = problem kimliği). Gönderim değildir.
const (
	NotifyResolvedWouldSend   = "resolved_notify:would_send"
	NotifyResolvedSent        = "resolved_notify:sent"
	NotifyResolvedSkipP3      = "resolved_notify:skip_p3"
	NotifyResolvedSkipFlap    = "resolved_notify:skip_flap"
	NotifyResolvedSkipSibling = "resolved_notify:skip_sibling"
)

// ResolvedNotifyVerdict sonuçları.
const (
	ResolvedNotifyNA        = ""
	ResolvedNotifyWait      = "wait"
	ResolvedNotifySend      = "send"
	ResolvedNotifyNotOpened = "not_opened"
	ResolvedNotifyP3        = "p3"
	ResolvedNotifyFlap      = "flap"
	ResolvedNotifySibling   = "sibling_open"
)

// ResolvedSendFacts — bir Problem'in başarılı gönderimleri (notification_log,
// related_kind='problem', policy / none / ignore ve ekibin çözüldü maili hariç); P* = konu satırında
// "[P1]" / "[P2]" / "[P3]" etiketi taşıyan başarılı gönderim sayısı.
type ResolvedSendFacts struct {
	OK, P1, P2, P3 int
}

// ResolvedNotifyInput — kararın girdisi.
type ResolvedNotifyInput struct {
	Problem Problem
	Sends   ResolvedSendFacts
	// Others — aynı kuralın diğer satırları (açık olanlar + kapanıştan sonra
	// açılanlar); imza karşılaştırması burada.
	Others   []Problem
	FlapMin  int
	Priority ProblemPriorityConfig
}

// ResolvedNotifyDecision — karar + gerekçe ayrıntısı.
type ResolvedNotifyDecision struct {
	Verdict  string
	Priority string // ÇÖZÜLDÜ'nün dayandığı öncelik (gönderilen en yüksek)
	DueAt    int64  // karar anı (kapanış + flap)
	By       string // flap / sibling: diğer Problem'in kimliği
	// Settled — kapanış kalıcı (flap ve açık kardeş yok). Açılış mailini alan ekip
	// kapanışı Verdict'in öncelik ve kanal koşullarına bakılmadan alır.
	Settled bool
}

// resolvedClosedBy — SAF: o, at anında kapalı mı.
func resolvedClosedBy(o Problem, at int64) bool {
	if o.ResolvedAt != nil && *o.ResolvedAt > 0 {
		return *o.ResolvedAt <= at
	}
	return o.Status == "resolved" // kapanış anı yok: kapalı say
}

// resolvedSentPriority — SAF: gönderilen en yüksek öncelik; etiket yoksa
// açılış anındaki öncelik merdiveni.
func resolvedSentPriority(p Problem, s ResolvedSendFacts, cfg ProblemPriorityConfig) string {
	switch {
	case s.P1 > 0:
		return "P1"
	case s.P2 > 0:
		return "P2"
	case s.P3 > 0:
		return "P3"
	}
	at := p.StartedAt
	if at <= 0 && p.ResolvedAt != nil {
		at = *p.ResolvedAt
	}
	prio, _ := computePriority(p, at, cfg)
	return prio
}

// ResolvedNotifyVerdict — SAF: ÇÖZÜLDÜ kararı (dosya başı tablosu).
func ResolvedNotifyVerdict(in ResolvedNotifyInput, now time.Time) ResolvedNotifyDecision {
	p := in.Problem
	if p.Status != "resolved" || p.ResolvedAt == nil || *p.ResolvedAt <= 0 || OpenHoldNotifyOnly(p.RuleID, p.Kind) || EngineQuietClosed(p) {
		return ResolvedNotifyDecision{Verdict: ResolvedNotifyNA}
	}
	r := *p.ResolvedAt
	flap := in.FlapMin
	if flap < 0 {
		flap = 0
	}
	d := ResolvedNotifyDecision{DueAt: r + int64(flap)*int64(time.Minute)}
	if now.UnixNano() < d.DueAt {
		d.Verdict = ResolvedNotifyWait
		return d
	}
	blocked, by := resolvedBlockedBy(p, in.Others, r, d.DueAt)
	d.Settled = blocked == ""
	if in.Sends.OK <= 0 {
		d.Verdict = ResolvedNotifyNotOpened
		return d
	}
	d.Priority = resolvedSentPriority(p, in.Sends, in.Priority)
	if d.Priority == "P3" {
		d.Verdict = ResolvedNotifyP3
		return d
	}
	if blocked != "" {
		d.Verdict, d.By = blocked, by
		return d
	}
	d.Verdict = ResolvedNotifySend
	return d
}

// resolvedBlockedBy — SAF: aynı imza kapanış..karar anı içinde yeniden açıldı mı
// (flap), karar anında açık kardeşi var mı; ikisi de yoksa "".
func resolvedBlockedBy(p Problem, others []Problem, resolvedAt, dueAt int64) (verdict, by string) {
	sig := RuleProblemVerdictSignature(p.RuleID, p.Service)
	if sig == "" {
		return "", ""
	}
	for _, o := range others {
		if o.ID == p.ID || RuleProblemVerdictSignature(o.RuleID, o.Service) != sig || o.StartedAt <= 0 || o.StartedAt > dueAt {
			continue
		}
		if o.StartedAt >= resolvedAt {
			return ResolvedNotifyFlap, o.ID
		}
		if !resolvedClosedBy(o, dueAt) {
			return ResolvedNotifySibling, o.ID
		}
	}
	return "", ""
}

// ResolvedNotifyMarkerCode — SAF: karar → işaret kodu (shadow / enforce).
// "" = işaret yazılmaz (uygulanmaz / bekle / açılışı gitmemiş — hacim).
func ResolvedNotifyMarkerCode(verdict string, enforce bool) string {
	switch verdict {
	case ResolvedNotifySend:
		if enforce {
			return NotifyResolvedSent
		}
		return NotifyResolvedWouldSend
	case ResolvedNotifyP3:
		return NotifyResolvedSkipP3
	case ResolvedNotifyFlap:
		return NotifyResolvedSkipFlap
	case ResolvedNotifySibling:
		return NotifyResolvedSkipSibling
	}
	return ""
}

// ── Okumalar (döngü; her biri sınırlı) ───────────────────────────────────

const (
	resolvedNotifyCandLimit   = 2000
	resolvedNotifyOthersLimit = 20000
	resolvedNotifyMarksLimit  = 50000
)

// resolvedProblemsSQL — SAF: [from, to) içinde kapanmış satırlar.
func resolvedProblemsSQL(selectExpr string, from, to time.Time) (string, []any) {
	return `
		SELECT ` + selectExpr + `
		FROM problems FINAL
		WHERE status = 'resolved'
		  AND resolved_at >= toDateTime64(?, 9, 'UTC') AND resolved_at < toDateTime64(?, 9, 'UTC')
		ORDER BY resolved_at ASC
		LIMIT ?
		SETTINGS max_execution_time = 10`,
		[]any{chDateTime64Arg(from), chDateTime64Arg(to), resolvedNotifyCandLimit}
}

// resolvedSiblingsSQL — SAF: aynı kuralların açık satırları + since'ten
// sonra açılanlar.
func resolvedSiblingsSQL(selectExpr string, ruleIDs []string, since time.Time) (string, []any) {
	return `
		SELECT ` + selectExpr + `
		FROM problems FINAL
		WHERE rule_id IN (?)
		  AND (status = 'open' OR started_at >= toDateTime64(?, 9, 'UTC'))
		LIMIT ?
		SETTINGS max_execution_time = 10`,
		[]any{ruleIDs, chDateTime64Arg(since), resolvedNotifyOthersLimit}
}

func (s *Store) queryProblems(ctx context.Context, q string, args []any, cols problemCols) ([]Problem, error) {
	rows, err := s.conn.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Problem
	for rows.Next() {
		p, err := scanProblemRow(rows, cols)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ResolvedProblemsBetween — [from, to) içinde kapanmış Problem'ler.
func (s *Store) ResolvedProblemsBetween(ctx context.Context, from, to time.Time) ([]Problem, error) {
	cols := s.problemCols()
	q, args := resolvedProblemsSQL(problemSelectExprFor(cols), from, to)
	return s.queryProblems(ctx, q, args, cols)
}

// ResolvedNotifySiblings — kuralların açık satırları + since'ten sonra açılanlar.
func (s *Store) ResolvedNotifySiblings(ctx context.Context, ruleIDs []string, since time.Time) ([]Problem, error) {
	if len(ruleIDs) == 0 {
		return nil, nil
	}
	cols := s.problemCols()
	q, args := resolvedSiblingsSQL(problemSelectExprFor(cols), ruleIDs, since)
	return s.queryProblems(ctx, q, args, cols)
}

// problemSendFactsSQL — SAF: kimlik başına başarılı gönderim + etiket sayıları.
func problemSendFactsSQL(ids []string, since time.Time) (string, []any) {
	return `
		SELECT related_id,
		       countIf(ok = 1)                                   AS ok_n,
		       countIf(ok = 1 AND position(subject, '[P1]') > 0) AS p1_n,
		       countIf(ok = 1 AND position(subject, '[P2]') > 0) AS p2_n,
		       countIf(ok = 1 AND position(subject, '[P3]') > 0) AS p3_n
		FROM notification_log
		WHERE sent_at >= toDateTime64(?, 9, 'UTC')
		  AND channel_kind NOT IN ('none', 'ignore', 'policy') AND channel_name != ?
		  AND related_kind = 'problem' AND related_id IN (?)
		GROUP BY related_id
		LIMIT ?
		SETTINGS max_execution_time = 10`,
		[]any{chDateTime64Arg(since), TeamMailResolvedChannel, ids, len(ids)}
}

// ProblemSendFacts — kimlik → başarılı gönderim özeti (since'ten bu yana).
func (s *Store) ProblemSendFacts(ctx context.Context, ids []string, since time.Time) (map[string]ResolvedSendFacts, error) {
	out := map[string]ResolvedSendFacts{}
	if len(ids) == 0 {
		return out, nil
	}
	q, args := problemSendFactsSQL(ids, since)
	rows, err := s.conn.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var ok, p1, p2, p3 uint64
		if err := rows.Scan(&id, &ok, &p1, &p2, &p3); err != nil {
			return nil, err
		}
		out[id] = ResolvedSendFacts{OK: int(ok), P1: int(p1), P2: int(p2), P3: int(p3)}
	}
	return out, rows.Err()
}

// resolvedMarkersSQL — SAF: since'ten bu yana ÇÖZÜLDÜ işaretleri.
func resolvedMarkersSQL(since time.Time) (string, []any) {
	return `
		SELECT related_id, error, toUnixTimestamp64Nano(sent_at) AS at
		FROM notification_log
		WHERE sent_at >= toDateTime64(?, 9, 'UTC')
		  AND channel_kind = 'policy' AND related_kind = 'policy'
		  AND error IN (?, ?, ?, ?, ?)
		ORDER BY sent_at DESC
		LIMIT ?
		SETTINGS max_execution_time = 10`,
		[]any{chDateTime64Arg(since), NotifyResolvedWouldSend, NotifyResolvedSent, NotifyResolvedSkipP3,
			NotifyResolvedSkipFlap, NotifyResolvedSkipSibling, resolvedNotifyMarksLimit}
}

// ResolvedNotifyMarkers — since'ten bu yana ÇÖZÜLDÜ işaretleri (OpenHoldMarker
// biçimi: problem × kod × an).
func (s *Store) ResolvedNotifyMarkers(ctx context.Context, since time.Time) ([]OpenHoldMarker, error) {
	q, args := resolvedMarkersSQL(since)
	rows, err := s.conn.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OpenHoldMarker
	for rows.Next() {
		var m OpenHoldMarker
		if err := rows.Scan(&m.ProblemID, &m.Code, &m.At); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ── Replay (okuma anında) ────────────────────────────────────────────────

// NotifyReplayResolvedItem — bir kapanışın ÇÖZÜLDÜ kararı.
type NotifyReplayResolvedItem struct {
	ID         string `json:"id"`
	RuleID     string `json:"ruleId"`
	Family     string `json:"family"`
	Headline   string `json:"headline"`
	Priority   string `json:"priority"`
	ResolvedAt int64  `json:"resolvedAt"`
	Verdict    string `json:"verdict"` // send | p3 | flap | sibling_open
	By         string `json:"by,omitempty"`
	// NextLabel — send kararında: aynı imzanın bir sonraki GÖNDERİLMİŞ
	// açılışı bugün "GÜNCELLEME" alır; ÇÖZÜLDÜ gitseydi "YENİDEN BAŞLADI"
	// (≤ 24 sa) ya da "AÇILDI" (yeni konu) alırdı. "" = sonraki açılış yok.
	NextLabel string `json:"nextLabel,omitempty"`
}

// NotifyReplayResolved — "son N günde ÇÖZÜLDÜ kaç kez giderdi" cevabı.
type NotifyReplayResolved struct {
	Mode    string `json:"mode"`
	FlapMin int    `json:"flapMin"`
	// Resolved — pencerede açılıp karar anı pencere içinde kalan kapanışlar.
	Resolved   int            `json:"resolved"`
	WouldSend  int            `json:"wouldSend"`
	Skips      map[string]int `json:"skips"` // not_opened | p3 | flap | sibling_open
	ByPriority map[string]int `json:"byPriority"`
	ByFamily   map[string]int `json:"byFamily"`
	// Relabel — ÇÖZÜLDÜ gitseydi sonraki açılışın etiketi (bugün GÜNCELLEME).
	RelabelReopened int                        `json:"relabelReopened"` // → YENİDEN BAŞLADI
	RelabelOpened   int                        `json:"relabelOpened"`   // → AÇILDI (yeni konu)
	Items           []NotifyReplayResolvedItem `json:"items"`
}

const notifyResolvedItemsMax = 200

// FoldResolvedReplay — SAF: pencerede açılmış Problem'lerin kapanışlarına
// ÇÖZÜLDÜ kuralını oynatır. Karar anı (kapanış + flap) `to`'dan sonraysa
// sayılmaz (henüz karar yok). Yaklaşıklık: pencereden önce açılmış kardeş
// Problem görünmez (sibling_open eksik sayılabilir).
func FoldResolvedReplay(probs []Problem, sends map[string]ReplaySend, pol NotifyPolicy, prioCfg ProblemPriorityConfig, to time.Time) NotifyReplayResolved {
	pol = NormalizeNotifyPolicy(pol)
	out := NotifyReplayResolved{Mode: pol.ResolvedNotify, FlapMin: pol.ResolvedNotifyFlapMin,
		Skips: map[string]int{}, ByPriority: map[string]int{}, ByFamily: map[string]int{}}
	sorted := append([]Problem(nil), probs...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].StartedAt < sorted[j].StartedAt })
	var items []NotifyReplayResolvedItem
	for _, p := range sorted {
		s := sends[p.ID]
		facts := ResolvedSendFacts{OK: s.OK, P1: s.P1, P2: s.P2, P3: s.P3}
		d := ResolvedNotifyVerdict(ResolvedNotifyInput{Problem: p, Sends: facts, Others: sorted,
			FlapMin: pol.ResolvedNotifyFlapMin, Priority: prioCfg}, to)
		if d.Verdict == ResolvedNotifyNA || d.Verdict == ResolvedNotifyWait {
			continue
		}
		out.Resolved++
		if d.Verdict == ResolvedNotifyNotOpened {
			out.Skips[d.Verdict]++
			continue
		}
		std := StandardizeProblem(p, StdFacts{Now: time.Unix(0, *p.ResolvedAt)})
		it := NotifyReplayResolvedItem{ID: p.ID, RuleID: p.RuleID, Family: std.Family, Headline: std.Headline,
			Priority: d.Priority, ResolvedAt: *p.ResolvedAt, Verdict: d.Verdict, By: d.By}
		if d.Verdict != ResolvedNotifySend {
			out.Skips[d.Verdict]++
			items = append(items, it)
			continue
		}
		out.WouldSend++
		out.ByPriority[firstNonEmpty(d.Priority, "?")]++
		out.ByFamily[std.Family]++
		sig := RuleProblemVerdictSignature(p.RuleID, p.Service)
		for _, o := range sorted {
			if o.ID == p.ID || sig == "" || RuleProblemVerdictSignature(o.RuleID, o.Service) != sig ||
				o.StartedAt <= d.DueAt || sends[o.ID].OK <= 0 {
				continue
			}
			if time.Duration(o.StartedAt-*p.ResolvedAt) <= notifyOpenHoldReopenWindow {
				it.NextLabel = "YENİDEN BAŞLADI"
				out.RelabelReopened++
			} else {
				it.NextLabel = "AÇILDI"
				out.RelabelOpened++
			}
			break
		}
		items = append(items, it)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].ResolvedAt > items[j].ResolvedAt })
	if len(items) > notifyResolvedItemsMax {
		items = items[:notifyResolvedItemsMax]
	}
	if items == nil {
		items = []NotifyReplayResolvedItem{}
	}
	out.Items = items
	return out
}
