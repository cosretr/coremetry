package chstore

// notify_team_mail.go — ekip mailinin tekrar kuralı: "bu kimliğe hiç gitti mi"
// değil, "BU açılışa gitti mi".
//
//	aynı açılış                                    → tek mail
//	kapanıp yeniden açılma, kapanıştan ≥ 30 dk     → yeni mail
//	kapanıp yeniden açılma, kapanıştan < 30 dk     → bekler; kapanış + 30 dk
//	                                                 geldiğinde hâlâ açıksa bir kez gider
//
// Neden yalnız StartedAt değil: satır açıkken hiçbir ailede değişmez ama AÇILIRKEN
// geriye tarihlenebilir (ML, terfi, küme, yavaşlama, ölümcül/paylaşılan exception).
// Yeniden açılan satır öncekinin üzerine yazdığından eski kapanış anı da
// problems'ten okunamaz. Kapanış bu yüzden notification_log'a işaret olarak iner
// (channel_kind='policy'; şema değişmez, 90 gün TTL).

import (
	"context"
	"log"
	"time"
)

// TeamMailReopenQuiet — önceki kapanıştan sonra yeniden açılışın ayrı mail
// açmadığı süre.
const TeamMailReopenQuiet = 30 * time.Minute

// teamMailStartSlack — StartedAt'in "son mailden sonra" sayılması için gereken
// fark: dış kaynağın ya da başka bir pod'un saati biraz ileride olabilir.
const teamMailStartSlack = time.Minute

// Kalıcı işaret kodları — notification_log.error (channel_kind='policy',
// related_kind='policy', related_id = problem kimliği). Gönderim değildir.
const (
	TeamMailClosed  = "team_mail:closed"  // Problem kapandı
	TeamMailHeld    = "team_mail:held"    // yeniden açılış beklemede
	TeamMailDropped = "team_mail:dropped" // bekleyen açılış gönderilmeyecek (susturuldu, üstlenildi, kapandı, alıcı yok)
)

// TeamMailFacts — bir Problem kimliğinin ekip maili geçmişi (unix ns, 0 = yok).
type TeamMailFacts struct {
	ProblemID string
	SentAt    int64 // son başarılı ekip maili
	FailedAt  int64 // son başarısız deneme
	ClosedAt  int64 // son kapanış işareti
	HeldAt    int64
	DroppedAt int64
}

// TeamMailFacts.Verdict sonuçları.
const (
	TeamMailSend = "send"
	TeamMailSent = "sent" // bu açılışın maili gitmiş
	TeamMailHold = "hold" // yeniden açılış, 30 dk dolmadı
)

// Verdict — SAF: açık Problem'in ekip maili kararı. reopened: daha önce mail
// gitmiş, bu yeni bir açılış.
//
// Kapanış işareti yoksa (sürüm geçişinden önce kapanmış ya da işaret yazılamamış)
// yeni açılış StartedAt'ten anlaşılır ve kapanış anı bilinmediğinden beklenmez.
func (f TeamMailFacts) Verdict(startedAt int64, now time.Time) (verdict string, reopened bool) {
	if f.SentAt <= 0 {
		return TeamMailSend, false
	}
	if f.ClosedAt <= f.SentAt && startedAt <= f.SentAt+int64(teamMailStartSlack) {
		return TeamMailSent, false
	}
	if f.ClosedAt > 0 && now.Before(f.DueAt()) {
		return TeamMailHold, true
	}
	return TeamMailSend, true
}

// DueAt — bekleyen açılışın gidebileceği en erken an.
func (f TeamMailFacts) DueAt() time.Time {
	return time.Unix(0, f.ClosedAt).Add(TeamMailReopenQuiet)
}

// Pending — SAF: bekleyen açılış var mı. Beklemeden sonra gitmiş, düşürülmüş ya da
// yeniden kapanmışsa yoktur (sonraki açılış kendi işaretini yazar).
func (f TeamMailFacts) Pending() bool {
	return f.HeldAt > max(f.SentAt, f.ClosedAt, f.DroppedAt)
}

// teamMailCols — iki okumanın ortak toplamları.
const teamMailCols = `
		       toUnixTimestamp64Nano(maxIf(sent_at, ok = 1 AND channel_name = ?)) AS mail_sent,
		       toUnixTimestamp64Nano(maxIf(sent_at, ok = 0 AND channel_name = ?)) AS mail_failed,
		       toUnixTimestamp64Nano(maxIf(sent_at, channel_kind = 'policy' AND error = ?)) AS closed,
		       toUnixTimestamp64Nano(maxIf(sent_at, channel_kind = 'policy' AND error = ?)) AS held,
		       toUnixTimestamp64Nano(maxIf(sent_at, channel_kind = 'policy' AND error = ?)) AS dropped`

