package chstore

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/proto"
)

// topology_mem_retry.go — 5 dakikalık öz-birleştirmelerin (servis kenarı,
// operasyon kenarı, çağıranlar) 241 kurtarması.
//
// Neden grace_hash tek başına yetmiyor: spill yalnız join'in hash tablosunu
// diske döker. GLOBAL JOIN'in sağ tarafı (kovanın TÜM span'leri, bütün
// shard'lardan) her shard'a bellekte tutulan geçici tablo olarak gider ve
// aynı sorgu tavanına yazılır; o kısım bölünmez.
//
// Parçalama ekseni trace_id DEĞİL, ÜST servis: üç hedefin de ORDER BY'ında
// üst servis var (parent_service / caller_service), yani her RMT satır
// anahtarı tam olarak TEK parçada üretilir. trace_id ile bölünse aynı kenar
// her parçada yarım toplamla yeniden yazılır ve FINAL yalnız sonuncuyu
// tutardı.

// topoWriteBudget — kapanmış kovanın tek yazım ifadesine tanınan süre. Son
// tarihsiz ctx'te sürücü 30 sn'de keser; sunucunun izni 60–180 sn olduğundan
// yoğun saatte ifade boşa koşar ve o 5 dakika haritada eksik kalırdı.
const topoWriteBudget = 2 * time.Minute

// topoExec — kapanmış kova topoWriteBudget alır. Canlı kova 30 sn'de kalır:
// bir dakika sonra zaten yeniden yazılır, uzatmak yükü üst üste bindirir.
func (s *Store) topoExec(ctx context.Context, bucketEnd time.Time, sql string, args ...any) error {
	if !bucketEnd.After(time.Now()) {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, topoWriteBudget)
		defer cancel()
	}
	return s.conn.Exec(ctx, sql, args...)
}

// topoRetryParts — 241 sonrası ikinci denemenin parça sayısı (sırayla).
const topoRetryParts = 4

// topoRetryBudget — dört parçanın TOPLAM süresi; 5 dakikalık turun altında.
// Son tarih ayrıca şart: ctx'te son tarih yokken sürücü Exec'i 30 sn'lik
// ReadTimeout'ta keser ve diske dökülen parça hiç bitemezdi.
const topoRetryBudget = 4 * time.Minute

// topoPartCond — SAF: sağ (üst span) tarafına eklenen parça koşulu; parts<=1
// → boş (ilk deneme, metin bugünküyle aynı).
func topoPartCond(part, parts int) string {
	if parts <= 1 {
		return ""
	}
	return fmt.Sprintf(" AND cityHash64(service_name) %% %d = %d", parts, part)
}

// isMemoryLimitErr — yalnız ClickHouse 241. Zaman aşımı ve bağlantı hatası
// BİLEREK dışarıda: onları parçalayıp yinelemek zorlanan sunucuya yük bindirir.
func isMemoryLimitErr(err error) bool {
	if err == nil {
		return false
	}
	var ex *proto.Exception
	if errors.As(err, &ex) {
		return ex.Code == 241
	}
	return strings.Contains(strings.ToLower(err.Error()), "code: 241")
}

// execTopoJoin — kovayı tek parça yazar; 241 alırsa ve kova KAPANMIŞSA
// topoRetryParts parçada bir kez daha dener. Süren kova yinelenmez: canlı
// tur onu bir dakika sonra zaten yeniden yazar. Sağlıklı yolda fazladan
// sorgu yok. Parça hatası diğer parçaları durdurmaz (anahtarlar ayrık),
// ilk hata döner.
func (s *Store) execTopoJoin(ctx context.Context, bucketEnd time.Time, sql func(partCond string) string, args ...any) error {
	err := s.topoExec(ctx, bucketEnd, sql(topoPartCond(0, 1)), args...)
	if !isMemoryLimitErr(err) || bucketEnd.After(time.Now()) {
		return err
	}
	log.Printf("[topology-agg] kova sonu %s: bellek tavanı (241), %d parçada yeniden deneniyor",
		bucketEnd.UTC().Format(time.RFC3339), topoRetryParts)
	rctx, cancel := context.WithTimeout(ctx, topoRetryBudget)
	defer cancel()
	var first error
	for i := range topoRetryParts {
		if perr := s.conn.Exec(rctx, sql(topoPartCond(i, topoRetryParts)), args...); perr != nil && first == nil {
			first = fmt.Errorf("parça %d/%d: %w", i+1, topoRetryParts, perr)
		}
	}
	return first
}
