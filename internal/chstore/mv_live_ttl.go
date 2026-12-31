package chstore

// mv_live_ttl.go — v1.0.33. Operatör-bildirimli: outbound_summary_5m/1m bir
// ClickHouse host'unda eksikti ve açılış her seferinde kod 342
// (METADATA_MISMATCH, "differs in TTL") ile geri kuramıyordu.
//
// NEDEN: kanonik CREATE sabit bir TTL taşır; applyTraceMVTTL (ve öteki MODIFY
// TTL yolları) iç tablonun TTL'ini sonradan saklama ayarına çevirir ve bu
// değer Keeper'a yazılır. Eksik replikayı kuran CREATE sabit değerle gelince
// ClickHouse iki TTL'i farklı bulup reddeder; IF NOT EXISTS bunu kurtarmaz.
//
// NE: MV'yi küme kipinde kurmadan önce diğer host'lardaki iç tablonun GERÇEK
// TTL'i okunur ve CREATE onunla gider. Hiçbir host'ta yoksa (taze kurulum),
// host'lar kendi arasında ayrışmışsa ya da okuma düşerse metin DEĞİŞMEZ.
//
// v1.0.34 — aynı sorunun kolon yarısı (kod 122): exemplar kolon TTL'i
// (spanmetrics_*) ve sonradan eklenen ağırlık kolonları (w_*) da yalnız iç
// tabloda değişir. CREATE eşin KOLON LİSTESİYLE gider; eşte w_* yoksa SELECT
// de ağırlıksız metindir. INGEST KAPISI: SELECT'in çıktısı eşin kolonlarıyla
// birebir aynı ad kümesini ve durum tiplerini vermiyorsa kolonlara dokunulmaz
// (uymayan bir MV her span INSERT'ini düşürürdü).

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"strings"
)

// reMVTableTTL — ENGINE'den sonraki tablo TTL'i; SETTINGS ya da AS SELECT'e
// kadar. Kolon TTL'leri ENGINE'den önce kaldığı için eşleşmez.
var reMVTableTTL = regexp.MustCompile(`(?s)(\bENGINE\s*=.*?\sTTL\s+)(.+?)(\s+SETTINGS\s|\s+AS\s+SELECT\b)`)

// mvDDLWithTTL — SAF: MV CREATE'indeki tablo TTL'ini, gözlenen tek ve farklı
// TTL ile değiştirir. Gözlem yok / ayrışmış / aynı / TTL'siz → değişmez.
func mvDDLWithTTL(ddl string, observed []string) string {
	m := reMVTableTTL.FindStringSubmatchIndex(ddl)
	if m == nil || len(observed) == 0 || observed[0] == "" {
		return ddl
	}
	want := canonicalTTL(observed[0])
	for _, o := range observed[1:] {
		if canonicalTTL(o) != want {
			return ddl
		}
	}
	if canonicalTTL(ddl[m[4]:m[5]]) == want {
		return ddl
	}
	return ddl[:m[4]] + observed[0] + ddl[m[5]:]
}

// mvDDLLikePeers — ham (adaptDDL öncesi) MV CREATE'i, TTL ve kolonları
// kümedeki eşlere uydurulmuş; başka ifade aynen döner. Tek düğümde Keeper
// yok, CREATE çakışamaz.
func (s *Store) mvDDLLikePeers(ctx context.Context, ddl string) string {
	name := mvNameFromDDL(ddl)
	if !s.clusterMode() || name == "" || reMVWithTO.MatchString(ddl) {
		return ddl
	}
	inners := s.mvInnerTablesCluster(ctx, s.mvStorageName(name))
	if len(inners) == 0 {
		return ddl
	}
	creates, err := s.createQueriesEverywhere(ctx, inners)
	if err != nil {
		log.Printf("[chstore] %s: diğer host'lardaki tanım okunamadı, CREATE varsayılan tanımla gidiyor: %v", name, err)
		return ddl
	}
	var peers []string
	for _, inner := range inners {
		peers = append(peers, replicatedOnly(creates[inner])...)
	}
	return s.mvDDLWithPeerColumns(ctx, name, mvDDLWithTTL(ddl, replicatedTTLs(peers)), peers)
}

// mvDDLWithPeerColumns — CREATE'i eşlerin ortak kolon listesiyle verir; eşler
// ayrışmışsa ya da ingest kapısı geçmezse metin değişmez.
func (s *Store) mvDDLWithPeerColumns(ctx context.Context, name, ddl string, peers []string) string {
	list := commonColumnList(peers)
	if list == "" {
		return ddl
	}
	cols := parseMVColumns(list)
	cand := ddl
	if w := weightedMVs[name]; len(w) > 0 && strings.Contains(ddl, w[0].Name) && !hasMVColumn(cols, w[0].Name) {
		// Eş ağırlıksız: ağırlıksız metin, TTL'i yukarıda çözülenle.
		cand = mvDDLByName(weightedMVCatalogue(), name)
		if m := reMVTableTTL.FindStringSubmatch(ddl); m != nil {
			cand = mvDDLWithTTL(cand, []string{m[2]})
		}
	}
	out, err := s.describeSelect(ctx, mvSelectBody(s.adaptDDL(cand)[0]))
	if err == nil {
		err = mvColumnsMatch(out, cols)
	}
	if err != nil {
		log.Printf("[chstore] %s: CREATE'in kolonları diğer host'lara uydurulmadı: %v", name, err)
		return ddl
	}
	if mvColumnsInferred(out, cols) && !mvHasColumnList(cand) {
		return cand // ClickHouse SELECT'ten zaten aynı listeyi çıkarır
	}
	return mvDDLWithColumnList(cand, list)
}

