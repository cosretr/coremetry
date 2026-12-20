package logstore

// log_exception_groups_es.go — v0.10.2666: LogExceptionGroups'un ES
// uygulaması, ES|QL (`POST /_query?format=json`) ile.
//
// Neden ES|QL, neden _search terms agg DEĞİL: işaret alanı (`throwable`)
// çoğu belgede 256 karakterden uzun metin — `.keyword` alt alanı boş kalır,
// terms agg gruplayamaz. ES|QL metnin başını EVAL ile kesip gruplar
// (operatör ölçümü: 1 sa, 8,7 M belge, 3,2 sn — filo geneli; burada kapsam
// zorunlu, çok daha dar).
//
// Kapsam (zaman, servis, takım, env) sorgu metnine YAZILMAZ: mevcut log
// okumalarının AYNI Query DSL yan tümcesi (buildQuery) ES|QL isteğinin
// `filter` parametresine gider — /logs ile ayrışan "servisin logları" yok.
// İşaret alanları errorMarkerFields (varsayılan `throwable`), aynı liste.
//
// Sürüm (bağlantıda okunan version.number, bir kez):
//   < 8.11  → ErrLogExceptionsUnsupported (ES|QL yok; OpenSearch de buraya)
//   8.11    → SUBSTRING başı ile gruplama; sınıf / maske Go birleşiminde
//   ≥ 8.12  → LEFT + REPLACE: sınıf ve maskeli mesaj sorguda
//   ≥ 8.14  → VALUES ile servis adları
//   ≥ 8.16  → MAX ile örnek satır
// Haritada olmayan isteğe bağlı sütun (error_code, servis alanı, ek işaret)
// "Unknown column [x]" reddi verir: o sütun düşürülüp yeniden denenir (en
// çok 3 kez; doğrulama reddi taramadan önce, ucuz).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/elastic/go-elasticsearch/v8/esapi"
)

// esqlCaps — sürümün açtığı ES|QL parçaları.
type esqlCaps struct {
	Mask   bool // LEFT + REPLACE (≥ 8.12)
	Values bool // VALUES agg (≥ 8.14)
	Sample bool // MAX(keyword) (≥ 8.16)
}

// esVersionMajorMinor — SAF: "8.13.2" → 8, 13. Okunamazsa ok=false.
func esVersionMajorMinor(version string) (int, int, bool) {
	v := strings.TrimSpace(version)
	if v == "" {
		return 0, 0, false
	}
	parts := strings.SplitN(v, ".", 3)
	major, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, 0, false
	}
	minor := 0
	if len(parts) > 1 {
		m := parts[1]
		if i := strings.IndexFunc(m, func(r rune) bool { return r < '0' || r > '9' }); i >= 0 {
			m = m[:i]
		}
		minor, _ = strconv.Atoi(m)
	}
	return major, minor, true
}

// esqlCapsFor — SAF: sürüm → yetenekler; ok=false → ES|QL yok (< 8.11 ya da
// okunamayan sürüm: dürüst "desteklenmiyor", deneme isteği YOK).
func esqlCapsFor(version string) (esqlCaps, bool) {
	major, minor, ok := esVersionMajorMinor(version)
	if !ok || major < 8 || (major == 8 && minor < 11) {
		return esqlCaps{}, false
	}
	at := func(mn int) bool { return major > 8 || minor >= mn }
	return esqlCaps{Mask: at(12), Values: at(14), Sample: at(16)}, true
}

// esqlIdent — SAF: alan adı backtick'li (ör. `kubernetes.labels.team-x`
// tire taşır; çıplak ad sözdizimi hatası olurdu).
func esqlIdent(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}

