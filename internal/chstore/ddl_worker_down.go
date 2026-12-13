package chstore

import (
	"errors"
	"regexp"
	"strings"

	"github.com/ClickHouse/clickhouse-go/v2"
)

// ddl_worker_down.go — v0.10.2631 (operator-reported, test ortamı).
//
// Belirti: "Purge telemetry data" 72 tablonun 72'sinde, retention kaydı ve
// açılıştaki CREATE DATABASE de aynı devasa mesajla düştü:
//
//	code: 722, message: Waited job failed: Code: 696. DB::Exception: Load job
//	'startup ddl worker' -> Code: 695. DB::Exception: Load job 'load table
//	<db>.<tablo>' failed: Code: 33. … Too many marks in file …: Cannot attach
//	table … from query ATTACH TABLE … (bütün sütun tanımı)
//
// Kök neden ClickHouse tarafında: bağlanılan node açılışta BİR tabloyu (başka
// bir uygulamanın tablosu da olabilir) yükleyemeyince dağıtık DDL işçisi hiç
// başlamaz ve o node'a gelen HER `ON CLUSTER` sorgusu kod 722
// (ASYNC_LOAD_WAIT_FAILED) ile döner. Sunucu düzelip yeniden başlayana kadar
// yeniden denemek sonucu değiştirmez.
//
// Bu dosya yalnız TANIR ve KISALTIR (saf işlevler): çağıranlar aynı nedeni
// tablo başına yinelemek yerine tek, okunur bir cümleyle bildirir. Hiçbir
// hata yutulmaz; davranış (neyin denenip neyin denenmediği) çağıranda kalır.

// chCodeAsyncLoadWaitFailed — ClickHouse ErrorCodes: ASYNC_LOAD_WAIT_FAILED.
const chCodeAsyncLoadWaitFailed = 722

// ddlWorkerDown — hata "bu node'un açılış DDL işçisi başlamadı" mı.
//
// İki koşul BİRLİKTE aranır (isDistributedDDLQueued emsali): kod 722 başka bir
// bekleyen açılış işini de anlatabilir; DDL işçisi adı mesajda geçmeli.
func ddlWorkerDown(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	if !strings.Contains(strings.ToLower(msg), "startup ddl worker") {
		return false
	}
	var ex *clickhouse.Exception
	if errors.As(err, &ex) && ex.Code == chCodeAsyncLoadWaitFailed {
		return true
	}
	low := strings.ToLower(msg)
	return strings.Contains(low, "code: 722")
}

var (
	// "Load job 'load table db.tbl' failed: <neden>" — yüklenemeyen tablo.
	chLoadTableRe = regexp.MustCompile(`Load job 'load table ([^']+)' failed:\s*`)
	// ClickHouse'un mesaja eklediği sürüm kuyruğu.
	chVersionTailRe = regexp.MustCompile(`\s*\(version [0-9][^)]*\(official build\)\)\.?`)
)

// chErrorMaxRunes — kısaltılmış bir ClickHouse mesajının üst sınırı.
const chErrorMaxRunes = 400

// shortCHError — bir ClickHouse hata metnini ekrana ve denetim kaydına sığacak
// hâle getirir: `ATTACH TABLE` sorgusunun sütun dökümü (binlerce karakter) ve
// yığın izi atılır, sürüm kuyruğu silinir, sonuç chErrorMaxRunes ile sınırlanır.
// Anlam taşıyan baş kısım (kodlar, iş adı, dosya yolu) aynen kalır.
func shortCHError(msg string) string {
	for _, cut := range []string{" from query ATTACH TABLE", ": Cannot attach table", "Stack trace:", "\n"} {
		if i := strings.Index(msg, cut); i > 0 {
			msg = msg[:i]
		}
	}
	msg = strings.TrimSpace(chVersionTailRe.ReplaceAllString(msg, ""))
	if r := []rune(msg); len(r) > chErrorMaxRunes {
		msg = strings.TrimSpace(string(r[:chErrorMaxRunes])) + "…"
	}
	return msg
}

// ddlWorkerDownReason — ddlWorkerDown(err) doğruyken operatöre gösterilecek tek
// cümle: hangi tablo yüklenemedi ve ClickHouse ne dedi. Tablo adı mesajdan
// çıkarılamazsa kısaltılmış mesaj aynen eklenir.
func ddlWorkerDownReason(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	const lead = "this ClickHouse node cannot run ON CLUSTER DDL: its startup DDL worker did not start"
	loc := chLoadTableRe.FindStringSubmatchIndex(msg)
	if loc == nil {
		return lead + " (" + shortCHError(msg) + "). Fix the node and restart ClickHouse; retrying will not help."
	}
	table := msg[loc[2]:loc[3]]
	cause := shortCHError(msg[loc[1]:])
	return lead + " because table " + table + " failed to load (" + cause +
		"). Fix or detach that table's broken part on the node and restart ClickHouse; retrying will not help."
}
