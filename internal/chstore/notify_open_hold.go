package chstore

// notify_open_hold.go — açılış bekletmesi (open hold): bir Problem'in İLK
// "açıldı" bildirimi açılıştan sonra kısa bir süre (openHoldSec, varsayılan
// 90 sn) bekletilir; Problem bu süre içinde kapanırsa bildirim hiç gitmez.
//
// Kip notify_policy.openHold (off | shadow | enforce), varsayılan shadow:
//
//	off     ölçülmez, hiçbir şey değişmez
//	shadow  GÖNDERİM DEĞİŞMEZ; "bekletme düşürürdü" sayısı replay ucunda okuma
//	        anında hesaplanır (FoldNotifyReplay → OpenHold; yazım yok)
//	enforce açılış bildirimi bekletilir (internal/notify/open_hold.go); bekleyen
//	        küme notification_log'daki kalıcı işaretlerden (channel_kind='policy',
//	        error = open_hold:held / released / dropped) türetilir — süreç
//	        belleğinde değil; yeniden başlatma / lider değişimi bildirimi
//	        kaybetmez.
//
// Kural (SAF, OpenHoldVerdict, tablo testli):
//
//	holdSec == 0, P1, açılış olmayan mesaj (güncelleme / yükselme / yeniden
//	başlama), notify-only Problem (incident:*, exception bildirimi)  → uygulanmaz
//	kapanış < ilk görülme + holdSec                                   → düşür
//	şimdi   < ilk görülme + holdSec                                   → beklet
//	aksi (bekletme bitti, Problem hâlâ açık)                          → bırak
//
// "İlk görülme" = bildirimcinin açılışı ilk gördüğü an (StartedAt DEĞİL).

import (
	"context"
	"sort"
	"strings"
	"time"
)

// Açılış bekletmesi sınırları.
const (
	NotifyOpenHoldSecDefault = 90
	NotifyOpenHoldSecMax     = 600
)

// Kalıcı işaret kodları — notification_log.error (channel_kind='policy',
// related_kind='policy', related_id = problem kimliği).
const (
	NotifyOpenHoldHeld     = "open_hold:held"
	NotifyOpenHoldReleased = "open_hold:released"
	NotifyOpenHoldDropped  = "open_hold:dropped"
)

// OpenHoldVerdict sonuçları.
const (
	OpenHoldNone    = ""        // kural uygulanmaz — bugünkü gibi gönder
	OpenHoldWait    = "hold"    // bekletme sürüyor
	OpenHoldRelease = "release" // bekletme bitti, Problem açık — gönder
	OpenHoldDrop    = "drop"    // bekletme içinde kapandı — gönderme
)

// OpenHoldInput — kararın girdisi.
//
// Bekletmenin referansı Problem'in StartedAt'i DEĞİL, bildirimcinin açılışı
// İLK gördüğü an (Alertmanager group_wait): dedektörler StartedAt'i geriye
// tarihler (sürdürme / terfi), StartedAt'e bağlı bir bekletme çoğu zaman
// başlamadan biter.
type OpenHoldInput struct {
	RuleID   string
	Kind     string
	Priority string // bildirim anındaki (kaynak) öncelik — withPriority
	// Opened — bu mesaj Problem'in İLK açılış bildirimi (güncelleme,
	// yükselme ya da yeniden başlama değil).
	Opened bool
	// SeenAt — bildirimcinin açılışı ilk gördüğü an (enforce: kalıcı "held"
	// işareti; replay: açılışın gerçek gönderim anı). 0 ya da gelecekte → now.
	SeenAt     int64
	ResolvedAt int64 // 0 = açık
	HoldSec    int
}

// OpenHoldNotifyOnly — SAF: problems tablosuna yazılmayan, yalnız bildirim
// olan Problem (incident:* ve exception grubu / P1 anonsu). Bekletme bunlara
// uygulanmaz: bekleyen küme problems tablosundan yeniden okunur, bunlar orada
// yoktur.
func OpenHoldNotifyOnly(ruleID, kind string) bool {
	return kind == NotifyKindIncident || strings.HasPrefix(ruleID, "incident:") ||
		strings.HasPrefix(ruleID, ExceptionGroupRulePrefix)
}