// esqlStr — SAF: ES|QL dize sabiti ("\" ve tırnak kaçışlı).
func esqlStr(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`)
	return `"` + r.Replace(s) + `"`
}

// esqlIndexRE — FROM'a çıplak yazılabilen indeks adı / deseni.
var esqlIndexRE = regexp.MustCompile(`^[A-Za-z0-9._*-]+$`)

// esqlFromClause — SAF: güvenli adlar virgülle; biri güvensizse yapılandırılmış
// desen (o da güvensizse "" → çağıran istek göndermez).
func esqlFromClause(indices []string, pattern string) string {
	ok := len(indices) > 0
	for _, i := range indices {
		if !esqlIndexRE.MatchString(i) {
			ok = false
			break
		}
	}
	if ok {
		return strings.Join(indices, ",")
	}
	var parts []string
	for _, p := range strings.Split(pattern, ",") {
		p = strings.TrimSpace(p)
		if p == "" || !esqlIndexRE.MatchString(p) {
			return ""
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, ",")
}

// esqlPlan — ES|QL kurucusunun girdisi. ServiceField / CodeField boş = sütun
// yok (haritada bulunamadı); Markers ≥ 1.
type esqlPlan struct {
	From         string
	TimeField    string
	Markers      []string
	ServiceField string
	CodeField    string
	Start, End   time.Time
	Caps         esqlCaps
}

// buildLogExcESQL — SAF: sorgu metni (request golden'ı pinler).
func buildLogExcESQL(p esqlPlan) string {
	var b strings.Builder
	ts := esqlIdent(p.TimeField)
	fmt.Fprintf(&b, "FROM %s\n", p.From)
	fmt.Fprintf(&b, "| WHERE %s >= TO_DATETIME(%s) AND %s <= TO_DATETIME(%s)\n",
		ts, esqlStr(p.Start.UTC().Format(time.RFC3339Nano)), ts, esqlStr(p.End.UTC().Format(time.RFC3339Nano)))
	marker := esqlIdent(p.Markers[0])
	if len(p.Markers) > 1 {
		ids := make([]string, len(p.Markers))
		for i, m := range p.Markers {
			ids[i] = esqlIdent(m)
		}
		marker = "COALESCE(" + strings.Join(ids, ", ") + ")"
	}
	fmt.Fprintf(&b, "| EVAL exc = TO_STRING(%s)\n", marker)
	b.WriteString("| WHERE exc IS NOT NULL AND LENGTH(exc) > 0\n")
	if p.CodeField != "" {
		fmt.Fprintf(&b, "| EVAL is_coded = CASE(LENGTH(TO_STRING(%s)) > 0, 1, 0)\n", esqlIdent(p.CodeField))
	} else {
		b.WriteString("| EVAL is_coded = 0\n")
	}
	aggs := []string{"n = COUNT(*)", "coded = SUM(is_coded)"}
	if p.ServiceField != "" {
		svc := esqlIdent(p.ServiceField)
		aggs = append(aggs, "svc_n = COUNT_DISTINCT("+svc+")")
		if p.Caps.Values {
			aggs = append(aggs, "svcs = VALUES("+svc+")")
		}
	}
	aggs = append(aggs, "first_seen = MIN("+ts+")", "last_seen = MAX("+ts+")")
	var by string
	if p.Caps.Mask {
		fmt.Fprintf(&b, "| EVAL line = REPLACE(LEFT(exc, %d), %s, \"\")\n", logExcHeadLen, esqlStr(logExcLinePattern))
		fmt.Fprintf(&b, "| EVAL cls = REPLACE(line, %s, \"$1\")\n", esqlStr(logExcClassPattern))
		fmt.Fprintf(&b, "| EVAL msg = REPLACE(line, %s, \"\")\n", esqlStr(logExcRestPattern))
		fmt.Fprintf(&b, "| EVAL msg = REPLACE(msg, %s, \"<uuid>\")\n", esqlStr(logExcUUIDPattern))
		fmt.Fprintf(&b, "| EVAL msg = REPLACE(msg, %s, \"<hex>\")\n", esqlStr(logExcHexPattern))
		fmt.Fprintf(&b, "| EVAL msg = LEFT(REPLACE(msg, %s, \"<n>\"), %d)\n", esqlStr(logExcDigitPattern), logExcMsgLen)
		if p.Caps.Sample {
			aggs = append(aggs, "sample = MAX(line)")
		}
		by = "cls, msg"
	} else {
		fmt.Fprintf(&b, "| EVAL head = SUBSTRING(exc, 1, %d)\n", logExcMsgLen)
		by = "head"
	}
	fmt.Fprintf(&b, "| STATS %s BY %s\n", strings.Join(aggs, ", "), by)
	b.WriteString("| SORT n DESC\n")
	fmt.Fprintf(&b, "| LIMIT %d", LogExceptionsMaxGroups)
	return b.String()
}

// buildLogExcESQLBody — SAF: istek gövdesi (sorgu + kapsam DSL'i).
func buildLogExcESQLBody(p esqlPlan, filter map[string]any) map[string]any {
	return map[string]any{"query": buildLogExcESQL(p), "filter": filter}
}

// logExcScopeDSL — SAF: buildQuery kapsamı + işaret alanlarından biri dolu.
func logExcScopeDSL(scope map[string]any, markers []string) map[string]any {
	should := make([]any, 0, len(markers))
	for _, m := range markers {
		should = append(should, errorMarkerClause(m))
	}
	markerClause := map[string]any{"bool": map[string]any{"should": should, "minimum_should_match": 1}}
	return map[string]any{"bool": map[string]any{"filter": []any{scope, markerClause}}}
}

// esqlUnknownColumnRE — doğrulama reddindeki eksik sütun(lar).
var esqlUnknownColumnRE = regexp.MustCompile(`Unknown column \[([^\]]+)\]`)

// esqlUnknownColumns — SAF: hata metnindeki eksik sütun adları.
func esqlUnknownColumns(msg string) []string {
	var out []string
	for _, m := range esqlUnknownColumnRE.FindAllStringSubmatch(msg, -1) {
		out = append(out, m[1])
	}
	return out
}

// dropUnknownColumns — SAF: eksik isteğe bağlı sütunları plandan düşürür;
// değişiklik olduysa true. Zaman alanı ya da son işaret eksikse false
// (düşürülecek bir şey yok — hata aynen döner / sonuç boş).
func dropUnknownColumns(p *esqlPlan, cols []string) (changed bool, dropped []string) {
	for _, c := range cols {
		switch {
		case c == p.CodeField:
			p.CodeField, changed = "", true
			dropped = append(dropped, c)
		case c == p.ServiceField:
			p.ServiceField, changed = "", true
			dropped = append(dropped, c)
		case containsStr(p.Markers, c) && len(p.Markers) > 1:
			kept := make([]string, 0, len(p.Markers)-1)
			for _, m := range p.Markers {
				if m != c {
					kept = append(kept, m)
				}
			}
			p.Markers, changed = kept, true
			dropped = append(dropped, c)
		}
	}
	return changed, dropped
}

// esqlResponse — format=json cevabı.
type esqlResponse struct {
	Columns []struct {
		Name string `json:"name"`
		Type string `json:"type"`
	} `json:"columns"`
	Values    [][]any `json:"values"`
	IsPartial bool    `json:"is_partial"`
}

func anyInt(v any) int64 {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case json.Number:
		n, _ := x.Int64()
		return n
	case int64:
		return x
	case int:
		return int64(x)
	}
	return 0
}

func anyStrings(v any) []string {
	switch x := v.(type) {
	case nil:
		return nil
	case string:
		return []string{x}
	case []any:
		out := make([]string, 0, len(x))
		for _, e := range x {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return []string{fmt.Sprint(v)}
}

func anyTimeNs(v any) int64 {
	if s, ok := v.(string); ok {
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
			return t.UnixNano()
		}
	}
	return parseLogTimestampNs(v)
}

// esqlRows — SAF: cevap → ham satırlar (sütun ADINA göre; sıra varsayılmaz).
func esqlRows(r esqlResponse) []logExcRow {
	col := map[string]int{}
	for i, c := range r.Columns {
		col[c.Name] = i
	}
	get := func(row []any, name string) any {
		if i, ok := col[name]; ok && i < len(row) {
			return row[i]
		}
		return nil
	}
	str := func(v any) string {
		if s, ok := v.(string); ok {
			return s
		}
		return ""
	}
	out := make([]logExcRow, 0, len(r.Values))
	for _, row := range r.Values {
		out = append(out, logExcRow{
			Class: str(get(row, "cls")), Message: str(get(row, "msg")), Head: str(get(row, "head")),
			Count: anyInt(get(row, "n")), Coded: anyInt(get(row, "coded")), SvcN: anyInt(get(row, "svc_n")),
			Services: anyStrings(get(row, "svcs")),
			First:    anyTimeNs(get(row, "first_seen")), Last: anyTimeNs(get(row, "last_seen")),
			Sample: str(get(row, "sample")),
		})
	}
	return out
}

// LogExceptionGroups — ES uygulaması (dosya başlığı).
func (s *ESStore) LogExceptionGroups(ctx context.Context, q LogExceptionQuery) (*LogExceptionResult, error) {
	caps, ok := esqlCapsFor(s.esVersion)
	if !ok {
		return nil, ErrLogExceptionsUnsupported
	}
	q, err := normalizeLogExcQuery(q, time.Now())
	if err != nil {
		return nil, err
	}
	f := Filter{Service: q.Service, Services: q.Services, Team: q.Team, TeamValues: q.TeamValues, Env: q.Env, From: q.From, To: q.To}
	if len(q.TeamValues) > 0 {
		if tf, terr := ParseTeamFields(s.fields.Team); terr != nil || len(tf) == 0 {
			return nil, ErrLogExceptionsTeamDisabled
		}
	}
	markers := resolveErrorMarkers(s.fields.ErrorMarkerFields)
	if len(markers) == 0 {
		return nil, ErrLogExceptionsUnsupported // operatör yerleşik işareti kapattı, ek alan yok
	}
	f, envUnapplied := s.applyEnvResolution(ctx, f)
	from := esqlFromClause(s.queryIndices(ctx, f), s.cfg.Index)
	if from == "" {
		return nil, fmt.Errorf("%w: index adı ES|QL FROM'a yazılamıyor (%q)", ErrLogExceptionsUnsupported, s.cfg.Index)
	}
	plan := esqlPlan{
		From: from, TimeField: s.fields.Timestamp, Markers: markers,
		ServiceField: s.fields.Service, CodeField: logExcErrorCodeField,
		Start: q.From, End: q.To, Caps: caps,
	}
	filter := logExcScopeDSL(s.buildQuery(f), markers)
	ctx, cancel := context.WithTimeout(ctx, LogExceptionsTimeout)
	defer cancel()
	var dropped []string
	for attempt := 0; ; attempt++ {
		resp, err := s.runESQL(ctx, buildLogExcESQLBody(plan, filter))
		if err != nil {
			unknown := esqlUnknownColumns(err.Error())
			if attempt < 3 {
				if changed, d := dropUnknownColumns(&plan, unknown); changed {
					dropped = append(dropped, d...)
					continue
				}
			}
			if len(unknown) > 0 && containsAll(plan.Markers, unknown) {
				// Tek işaret alanı haritada yok: bu indekslerde log kaynaklı exception yok.
				return &LogExceptionResult{Groups: []LogExceptionGroup{}, FromNs: q.From.UnixNano(), ToNs: q.To.UnixNano(),
					Backend: "elasticsearch", Masked: caps.Mask, EnvUnapplied: envUnapplied, Dropped: plan.Markers}, nil
			}
			return nil, err
		}
		groups, total := mergeLogExcRows(esqlRows(*resp), LogExceptionsMaxGroups)
		return &LogExceptionResult{
			Groups: groups, Total: total, FromNs: q.From.UnixNano(), ToNs: q.To.UnixNano(),
			Backend: "elasticsearch", Partial: resp.IsPartial, Masked: caps.Mask,
			EnvUnapplied: envUnapplied, Dropped: dropped,
		}, nil
	}
}

func containsAll(set, xs []string) bool {
	for _, x := range xs {
		if !containsStr(set, x) {
			return false
		}
	}
	return true
}

// runESQL — tek ES|QL isteği; hata funnel'ı recordQueryError.
func (s *ESStore) runESQL(ctx context.Context, body map[string]any) (*esqlResponse, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "/_query?format=json", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	idx := []string{s.cfg.Index}
	res, err := s.cli.Transport.Perform(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("ES log exception groups: %w", ctx.Err())
		}
		return nil, s.recordQueryError("log exception groups", idx, raw, 0, fmt.Errorf("ES log exception groups: %w", err))
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return nil, s.recordQueryError("log exception groups", idx, raw, res.StatusCode,
			parseESError("log exception groups", &esapi.Response{StatusCode: res.StatusCode, Body: res.Body, Header: res.Header}, s.cfg.Index))
	}
	var out esqlResponse
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("decode ES|QL: %w", err)
	}
	return &out, nil
}

// IsLogExceptionsTimeout — SAF: okuma zaman aşımı mı (çağıranın bayrağı).
func IsLogExceptionsTimeout(err error) bool {
	return errors.Is(err, context.DeadlineExceeded)
}
