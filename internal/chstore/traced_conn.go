package chstore

import (
	"context"
	"errors"
	"strings"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/cilcenk/coremetry/internal/selfobs"
)

// tracedConn wraps a driver.Conn with OTel child spans (v0.6.42).
// Used when selfobs is enabled — the request-level span (from
// otelhttp on the api mux) becomes the parent of every CH query
// span the handler issues, giving the operator a flame-graph view
// of "where the time goes" in /trace/{id} for any inbound API
// request to Coremetry itself.
//
// Design choices:
//
//   - Embeds driver.Conn so methods we don't override (Stats,
//     ServerVersion, etc.) are promoted unchanged — keeps the
//     surface forwards-compatible with future driver versions.
//
//   - Span name is the SQL operation verb only ("clickhouse.query",
//     "clickhouse.exec", "clickhouse.batch", "clickhouse.queryrow")
//     so trace aggregation groups them sensibly. The `db.statement`
//     attribute carries the SQL (truncated to 1KB to stay under
//     the OTel attribute-size limit and avoid blowing trace payload
//     sizes on bulk INSERTs).
//
//   - Errors are recorded on the span AND wrapped through; the
//     handler still gets the same error it would have without
//     tracing — instrumentation is purely additive.
//
//   - When selfobs is disabled (noop tracer), each Start call
//     allocates a noop span which is essentially free; we don't
//     branch on whether selfobs is enabled at the per-call level. The hot
//     path overhead is one map-free no-op span allocation +
//     attribute slice — well under 1µs at the rates we run.
//
// pool — hangi bağlantı havuzundan geçtiği ("main" | "ingest" | "read").
// v0.9.521: span'e etiket olarak basılıyor.
//
// NEDEN: v0.9.496-508 okumaları RoundRobin bir havuza taşıdı ama "ne kadarı
// gerçekten oraya gitti" sorusu ölçülemiyordu. 2026-08-01 akşamı prod'da
// CPU dengesizliğinin sebebi üç ayrı hipotezle dolaylı olarak arandı
// (gecikmiş replika, dengesiz veri, dış istemci — üçü de veriyle öldü) ve
// asıl soru cevapsız kaldı: okumalar hangi havuzda? Bu etiket o soruyu
// tek sorguyla cevaplıyor ve bundan sonra da cevaplayacak.
type tracedConn struct {
	driver.Conn
	pool string
}

// dbSystem is the OTel semconv 'db.system' value for ClickHouse.
// Hard-coded since chstore is single-backend.
const dbSystem = "clickhouse"

func newTracedConn(c driver.Conn, pool string) driver.Conn {
	return &tracedConn{Conn: c, pool: pool}
}

// Havuz adları — span etiketi olarak sabit kalmalı; değişirse geçmiş
// sorgular kırılır.
const (
	poolMain   = "main"   // ConnOpenInOrder — state okuma/yazma + DDL
	poolIngest = "ingest" // ConnOpenRoundRobin — yüksek hacimli telemetri INSERT
	poolRead   = "read"   // ConnOpenRoundRobin — telemetri SELECT
)

// truncStmt caps db.statement to keep span payload bounded. The
// alternative — recording the full SQL for a 10K-batch INSERT —
// turns every span into a multi-MB payload and overwhelms the
// collector. 1024 bytes captures the SHAPE of the query
// (operation + table + first WHERE clause) which is what an
// operator needs to grep across traces.
const maxStmtBytes = 1024

// truncStmt — v0.9.1115 (operator-reported, prod): bayt kesimi çok
// baytlı karakterin ortasına denk gelince db.statement GEÇERSİZ UTF-8
// taşıyor ve protobuf marshal TÜM trace batch'ini düşürüyordu
// ("traces export: … string field contains invalid UTF-8" —
// v0.9.586'nın koruduğu hata-mesajı yolunun kardeşi; SQL'e gömülen
// filo verisi/Türkçe desenler 1024. baytın üstünde kesilince
// tetikleniyor). Kesimden sarkan baytlar atılır; kaynak zaten
// bozuksa SafeAttr temizler (geçerli string'de bedava).
func truncStmt(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > maxStmtBytes {
		s = strings.ToValidUTF8(s[:maxStmtBytes], "") + "…"
	}
	return selfobs.SafeAttr(s)
}

// chErrorIsBenignCancel reports whether a ClickHouse call error is a
// client-side cancellation that should NOT mark the span as a failure
// (v0.7.12). context.Canceled means the inbound API request was cancelled by
// the caller — the browser navigated away, or React Query superseded an
// in-flight poll — so the handler's request context died and any CH query it
// then issues returns instantly (these are the 0ms "context canceled" error
// spans the operator saw on coremetry-api). Per OTel CLIENT-span convention a
// caller-cancelled op is not a server error; flagging it floods the self-obs
// trace view + error_rate with noise. context.DeadlineExceeded (a real
// server-side timeout / slow query) is deliberately NOT benign — it stays an
// error so genuine slowness still surfaces.
func chErrorIsBenignCancel(err error) bool {
	return errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded)
}