// describeSelect — SELECT'in çıktı kolonları, sırasıyla.
func (s *Store) describeSelect(ctx context.Context, sel string) ([]mvColumn, error) {
	if sel == "" {
		return nil, fmt.Errorf("SELECT ayrıştırılamadı")
	}
	rows, err := s.conn.Query(ctx, "DESCRIBE ("+sel+")")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []mvColumn
	for rows.Next() {
		var c mvColumn
		var dt, de, cm, codec, ttl string
		if err := rows.Scan(&c.Name, &c.Type, &dt, &de, &cm, &codec, &ttl); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// mvColumn — Extra: tipten sonraki metin (CODEC, TTL, …).
type mvColumn struct{ Name, Type, Extra string }

func hasMVColumn(cols []mvColumn, name string) bool {
	for _, c := range cols {
		if c.Name == name {
			return true
		}
	}
	return false
}

// parenEnd — SAF: s[open] '(' iken eşleşen ')' konumu; yoksa -1. Tırnak
// içindeki parantez sayılmaz.
func parenEnd(s string, open int) int {
	depth, quoted := 0, false
	for i := open; i < len(s); i++ {
		switch c := s[i]; {
		case quoted && c == '\\':
			i++
		case c == '\'':
			quoted = !quoted
		case quoted:
		case c == '(':
			depth++
		case c == ')':
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return -1
}

// commonColumnList — SAF: eşlerin create_table_query'sindeki kolon listesi
// (parantezsiz); eş yoksa ya da listeler farklıysa "".
func commonColumnList(peers []string) string {
	common := ""
	for _, c := range peers {
		open := strings.Index(c, "(")
		if open < 0 {
			return ""
		}
		end := parenEnd(c, open)
		if end < 0 {
			return ""
		}
		list := strings.TrimSpace(c[open+1 : end])
		if list == "" || (common != "" && list != common) {
			return ""
		}
		common = list
	}
	return common
}

// parseMVColumns — SAF: kolon listesini ad / tip / kalan diye ayırır.
func parseMVColumns(list string) []mvColumn {
	var out []mvColumn
	for start := 0; start < len(list); {
		end := topLevelIndex(list, start, ',')
		def := strings.TrimSpace(list[start:end])
		start = end + 1
		sp := strings.IndexByte(def, ' ')
		if sp < 0 {
			continue
		}
		rest := strings.TrimSpace(def[sp+1:])
		t := topLevelIndex(rest, 0, ' ')
		out = append(out, mvColumn{strings.Trim(def[:sp], "`"), rest[:t], strings.TrimSpace(rest[t:])})
	}
	return out
}

// topLevelIndex — SAF: from'dan sonra parantez/tırnak dışındaki ilk b; yoksa
// len(s).
func topLevelIndex(s string, from int, b byte) int {
	for i := from; i < len(s); i++ {
		switch s[i] {
		case b:
			return i
		case '(':
			if e := parenEnd(s, i); e > 0 {
				i = e
			}
		}
	}
	return len(s)
}

// mvColumnsMatch — SAF ingest kapısı: ad kümeleri birebir, durum tipleri aynı.
func mvColumnsMatch(sel, peer []mvColumn) error {
	want, have := map[string]string{}, map[string]string{}
	for _, c := range sel {
		want[c.Name] = c.Type
	}
	for _, c := range peer {
		have[c.Name] = c.Type
		if _, ok := want[c.Name]; !ok {
			return fmt.Errorf("%s SELECT'te yok", c.Name)
		}
	}
	return weightedShapeMismatch(want, have)
}

// mvColumnsInferred — SAF: eşin listesi, SELECT'ten çıkarılacak listenin aynısı.
func mvColumnsInferred(sel, peer []mvColumn) bool {
	if len(sel) != len(peer) {
		return false
	}
	for i := range sel {
		if sel[i].Name != peer[i].Name || sel[i].Type != peer[i].Type || peer[i].Extra != "" {
			return false
		}
	}
	return true
}

// mvHeadEnd — SAF: MV adının bittiği konum.
func mvHeadEnd(ddl string) int {
	const pfx = "CREATE MATERIALIZED VIEW IF NOT EXISTS "
	i := strings.Index(ddl, pfx)
	if i < 0 {
		return -1
	}
	return i + len(pfx) + len(mvNameFromDDL(ddl))
}

func mvHasColumnList(ddl string) bool {
	i := mvHeadEnd(ddl)
	return i >= 0 && strings.HasPrefix(strings.TrimLeft(ddl[i:], " \t\r\n"), "(")
}

// mvDDLWithColumnList — SAF: CREATE'in açık kolon listesini list ile
// değiştirir, yoksa addan sonra ekler.
func mvDDLWithColumnList(ddl, list string) string {
	head := mvHeadEnd(ddl)
	if head < 0 {
		return ddl
	}
	rest := ddl[head:]
	if mvHasColumnList(ddl) {
		open := strings.Index(rest, "(")
		end := parenEnd(rest, open)
		if end < 0 {
			return ddl
		}
		rest = rest[end+1:]
	}
	return ddl[:head] + "\n\t\t (" + list + ")" + rest
}

// replicatedTTLs — SAF: yalnız Keeper'a kayıtlı (Replicated) iç tabloların
// TTL'i. Düz motorlu bir iç tablo ("Yeniden kur"un onardığı durum) Keeper'da
// yoktur; sayılsaydı host'lar ayrışmış görünür ve CREATE yine 342 alırdı.
func replicatedTTLs(creates []string) []string {
	var out []string
	for _, c := range replicatedOnly(creates) {
		out = append(out, tableTTLFromCreate(c))
	}
	return out
}

func replicatedOnly(creates []string) []string {
	var out []string
	for _, c := range creates {
		if strings.Contains(c, " ENGINE = Replicated") {
			out = append(out, c)
		}
	}
	return out
}