// OpenHoldVerdict — SAF: açılış bekletmesinin kararı. Bitiş = SeenAt +
// holdSec; kapanış bitişten önceyse düşür, bitiş gelmediyse beklet, aksi
// bırak. (Bırakma anında Problem kapanmışsa düşürmek çağıranın işi —
// notify openHoldSettle; replay bitiş anındaki durumu sayar.)
func OpenHoldVerdict(in OpenHoldInput, now time.Time) string {
	if in.HoldSec <= 0 || !in.Opened || in.Priority == "P1" || OpenHoldNotifyOnly(in.RuleID, in.Kind) {
		return OpenHoldNone
	}
	nowNs := now.UnixNano()
	seen := in.SeenAt
	if seen <= 0 || seen > nowNs {
		seen = nowNs
	}
	end := seen + int64(in.HoldSec)*int64(time.Second)
	if in.ResolvedAt > 0 && in.ResolvedAt < end {
		return OpenHoldDrop
	}
	if nowNs < end {
		return OpenHoldWait
	}
	return OpenHoldRelease
}

// OpenHoldMarker — notification_log'daki bir işaret (problem × kod; en erken an).
type OpenHoldMarker struct {
	ProblemID string
	Code      string
	At        int64 // unix ns
}

// OpenHoldPending — bırakılmayı / düşürülmeyi bekleyen açılış.
type OpenHoldPending struct {
	ProblemID string
	HeldAt    int64
}

// OpenHoldPendingOf — SAF: en son sonlandırıcı işaretten ("released" /
// "dropped") SONRA "held" işareti olan Problem'ler; HeldAt = o sonlandırıcıdan
// sonraki en erken "held". Aynı kimlikle yeniden açılan Problem'in (sabit
// kimlikli küme satırı) yeni bekletmesi böylece kaybolmaz; bedeli: başka bir
// pod'un sonlanmış bölüme geç yazdığı "held" bir YİNELENEN gönderim üretebilir
// (kayıptan iyi). En eskiden yeniye.
func OpenHoldPendingOf(rows []OpenHoldMarker) []OpenHoldPending {
	done := map[string]int64{}
	for _, r := range rows {
		if r.ProblemID != "" && (r.Code == NotifyOpenHoldReleased || r.Code == NotifyOpenHoldDropped) && r.At > done[r.ProblemID] {
			done[r.ProblemID] = r.At
		}
	}
	held := map[string]int64{}
	for _, r := range rows {
		if r.ProblemID == "" || r.Code != NotifyOpenHoldHeld || r.At <= done[r.ProblemID] {
			continue
		}
		if at, ok := held[r.ProblemID]; !ok || r.At < at {
			held[r.ProblemID] = r.At
		}
	}
	out := make([]OpenHoldPending, 0, len(held))
	for id, at := range held {
		out = append(out, OpenHoldPending{ProblemID: id, HeldAt: at})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].HeldAt != out[j].HeldAt {
			return out[i].HeldAt < out[j].HeldAt
		}
		return out[i].ProblemID < out[j].ProblemID
	})
	return out
}

// openHoldMarkersLimit — 48 sa'lik işaret tavanı; en YENİLER tutulur (yeni
// bekletme asla kesilmez).
const openHoldMarkersLimit = 100000

// openHoldMarkersSQL — SAF: pencere içindeki bekletme işaretleri (ham
// satırlar; problem başına birkaç satır, tavanlı).
func openHoldMarkersSQL(since time.Time) (string, []any) {
	return `
		SELECT related_id, error, toUnixTimestamp64Nano(sent_at) AS at
		FROM notification_log
		WHERE sent_at >= toDateTime64(?, 9, 'UTC')
		  AND channel_kind = 'policy' AND related_kind = 'policy'
		  AND error IN (?, ?, ?)
		ORDER BY sent_at DESC
		LIMIT ?
		SETTINGS max_execution_time = 10`,
		[]any{chDateTime64Arg(since), NotifyOpenHoldHeld, NotifyOpenHoldReleased, NotifyOpenHoldDropped, openHoldMarkersLimit}
}

// OpenHoldMarkers — since'ten bu yana bekletme işaretleri.
func (s *Store) OpenHoldMarkers(ctx context.Context, since time.Time) ([]OpenHoldMarker, error) {
	q, args := openHoldMarkersSQL(since)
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