// recordCHError sets span status from a ClickHouse call error: benign
// client-cancellations get a queryable attribute but no error status; every
// real error (incl. context.DeadlineExceeded) is recorded as codes.Error.
func recordCHError(span trace.Span, err error) {
	if err == nil {
		return
	}
	if chErrorIsBenignCancel(err) {
		span.SetAttributes(attribute.Bool("clickhouse.canceled", true))
		return
	}
	// v0.9.586 (operator-reported, prod) — hata mesajı UTF-8 GEÇERLİ
	// hale getirilir.
	//
	// ClickHouse hata mesajları kusurlu veriyi AYNEN ALINTILAR
	// ("Cannot convert string '<bayt>' …") ve o veri filodan gelir.
	// Tek bir bozuk bayt span durumuna girince protobuf marshaling
	// patlıyor ve TÜM BATCH düşüyordu:
	//
	//   traces export: rpc error: code = Internal desc = grpc: error
	//   while marshaling: string field contains invalid UTF-8
	//
	// Sonuç sessiz ve toplu: o tur hiçbir self-telemetri span'i
	// gitmiyor. Yani filodaki tek bir bozuk attribute, bizim kendi
	// gözlemlenebilirliğimizi köreltiyordu.
	//
	// RecordError da sarmalanır: o da mesajı bir olay attribute'una
	// yazıyor ve aynı yoldan patlar.
	span.RecordError(errors.New(selfobs.SafeAttr(err.Error())))
	span.SetStatus(codes.Error, selfobs.SafeAttr(err.Error()))
}

// spanAttrs — her CH span'ının ortak öznitelikleri. `coremetry.query_tag`,
// query_log'daki log_comment'in aynısı (query_tag.go): "worker:topology",
// "route:GET /api/traces" gibi SABİT iş / uç adı. Hata span'ından hangi arka
// plan işinin düştüğü eskiden okunamıyordu (db.statement yalnız sorguyu
// söyler, onu kimin koşturduğunu değil). Etiketsiz çağrıda öznitelik yok.
func (t *tracedConn) spanAttrs(ctx context.Context, q string) []attribute.KeyValue {
	out := make([]attribute.KeyValue, 0, 5)
	out = append(out,
		attribute.String("db.system", dbSystem),
		attribute.String("db.statement", truncStmt(q)),
		attribute.String("coremetry.ch_pool", t.pool))
	if tag := QueryTag(ctx); tag != "" {
		out = append(out, attribute.String("coremetry.query_tag", tag))
	}
	return out
}

func (t *tracedConn) Query(ctx context.Context, q string, args ...any) (driver.Rows, error) {
	ctx = applyQueryTag(ctx)                  // v0.10.254 — log_comment etiketi
	ctx, q, lwCancel := longWaitQuery(ctx, q) // v0.10.2466 — "daha uzun bekle" (long_wait.go); bayraksız no-op
	ctx, span := selfobs.Tracer().Start(ctx, "clickhouse.query")
	span.SetAttributes(t.spanAttrs(ctx, q)...)
	defer span.End()
	rows, err := t.Conn.Query(ctx, q, args...)
	recordCHError(span, err)
	if lwCancel == nil {
		return rows, err
	}
	if err != nil {
		lwCancel()
		return rows, err
	}
	return &cancelRows{Rows: rows, cancel: lwCancel}, nil
}

func (t *tracedConn) QueryRow(ctx context.Context, q string, args ...any) driver.Row {
	ctx = applyQueryTag(ctx)                  // v0.10.254 — log_comment etiketi
	ctx, q, lwCancel := longWaitQuery(ctx, q) // v0.10.2466 — long_wait.go
	ctx, span := selfobs.Tracer().Start(ctx, "clickhouse.queryrow")
	span.SetAttributes(t.spanAttrs(ctx, q)...)
	// QueryRow returns a Row; the Scan() happens later. We end the
	// span immediately because the Row's lazy Scan can be invoked
	// outside our reach. The span captures the dispatch, not the
	// row fetch. Acceptable trade-off for QueryRow's typical
	// "1-row lookup" use.
	defer span.End()
	if lwCancel == nil {
		return t.Conn.QueryRow(ctx, q, args...)
	}
	return &cancelRow{Row: t.Conn.QueryRow(ctx, q, args...), cancel: lwCancel}
}

func (t *tracedConn) Exec(ctx context.Context, q string, args ...any) error {
	ctx = applyQueryTag(ctx) // v0.10.254 — log_comment etiketi
	ctx, span := selfobs.Tracer().Start(ctx, "clickhouse.exec")
	span.SetAttributes(t.spanAttrs(ctx, q)...)
	defer span.End()
	err := t.Conn.Exec(ctx, q, args...)
	recordCHError(span, err)
	return err
}

func (t *tracedConn) PrepareBatch(ctx context.Context, q string, opts ...driver.PrepareBatchOption) (driver.Batch, error) {
	ctx = applyQueryTag(ctx) // v0.10.254 — log_comment etiketi
	ctx, span := selfobs.Tracer().Start(ctx, "clickhouse.batch")
	span.SetAttributes(t.spanAttrs(ctx, q)...)
	defer span.End()
	b, err := t.Conn.PrepareBatch(ctx, q, opts...)
	recordCHError(span, err)
	return b, err
}

func (t *tracedConn) AsyncInsert(ctx context.Context, q string, wait bool, args ...any) error {
	ctx = applyQueryTag(ctx) // v0.10.254 — log_comment etiketi
	ctx, span := selfobs.Tracer().Start(ctx, "clickhouse.async_insert")
	span.SetAttributes(append(t.spanAttrs(ctx, q), attribute.Bool("clickhouse.async_wait", wait))...)
	defer span.End()
	err := t.Conn.AsyncInsert(ctx, q, wait, args...) //nolint:staticcheck // v0.10.638: WithAsync geçişi ingest async_insert sözleşmesine dokunur — ayrı dilim
	recordCHError(span, err)
	return err
}