func teamMailColArgs(channel string) []any {
	return []any{channel, channel, TeamMailClosed, TeamMailHeld, TeamMailDropped}
}

// teamMailFactsSQL — SAF: tek kimliğin geçmişi.
func teamMailFactsSQL(relatedKinds []string, id, channel string) (string, []any) {
	return `
		SELECT related_id,` + teamMailCols + `
		FROM notification_log
		WHERE sent_at >= now() - INTERVAL 90 DAY
		  AND related_id = ? AND related_kind IN (?)
		GROUP BY related_id
		LIMIT 1
		SETTINGS max_execution_time = 10`,
		append(teamMailColArgs(channel), id, append([]string{NotifyShadowRelatedKind}, relatedKinds...))
}

// teamMailPendingLimit — bir turda okunan bekleyen açılış tavanı (en eskiler önce).
const teamMailPendingLimit = 500

// teamMailPendingSQL — SAF: bekleyen açılışlar.
func teamMailPendingSQL(since time.Time, channel string) (string, []any) {
	return `
		SELECT related_id,` + teamMailCols + `
		FROM notification_log
		WHERE sent_at >= toDateTime64(?, 9, 'UTC')
		  AND related_id != ''
		  AND (channel_name = ? OR (channel_kind = 'policy' AND error IN (?, ?, ?)))
		GROUP BY related_id
		HAVING held > greatest(mail_sent, closed, dropped)
		ORDER BY held
		LIMIT ?
		SETTINGS max_execution_time = 10`,
		append(teamMailColArgs(channel), chDateTime64Arg(since), channel, TeamMailClosed, TeamMailHeld, TeamMailDropped, teamMailPendingLimit)
}

// TeamMailFactsFor — kimliğin 90 günlük ekip maili geçmişi; satır yoksa sıfır değer.
func (s *Store) TeamMailFactsFor(ctx context.Context, relatedKinds []string, id, channel string) (TeamMailFacts, error) {
	q, args := teamMailFactsSQL(relatedKinds, id, channel)
	out, err := s.scanTeamMail(ctx, q, args)
	if err != nil || len(out) == 0 {
		return TeamMailFacts{ProblemID: id}, err
	}
	return out[0], nil
}

// TeamMailPending — since'ten bu yana beklemeye alınmış ve sonlanmamış açılışlar.
func (s *Store) TeamMailPending(ctx context.Context, since time.Time, channel string) ([]TeamMailFacts, error) {
	q, args := teamMailPendingSQL(since, channel)
	return s.scanTeamMail(ctx, q, args)
}

func (s *Store) scanTeamMail(ctx context.Context, q string, args []any) ([]TeamMailFacts, error) {
	rows, err := s.conn.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TeamMailFacts
	for rows.Next() {
		var f TeamMailFacts
		if err := rows.Scan(&f.ProblemID, &f.SentAt, &f.FailedAt, &f.ClosedAt, &f.HeldAt, &f.DroppedAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// TeamMailMarker — SAF: işaret satırı.
func TeamMailMarker(problemID, code, note string) NotificationLog {
	return NotificationLog{ChannelKind: NotifyShadowChannelKind, ChannelName: "team_mail", BodyPreview: note,
		RelatedKind: NotifyShadowRelatedKind, RelatedID: problemID, Error: code}
}

// needsCloseMark — SAF: bu yazım Problem'i KAPATAN yazım mı ve kimliği yeniden
// açılabilir mi. Kapalı satırın sonraki yazımları (atama, AI özeti) işaret
// yazmaz; her açılışta rastgele üretilen kimlik (yalnız onaltılık) bir daha gelmez.
func needsCloseMark(p Problem) bool {
	return p.justClosed && p.Status == "resolved" && !randomProblemID(p.ID)
}

// randomProblemID — SAF: evaluator / anomaly / monitor newID() biçimi (16 ya da 24
// onaltılık hane).
func randomProblemID(id string) bool {
	if len(id) != 16 && len(id) != 24 {
		return false
	}
	for _, c := range id {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// markTeamMailClosed — kapanış işareti. Hata kapanışı durdurmaz: yeni açılış o
// zaman StartedAt'ten anlaşılır (Verdict). async_insert kullanılmaz: en az 500 ms
// bekletirdi ve dedektör tiki kapanışları sırayla yazar; problems satırının kendi
// yazımı da böyledir.
func (s *Store) markTeamMailClosed(ctx context.Context, id string) {
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	var err error
	for range 2 {
		if err = s.insertNotificationLog(wctx, TeamMailMarker(id, TeamMailClosed, "")); err == nil {
			return
		}
	}
	log.Printf("[notify] kapanış işareti yazılamadı %s: %v", id, err)
}
