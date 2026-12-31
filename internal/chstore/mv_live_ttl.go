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

import (
	"context"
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

// mvDDLWithLiveTTL — ham (adaptDDL öncesi) MV CREATE'i; başka ifade aynen
// döner. Tek düğümde Keeper yok, CREATE çakışamaz.
func (s *Store) mvDDLWithLiveTTL(ctx context.Context, ddl string) string {
	name := mvNameFromDDL(ddl)
	if !s.clusterMode() || name == "" || !reMVTableTTL.MatchString(ddl) {
		return ddl
	}
	inners := s.mvInnerTablesCluster(ctx, s.mvStorageName(name))
	if len(inners) == 0 {
		return ddl
	}
	creates, err := s.createQueriesEverywhere(ctx, inners)
	if err != nil {
		log.Printf("[chstore] %s: diğer host'lardaki TTL okunamadı, CREATE varsayılan TTL ile gidiyor: %v", name, err)
		return ddl
	}
	var all []string
	for _, inner := range inners {
		all = append(all, creates[inner]...)
	}
	return mvDDLWithTTL(ddl, replicatedTTLs(all))
}

// replicatedTTLs — SAF: yalnız Keeper'a kayıtlı (Replicated) iç tabloların
// TTL'i. Düz motorlu bir iç tablo ("Yeniden kur"un onardığı durum) Keeper'da
// yoktur; sayılsaydı host'lar ayrışmış görünür ve CREATE yine 342 alırdı.
func replicatedTTLs(creates []string) []string {
	var out []string
	for _, c := range creates {
		if strings.Contains(c, " ENGINE = Replicated") {
			out = append(out, tableTTLFromCreate(c))
		}
	}
	return out
}
