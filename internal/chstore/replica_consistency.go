package chstore

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// replica_consistency.go — Admin "Replika tutarlılığı" kartının veri yarısı
// (v0.10.791; spec onayı 2026-09-19).
//
// Operatör, test ortamında aynı sorgunun her yenilemede farklı sayı verdiğini
// ve dünkü bir trace'in MV'de var ham'da yok çıktığını gördü. İkisi de aynı
// parmak izi: load_balancing=random her Distributed sorguda shard başına
// başka bir replika seçer; aynı shard'ın iki replikası aynı veriyi
// taşımıyorsa sonuç okumadan okumaya değişir. system.replicas'ta gecikme 0
// görmek bunu DIŞLAMAZ — iki replika birbirini hiç replike etmiyor olabilir
// (`{shard}` makrosu her host'ta farklı → her host kendi ZooKeeper yolunda
// tek başına) ya da bir replika parça kaybetmiş olabilir.
//
// Bu dosya küme genelinde (clusterAllReplicas) system.replicas + system.parts
// + system.macros okur, host'ları system.clusters ile shard'a eşler ve her
// (tablo × shard) için saf bir karar verir (replicaVerdict). Yalnız okur;
// eylemler (SYNC / RESTORE) ayrı dilim. system.* okumaları NODE-LOKAL
// tablolardır: dangling_mv_admin ile aynı gerekçeyle ana bağlantıda (s.conn),
// RoundRobin havuzunda değil.

// ReplicaHost — system.clusters'taki host ve makroları.
type ReplicaHost struct {
	Host    string            `json:"host"`
	Shard   int               `json:"shard"`
	Replica int               `json:"replica"`
	Macros  map[string]string `json:"macros,omitempty"`
}

// ReplicaState — bir Replicated tablonun bir host'taki durumu.
type ReplicaState struct {
	Host           string            `json:"host"`
	Shard          int               `json:"shard"`
	ReplicaNum     int               `json:"replica"`
	ZKPath         string            `json:"zkPath"`
	ReplicaName    string            `json:"replicaName"`
	TotalReplicas  int               `json:"totalReplicas"`
	ActiveReplicas int               `json:"activeReplicas"`
	ReadOnly       bool              `json:"readonly"`
	SessionExpired bool              `json:"sessionExpired"`
	DelayS         uint64            `json:"delayS"`
	Queue          uint32            `json:"queue"`
	LastException  string            `json:"lastException,omitempty"`
	Rows           map[string]uint64 `json:"rows"` // partition → aktif parçalardaki satır
	TotalRows      uint64            `json:"totalRows"`
	// Engine — v0.10.818: system.tables motoru (ReplicatedReplacingMergeTree…);
	// FE runbook eksik host'ta AYNI aileyi kurar (ReplacingMergeTree(version) /
	// AggregatingMergeTree eş yola düz ReplicatedMergeTree ile katılamaz).
	Engine string `json:"engine,omitempty"`
	// localTable — bu host'taki gerçek tablo adı (iç tablolar birleşince
	// satırın adı başka olabilir). partSet — partition → aktif parça adları +
	// satırlarının parmak izi (replica_divergence.go).
	localTable string
	partSet    map[string]uint64
}

// ReplicaMissingHost — v0.10.818: shard'ın erişilebilir bir host'u bu tablo
// için system.replicas satırı vermedi. Engine boş = tablo o host'ta YOK;
// doluysa tablo var ama Replicated değil (düz MergeTree: yalnız kendine
// yazılanı tutar).
type ReplicaMissingHost struct {
	Host   string `json:"host"`
	Engine string `json:"engine,omitempty"`
}

// ReplicaShard — bir tablonun bir shard'ı: replikalar + karar.
type ReplicaShard struct {
	Shard              int                  `json:"shard"`
	Replicas           []ReplicaState       `json:"replicas"`
	Verdict            string               `json:"verdict"`
	Hint               string               `json:"hint"`
	DivergentPartition string               `json:"divergentPartition,omitempty"`
	DivergencePct      float64              `json:"divergencePct,omitempty"`
	DivergentHost      string               `json:"divergentHost,omitempty"` // eksik olan replika
	Missing            []ReplicaMissingHost `json:"missing,omitempty"`       // v0.10.818
}

// ReplicaTable — bir Replicated tablo, shard'ları ve en kötü karar.
type ReplicaTable struct {
	Table   string         `json:"table"`
	Shards  []ReplicaShard `json:"shards"`
	Verdict string         `json:"verdict"`
	// View/Inner — v0.10.824: `.inner_id.<uuid>` satırı bir combined
	// MaterializedView'ın GİZLİ hedefidir; tablo düzeyi onarım (ATTACH
	// PARTITION + EXCHANGE TABLES) burada YANLIŞTIR — EXCHANGE uuid'yi
	// taşımaz, MV `TO INNER UUID '<uuid>'` ile eski tabloya yazmaya devam
	// eder. View çözülemezse (MV satırı gelmedi) View boş kalır.
	View  string `json:"view,omitempty"`
	Inner bool   `json:"inner,omitempty"`
	// Orphan/ViewHosts — v0.10.830. 824'ün eşlemesi KÜME GENELİ ve host'tan
	// bağımsızdı: "view: X" satırı X'in O HOST'ta durduğunu KANITLAMAZ.
	// ViewHosts sahibin gerçekten bulunduğu host'lar; Orphan = küme
	// genelinde HİÇBİR MV bu uuid'yi adreslemiyor (sahipsiz iç tablo).
	//
	// Orphan YALNIZ roster eksiksizken (küme tanımındaki her host cevap
	// verdi) doldurulur: bu okuma skip_unavailable_shards taşır ve sessizce
	// düşen bir host'un MV satırı "sahibi yok" diye okunurdu. Kesin ölçüm
	// MV onarımı kartındadır (mvInventory — skip YOK); eylem orada.
	Orphan    bool     `json:"orphan,omitempty"`
	ViewHosts []string `json:"viewHosts,omitempty"`
	// Catalog/RemovedSince — v0.10.846. Tablonun ÜRÜN KATALOĞUNDAKİ yeri
	// (table_catalog.go): "" yönetiliyor, "removed" ürünün kaldırdığı bir
	// kalıntı, "unmanaged" Coremetry'nin yönetmediği bir tablo. FE bu alana
	// bakarak satır etiketini yazar ve onarım/seed düğmelerini çizmez;
	// sunucu tarafında ret PlanReplicaRepair'de (düğme gizlemek yetmez).
	Catalog      string `json:"catalog,omitempty"`
	RemovedSince string `json:"removedSince,omitempty"`
	// Seedable — v0.10.846. "İlk replikayı kur" sihirbazı bu ad için
	// KANONİK bir tanım bulabiliyor mu (seedCanonicalArgs)? FE düğmeyi bu
	// ÖLÇÜLMÜŞ cevaba göre çizer, ada bakarak tahmin etmez.
	//
	// Kusur sınıfı: `<ürün>_old` (0009/0010 göçünün canlı yedeği) katalog
	// aramasında `_old` soyulduğu için "yönetiliyor" çıkıyordu, düğme
	// çiziliyordu, sunucu ise `tableDDLByName(..., "problems_old")` boş
	// dönünce "kanonik tanım yok" diye REDDEDİYORDU. Düğme ile sunucu aynı
	// kararı vermeli; tek gerçek kaynağı sunucudur.
	Seedable bool `json:"seedable"`
	// StatePath — v0.10.965: state tablosunun tablo düzeyi ZK yolu türü
	// ("legacy" | "mixed"; birleşikse boş). Shard başına karar DEĞİŞMEZ: her
	// yarı kendi shard'ında tutarlıdır, kusur shard'lar arasındadır.
	StatePath string `json:"statePath,omitempty"`
}

// ReplicaConsistencyReport — kartın tamamı.
type ReplicaConsistencyReport struct {
	Cluster       string         `json:"cluster"`
	Database      string         `json:"database"`
	LoadBalancing string         `json:"loadBalancing"`
	Hosts         []ReplicaHost  `json:"hosts"`
	Tables        []ReplicaTable `json:"tables"`
	GeneratedAt   int64          `json:"generatedAt"`
	Notes         []string       `json:"notes,omitempty"`
	// Warnings — v0.10.818: küme düzeyi kırmızı uyarılar (DDL'i işlemeyen host,
	// erişilemeyen host). Notes bilgi, Warnings eylem ister.
	Warnings []string `json:"warnings,omitempty"`
	// LossError — replika farkı ölçülemedi (sebep); LossUnjudged — parça listesi
	// farklı olup hüküm verilemeyen partition sayısı. İkisi de "fark yok" demek
	// DEĞİLDİR (sağlık kontrolü bunları ayrı söyler).
	LossError    string `json:"lossError,omitempty"`
	LossUnjudged int    `json:"lossUnjudged,omitempty"`
	// LossSmall — eşik altında kalan (%2 ya da 5000 satır) ama gerçek farklar.
	LossSmall int `json:"lossSmall,omitempty"`
	// StatePaths — v0.10.965: state tablolarının ZK yolu hükmü (eski / karışık /
	// eksik; state_path_check.go). v0.10.971 — boot kilidi kalktı (kural 3
	// yok). Yeni okuma YOK; tek düğümde nil.
	StatePaths *StatePathCheck `json:"statePaths,omitempty"`
}

// Kararlar — FE rozet/metin bunlara göre (adminch/replicaConsistency.ts).
const (
	ReplicaOK             = "ok"
	ReplicaSingle         = "single"          // shard'da tek replika: yedeklilik yok
	ReplicaLagging        = "lagging"         // gecikme/kuyruk eşiği aşıldı
	ReplicaDivergent      = "divergent"       // kapanmış partition'da bir replikada eksik parça
	ReplicaReadOnly       = "readonly"        // readonly replika
	ReplicaSessionExpired = "session_expired" // Keeper oturumu düşmüş
	ReplicaNoReplication  = "no_replication"  // farklı ZK yolu / eksik kayıt
	ReplicaUnmapped       = "unmapped"        // host system.clusters'ta yok
	// v0.10.818 — test ortamı bulgusu: shard 2'nin state tabloları yalnız bir
	// host'ta Replicated (1/1), öteki host'ta hiç kayıt yok; kart bunu "tek
	// replika · tutarlı" sayıyordu. Beklenen host (makro rosteri) ile kayıtlı
	// host karşılaştırılır:
	ReplicaMissing       = "missing_replica" // erişilebilir host'ta tablo bu yolda kayıtlı değil (tablo yok)
	ReplicaNotReplicated = "not_replicated"  // host'ta tablo var ama Replicated değil (düz MergeTree)
	// v0.10.846 — KATALOG kararları (table_catalog.go). Kapsama ölçüsü
	// ("shard'ın her host'unda olmalı") yalnız ürünün kurduğu tablolar için
	// tanımlıdır; bu iki sınıfta ölçü geçersizdir, o yüzden KIRMIZI değil
	// bilgi kararıdır ve satırda eylem önerilmez.
	ReplicaRemoved   = "removed"   // ürünün kaldırdığı tablo: kalıntı, bir sonraki boot küme genelinde siler
	ReplicaUnmanaged = "unmanaged" // ürün kataloğunda yok: Coremetry yönetmiyor
)

// Eşikler — replicaVerdict'in ölçüleri; testte pinli.
const (
	replicaLagWarnS       = 60   // sn; okuma eşiği (v0.10.790) ile aynı
	replicaQueueWarn      = 1000 // replikasyon kuyruğu
	replicaDivergePct     = 2.0  // partition'ın eksik satır yüzdesi
	replicaDivergeMinRows = 5000 // yüzdenin anlamlı olduğu taban
)

// replicaVerdictRank — "en kötü" sıralaması. Yalnız GÖRECELİ karşılaştırma
// için kullanılır (worstVerdict, mergeCoverage); sayılar sözleşme değil.
//
// v0.10.846 — katalog kararları EN ALTA, `lagging`in ALTINA yerleşti: FE
// özeti "sorunlu" saymayı `lagging` eşiğinden başlatıyor (summarize), yani
// bir kalıntı tablo kartın başlığını kırmızıya boyamaz. `ok`un ÜSTÜNDELER
// çünkü "tutarlı" da değiller: ölçülmüş bir sağlık değil, ölçünün
// uygulanmadığı bir hâl.
var replicaVerdictRank = map[string]int{
	ReplicaOK: 0, ReplicaRemoved: 1, ReplicaUnmanaged: 2, ReplicaSingle: 3, ReplicaUnmapped: 4,
	ReplicaLagging: 5, ReplicaDivergent: 6, ReplicaReadOnly: 7, ReplicaSessionExpired: 8,
	ReplicaMissing: 9, ReplicaNotReplicated: 10, ReplicaNoReplication: 11, // v0.10.818 — yapısal üçlü en üstte
}

// worstVerdict — sıralı en kötü.
func worstVerdict(vs []string) string {
	worst := ReplicaOK
	for _, v := range vs {
		if replicaVerdictRank[v] > replicaVerdictRank[worst] {
			worst = v
		}
	}
	return worst
}

// replicaVerdict — SAF: bir shard'ın replikalarından karar + ipucu.
// Sıra: yapısal (yol/kayıt) > oturum > readonly > gecikme > ıraksama > tek.
// Gecikme ıraksamadan ÖNCE: geciken replikanın parçası doğal olarak eksiktir,
// bu geçicidir. loss: replica_divergence.go'nun ölçümü (nil = kayıp yok ya da
// hüküm verilemedi); divergent dönerse kayıp da döner.
func replicaVerdict(rs []ReplicaState, loss *ReplicaLoss) (verdict, hint string, div *ReplicaLoss) {
	if len(rs) == 0 {
		return ReplicaOK, "", nil
	}
	if len(rs) > 1 {
		paths := map[string][]string{}
		for _, r := range rs {
			paths[r.ZKPath] = append(paths[r.ZKPath], r.Host)
		}
		if len(paths) > 1 {
			parts := make([]string, 0, len(paths))
			for p, hs := range paths {
				parts = append(parts, fmt.Sprintf("%s → %s", strings.Join(hs, ","), p))
			}
			sort.Strings(parts)
			return ReplicaNoReplication,
				fmt.Sprintf("Aynı shard'ın replikaları FARKLI ZooKeeper yolunda (%d yol): birbirini replike etmiyorlar; her host yalnız kendine düşen ekleri tutar, rastgele replika seçimi her sorguda başka veri gösterir. Makro ({shard}/{replica}) ve remote_servers yapılandırması — runbook. %s",
					len(paths), strings.Join(parts, " · ")), nil
		}
		for _, r := range rs {
			if r.TotalReplicas > 0 && r.TotalReplicas < len(rs) {
				return ReplicaNoReplication,
					fmt.Sprintf("ZK yolu aynı ama %s'nin gördüğü kayıtlı replika sayısı (%d) shard'daki host sayısından (%d) az: bir host yola kayıtlı değil (SYSTEM RESTORE REPLICA / tabloyu o host'ta yeniden ATTACH).",
						r.Host, r.TotalReplicas, len(rs)), nil
			}
		}
	}
	for _, r := range rs {
		if r.SessionExpired {
			return ReplicaSessionExpired,
				fmt.Sprintf("%s ZooKeeper/Keeper oturumu düşmüş: replika ne yazıyor ne alıyor. Keeper bağlantısı düzelince oturum kendiliğinden yenilenir; düzelmiyorsa Keeper'a bak.", r.Host), nil
		}
	}
	for _, r := range rs {
		if r.ReadOnly {
			return ReplicaReadOnly,
				fmt.Sprintf("%s readonly: Keeper meta verisi kayıp ya da oturum sorunlu (%s). Oturum sağlıklıysa SYSTEM RESTORE REPLICA (eylem dilimi).", r.Host, firstNonEmpty(r.LastException, "istisna yok")), nil
		}
	}
	for _, r := range rs {
		if r.DelayS > replicaLagWarnS || r.Queue > replicaQueueWarn {
			return ReplicaLagging,
				fmt.Sprintf("%s geride: gecikme %d sn, kuyruk %d. Yetişene kadar bu replikadan okuyan sorgular eksik görür; okuma eşiği (%d sn) aşıldıysa Distributed sorgular onu atlar. Kuyruk erimiyorsa last_queue_update_exception'a bak.", r.Host, r.DelayS, r.Queue, replicaLagWarnS), nil
		}
	}
	if len(rs) == 1 {
		return ReplicaSingle, "Shard'da tek replika: yedeklilik yok, ıraksama ölçülemez.", nil
	}
	if loss.significant() {
		return ReplicaDivergent,
			fmt.Sprintf("%s eksik: yazımı bitmiş %s partition'ında eşi %s'de duran %d parça (%d satır, %%%.1f) bu host'ta yok. Bu partition için iki tarafta da bekleyen iş yok, yani kendiliğinden gelmeyecek. Önce eksik host'taki ayrılmış (detached) parçalara bak.",
				loss.Host, loss.Partition, loss.Peer, loss.Parts, loss.Rows, loss.Pct), loss
	}
	return ReplicaOK, "", nil
}

// shardCoverage — SAF (v0.10.818): shard'ın erişilebilir host'ları (expected,
// makro rosteri) içinde bu tablo için system.replicas satırı vermeyenler.
// engines: host → engine (system.tables; yoksa ""). Bir eksik host'ta tablo
// düz MergeTree ise not_replicated (veri var ama eşler replike etmez),
// tablo hiç yoksa missing_replica. Eksik yoksa ("", "").
// unseen: host'ta tablo Replicated ama system.replicas satırı yok (iki okuma
// arasında yaratıldı / o host replicas okumasında atlandı) — karar DEĞİL, not.
func shardCoverage(table string, expected []string, known []ReplicaState, engines map[string]string) (missing []ReplicaMissingHost, verdict, hint string, unseen []string) {
	have := map[string]bool{}
	for _, r := range known {
		have[r.Host] = true
	}
	plain := 0
	for _, h := range expected {
		if have[h] {
			continue
		}
		eng := engines[h]
		if strings.HasPrefix(eng, "Replicated") {
			unseen = append(unseen, h)
			continue
		}
		if eng != "" {
			plain++
		}
		missing = append(missing, ReplicaMissingHost{Host: h, Engine: eng})
	}
	sort.Strings(unseen)
	if len(missing) == 0 {
		return nil, "", "", unseen
	}
	sort.Slice(missing, func(i, j int) bool { return missing[i].Host < missing[j].Host })
	names := make([]string, 0, len(missing))
	for _, m := range missing {
		if m.Engine != "" {
			names = append(names, fmt.Sprintf("%s (engine=%s)", m.Host, m.Engine))
		} else {
			names = append(names, m.Host+" (tablo yok)")
		}
	}
	if plain > 0 {
		return missing, ReplicaNotReplicated,
			fmt.Sprintf("%s: tablo %s host'unda Replicated DEĞİL — o host yalnız kendine yazılanı tutar, eşler replike etmez; rastgele replika seçimi her sorguda başka veri gösterir. ON CLUSTER DDL bu host'ta uygulanmamış olabilir (is_local uyarısına bak). Yerel veriyi eş ZK yolunda Replicated tabloya ATTACH edip değiştir — runbook.",
				table, strings.Join(names, ", ")), unseen
	}
	return missing, ReplicaMissing,
		fmt.Sprintf("%s: tablo %s host'unda YOK — ON CLUSTER DDL bu host'ta uygulanmamış (küme tanımında host kendini is_local görmüyorsa DDL atlanır, boot sessiz geçer) ya da tablo sonradan silinmiş. Eş replikanın SHOW CREATE TABLE'ıyla aynı ZK yolunda yeniden kur — runbook.",
			table, strings.Join(names, ", ")), unseen
}

// mergeCoverage — SAF (v0.10.818): kapsama kararı yapısaldır; sıralamada
// daha kötüyse replicaVerdict'in kararını ve ipucunu değiştirir (farklı ZK
// yolu = no_replication yine en üstte). Müşteri vakası: tek host 1/1 →
// replicaVerdict "single", kapsama "missing_replica" → missing_replica.
func mergeCoverage(base, baseHint, cv, chint string) (string, string) {
	if cv != "" && replicaVerdictRank[cv] > replicaVerdictRank[base] {
		return cv, chint
	}
	return base, baseHint
}

// shardDecision — SAF (v0.10.846): bir (tablo × shard) satırının SON kararı.
//
// Gövde ReplicaConsistency'nin İÇİNDEN ÇIKARILDI, kopyalanmadı: karar zinciri
// (ölçüm → kapsama → katalog) tek yerde yaşasın ve testler kaynak metne değil
// GERÇEK gövdeye baksın. Çağıran yalnız `sh < 0` (eşlenemeyen host) dalını ve
// iç tablo ipucunu (innerShardHint — tbl.Inner/Orphan gerektirir) kendisi
// kurar.
//
// class: table_catalog.go'nun kararı ("" | ReplicaRemoved | ReplicaUnmanaged).
// Kapsama ölçüsü ("shard'ın her host'unda olmalı") YALNIZ ürünün kurduğu
// tablolar için tanımlı olduğundan katalog dışı sınıflarda HİÇ koşmaz —
// bu yüzden o satırlarda `Missing` de boş kalır ve FE'nin onarım/seed
// düğmeleri (kapıları sh.missing + karar) çizilecek bir şey bulamaz.
//
// shard < 0 (host shard'a eşlenemedi) dalı da BURADA: v0.10.846 incelemesi
// o dalın katalog kararını tamamen atladığını saptadı — eşlenemeyen bir
// host'taki KALINTI da kalıntıdır, "eşlenemedi" demek onu gizler.
func shardDecision(table, class, since string, shard int, expected []string,
	rs []ReplicaState, engines map[string]string, loss *ReplicaLoss) (rsh ReplicaShard, unseen []string) {
	rsh = ReplicaShard{Shard: shard, Replicas: rs}
	if shard < 0 {
		rsh.Verdict, rsh.Hint = ReplicaUnmapped, "Host system.clusters'taki küme tanımında yok: shard'a eşlenemedi (remote_servers ile hostName() uyuşmuyor)."
	} else {
		var div *ReplicaLoss
		if rsh.Verdict, rsh.Hint, div = replicaVerdict(rs, loss); div != nil {
			rsh.DivergentPartition, rsh.DivergencePct, rsh.DivergentHost = div.Partition, div.Pct, div.Host
		}
		if !catalogSuppressesCoverage(class) {
			var cv, chint string
			rsh.Missing, cv, chint, unseen = shardCoverage(table, expected, rs, engines)
			// v0.10.818 — kapsama kararı yapısaldır; sıralamada daha kötüyse kazanır
			// (farklı ZK yolu = no_replication yine en üstte kalır).
			rsh.Verdict, rsh.Hint = mergeCoverage(rsh.Verdict, rsh.Hint, cv, chint)
		}
	}
	if v, override := catalogShardVerdict(class, len(rs)); override {
		rsh.Verdict, rsh.Hint = v, catalogHint(table, v, since)
		rsh.DivergentPartition, rsh.DivergencePct, rsh.DivergentHost = "", 0, ""
	}
	return rsh, unseen
}

// innerTablePrefix / innerTableHint — v0.10.824 (operatör, test kümesi
// ekran görüntüsü 2026-09-20): shard 1'de bir `.inner_id.<uuid>` satırı bir
// host'ta "Replicated değil (AggregatingMergeTree)", ötekinde "tablo yok"
// çıktı ve kart 818'in `_fix` + ATTACH PARTITION + EXCHANGE TABLES
// merdivenini bastı. Bu merdiven MV iç tablosunda YANLIŞTIR: EXCHANGE
// tabloların uuid'sini TAŞIMAZ, MV DDL'i `TO INNER UUID '<uuid>'` ile eski
// (düz) tabloyu adresler ve oraya yazmaya devam eder — operatör "onardım"
// sanır, kaskad eski tabloya akar. Onarım MV düzeyindedir (820 onarım
// sihirbazı `.inner*` tablolarını zaten reddediyordu; eksik olan metindi).
const (
	innerTablePrefix = ".inner_id."
	innerTableHint   = "MV iç tablosu: ATTACH/EXCHANGE uygulanmaz — MV'yi kanonik DDL ile o host'ta (yeniden) kur; Admin → ClickHouse → MV onarımı kartı bunu tek tıkla yapar"
	// innerOrphanHint — v0.10.830: sahipsiz iç tablo. Yeniden KURULACAK bir
	// MV yok; bu satır kalıcı kırmızıydı ve hiçbir eylem taşımıyordu. Tek
	// doğru reçete o host'ta düşürmek — MV onarımı kartı yapar.
	innerOrphanHint = "Sahipsiz MV iç tablosu: küme genelinde hiçbir view bu uuid'yi adreslemiyor — ATTACH/EXCHANGE de kanonik yeniden kurulum da uygulanmaz. Admin → ClickHouse → MV onarımı kartından temizlenir (yalnız o host'ta düşer)"
)

// isInnerTable — SAF: ad gizli MV iç tablosu mu.
func isInnerTable(name string) bool { return strings.HasPrefix(name, innerTablePrefix) }

// innerTableViews — SAF (v0.10.824): `.inner_id.<uuid>` → view adı eşlemesi.
// v0.10.830'da gövde mv_leftover.go'ya TAŞINDI (mvOwnersByHost): artık
// sınıflandırması ve bu kart AYNI sahip haritasını okur — ikiz harita
// ayrışırdı ve kimse fark etmezdi. Burada yalnız küme geneli düzleştirme.
func innerTableViews(rows []mvTableRow) map[string]string {
	out := map[string]string{}
	for inner, o := range innerTableOwners(rows) {
		out[inner] = o.View
	}
	return out
}

// innerShardHint — SAF (v0.10.824): iç tablo satırında YAPISAL kararların
// ipucunu MV uyarısıyla DEĞİŞTİRİR (eklemez). Ekleme, taban ipucunun
// reçetesiyle ("… ATTACH edip değiştir — runbook.") tek cümlede çelişirdi;
// operatör ilk reçeteyi okur. Etkilenen host listesi kaybolmaz: kart onu
// Replikalar kolonunda sh.missing satırlarında zaten gösterir.
// Iraksama/readonly/oturum kararlarına dokunmaz: SYSTEM SYNC / RESTORE
// REPLICA iç tabloda da doğrudur (uuid değişmez), yanlış olan tablo
// TAKASIDIR.
// v0.10.830 — sahipsiz iç tablo AYRI reçete ister: "MV'yi yeniden kur"
// orada YALAN olur (kurulacak MV yok), satır kalıcı kırmızı kalır.
func innerShardHint(base string, inner, orphan bool, verdict string) string {
	if !inner {
		return base
	}
	switch verdict {
	case ReplicaMissing, ReplicaNotReplicated, ReplicaNoReplication:
		if orphan {
			return innerOrphanHint
		}
		return innerTableHint
	}
	return base
}

// blindHosts — SAF (v0.10.818): is_local sayımı 0 olan host'lar (zero) ve
// küme tanımında hiç satır vermeyen host'lar (absent: remote_servers bu
// küme adını içermiyor) — ikisi de ON CLUSTER DDL'i işlemez.
func blindHosts(roster []string, isLocalCount map[string]uint32) (zero, absent []string) {
	for _, h := range roster {
		n, ok := isLocalCount[h]
		switch {
		case !ok:
			absent = append(absent, h)
		case n == 0:
			zero = append(zero, h)
		}
	}
	sort.Strings(zero)
	sort.Strings(absent)
	return zero, absent
}

// rosterWarnings — SAF (v0.10.818): küme tanımındaki host sayısı vs cevap
// veren (system.one) host sayısı; cevap verip shard'a eşlenemeyenler ayrı
// (kapsama ölçülemedi, "erişilemez" DEĞİL).
func rosterWarnings(defined int, reachable, unmapped []string) []string {
	var out []string
	if len(reachable) < defined {
		out = append(out, fmt.Sprintf("küme tanımında %d host var, %d host cevap verdi — cevap vermeyen host'lar ölçüme girmedi (skip_unavailable_shards); onların tabloları bu kartta görünmez.", defined, len(reachable)))
	}
	if len(unmapped) > 0 {
		out = append(out, fmt.Sprintf("%s: cevap verdi ama shard'a eşlenemedi ({shard} makrosu yok ya da küme tanımıyla uyuşmuyor) — bu host'ların kapsaması ölçülemedi.", strings.Join(unmapped, ", ")))
	}
	return out
}

// shardRefFor — SAF (v0.10.792): hostName() → shard/replika. Öncelik
// system.clusters (host_name YA DA host_address hostName() ile eşleşir);
// eşleşmezse makrolar: {shard} sayısal ise o ("01" → 1), değilse sıralı
// ayrık değerler arasındaki sırası; {replica} yalnız etiket (replika no 0).
// Test ortamı 2026-09-19: küme tanımı IP ile yazılmıştı, hostName() OS adı;
// 791 her satırı "eşlenemedi" gösterdi, makrolar doğruyken.
func shardRefFor(host string, hosts []clusterHostRow, macros map[string]string, macroShards []string) (shard, replica int, via string) {
	for _, h := range hosts {
		if h.Host == host || (h.Addr != "" && h.Addr == host) {
			return h.Shard, h.Replica, "clusters"
		}
	}
	if m, ok := macros["shard"]; ok && strings.TrimSpace(m) != "" {
		m = strings.TrimSpace(m)
		if n, err := strconv.Atoi(strings.TrimLeft(m, "0")); err == nil && n > 0 {
			return n, 0, "macro"
		}
		if m == "0" || strings.Trim(m, "0") == "" {
			return 0, 0, "macro" // "00" gibi: sıfır shard'ı da eşle
		}
		for i, v := range macroShards {
			if v == m {
				return i + 1, 0, "macro"
			}
		}
	}
	return -1, 0, ""
}

// clusterMacrosByHost — küme geneli {shard}/{replica} makroları ve sıralı
// ayrık {shard} değerleri (v0.10.823'te ReplicaConsistency'nin içinden
// çıkarıldı). shardRefFor'un ikinci ve üçüncü girdisi buradan gelir:
// küme tanımı IP ile yazılmışsa hostName() → shard eşlemesinin TEK kaynağı
// makrolardır, ve iki yüzeyin aynı numarayı vermesi şarttır.
func (s *Store) clusterMacrosByHost(ctx context.Context, cluster string) (map[string]map[string]string, []string, error) {
	macrosByHost := map[string]map[string]string{}
	mrows, err := s.conn.Query(ctx, fmt.Sprintf(`
		SELECT hostName(), macro, substitution
		FROM clusterAllReplicas('%s', system.macros)
		SETTINGS max_execution_time = 10, skip_unavailable_shards = 1`, cluster))
	if err != nil {
		return nil, nil, fmt.Errorf("system.macros: %w", err)
	}
	for mrows.Next() {
		var host, macro, sub string
		if err := mrows.Scan(&host, &macro, &sub); err != nil {
			mrows.Close()
			return nil, nil, err
		}
		if macrosByHost[host] == nil {
			macrosByHost[host] = map[string]string{}
		}
		macrosByHost[host][macro] = sub
	}
	mrows.Close()
	if err := mrows.Err(); err != nil {
		return nil, nil, fmt.Errorf("system.macros: %w", err)
	}
	set := map[string]bool{}
	for _, m := range macrosByHost {
		if v := strings.TrimSpace(m["shard"]); v != "" {
			set[v] = true
		}
	}
	macroShards := make([]string, 0, len(set))
	for v := range set {
		macroShards = append(macroShards, v)
	}
	sort.Strings(macroShards)
	return macrosByHost, macroShards, nil
}

// hostShardMap — hostName() → shard numarası (eşlenemeyen host YOK sayılmaz,
// haritaya hiç girmez; çağıran onu -1 sayar). system.clusters + makrolar,
// karar shardRefFor'da (v0.10.792 IP-tanımlı küme dersi).
func (s *Store) hostShardMap(ctx context.Context, cluster string, hosts []string) (map[string]int, error) {
	hostRows, err := s.clusterHostRowsFor(ctx, cluster)
	if err != nil {
		return nil, fmt.Errorf("system.clusters: %w", err)
	}
	macrosByHost, macroShards, err := s.clusterMacrosByHost(ctx, cluster)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int, len(hosts))
	for _, h := range hosts {
		if sh, _, via := shardRefFor(h, hostRows, macrosByHost[h], macroShards); via != "" && sh >= 0 {
			out[h] = sh
		}
	}
	return out, nil
}

// answeringHosts — küme tanımındaki host'lardan şu an cevap verenler
// (hostName()); system.one her host'ta tam bir satır verir.
func (s *Store) answeringHosts(ctx context.Context, cluster string) (map[string]bool, error) {
	orows, err := s.conn.Query(ctx, fmt.Sprintf(`
		SELECT hostName()
		FROM clusterAllReplicas('%s', system.one)
		SETTINGS max_execution_time = 10, skip_unavailable_shards = 1`, cluster))
	if err != nil {
		return nil, fmt.Errorf("system.one: %w", err)
	}
	defer orows.Close()
	out := map[string]bool{}
	for orows.Next() {
		var h string
		if err := orows.Scan(&h); err != nil {
			return nil, err
		}
		out[h] = true
	}
	if err := orows.Err(); err != nil {
		return nil, fmt.Errorf("system.one: %w", err)
	}
	return out, nil
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// ReplicaConsistency — küme geneli rapor. Tek düğümde Cluster boş döner.
func (s *Store) ReplicaConsistency(ctx context.Context) (*ReplicaConsistencyReport, error) {
	out := &ReplicaConsistencyReport{GeneratedAt: time.Now().UnixNano()}
	if !s.clusterMode() {
		return out, nil
	}
	cluster := strings.TrimSpace(s.cfg.ClusterName)
	out.Cluster = cluster
	if err := s.conn.QueryRow(ctx, "SELECT currentDatabase()").Scan(&out.Database); err != nil {
		return nil, fmt.Errorf("currentDatabase: %w", err)
	}
	_ = s.conn.QueryRow(ctx, "SELECT value FROM system.settings WHERE name = 'load_balancing'").Scan(&out.LoadBalancing)

	hostRows, err := s.clusterHostRowsFor(ctx, cluster)
	if err != nil {
		return nil, fmt.Errorf("system.clusters: %w", err)
	}

	// Makrolar — {shard}/{replica} yapılandırması; yol uyuşmazlığının kökü ve
	// system.clusters IP ile yazılmışsa hostName() → shard eşlemesinin kaynağı.
	// v0.10.823: okuma + sıralı ayrık {shard} listesi clusterMacrosByHost'a
	// ÇIKARILDI — ham sayım kartı da aynı eşlemeyi kullanır, iki kopya iki
	// farklı shard numarası üretirdi.
	macrosByHost, macroShards, err := s.clusterMacrosByHost(ctx, cluster)
	if err != nil {
		return nil, err
	}

	// v0.10.818 — erişilebilir roster: system.one her cevap veren host'tan
	// tam bir satır verir (makrosuz host da sayılır); makro rosteriyle birleşir.
	reachableSet, err := s.answeringHosts(ctx, cluster)
	if err != nil {
		return nil, err
	}
	for h := range macrosByHost {
		reachableSet[h] = true
	}
	// hostName() değerleri: cevap veren her düğüm (makrolu ya da makrosuz).
	refOf := map[string][2]int{}
	viaMacro := 0
	hostNames := make([]string, 0, len(reachableSet))
	for h := range reachableSet {
		hostNames = append(hostNames, h)
	}
	sort.Strings(hostNames)
	for _, h := range hostNames {
		sh, rep, via := shardRefFor(h, hostRows, macrosByHost[h], macroShards)
		refOf[h] = [2]int{sh, rep}
		if via == "macro" {
			viaMacro++
		}
		out.Hosts = append(out.Hosts, ReplicaHost{Host: h, Shard: sh, Replica: rep, Macros: macrosByHost[h]})
	}
	if viaMacro > 0 {
		out.Notes = append(out.Notes, fmt.Sprintf("system.clusters host adları hostName() ile uyuşmuyor (küme tanımı IP/başka ad); %d host shard'a {shard} makrosuyla eşlendi, replika numarası bilinmiyor.", viaMacro))
	}
	for _, h := range hostRows {
		if _, ok := refOf[h.Host]; ok {
			continue
		}
		if h.Addr != "" {
			if _, ok := refOf[h.Addr]; ok {
				continue
			}
		}
		// Küme tanımındaki host hiçbir hostName() ile eşleşmedi — makro
		// eşlemesi kapsıyorsa sessiz, kapsamıyorsa görünür kalsın.
		if viaMacro == 0 {
			out.Hosts = append(out.Hosts, ReplicaHost{Host: h.Host, Shard: h.Shard, Replica: h.Replica})
		}
	}

	// v0.10.818 — beklenen host'lar: cevap veren VE shard'a eşlenen host'lar;
	// eşlenemeyenler ayrı uyarı (kapsama ölçülemedi), cevap vermeyenler
	// (küme tanımı sayısı > cevap) ayrı uyarı — ikisi "erişilemez" diye
	// karıştırılmaz.
	expectedByShard := map[int][]string{}
	var unmappedHosts []string
	for _, h := range hostNames {
		if sh := refOf[h][0]; sh >= 0 {
			expectedByShard[sh] = append(expectedByShard[sh], h)
		} else {
			unmappedHosts = append(unmappedHosts, h)
		}
	}
	out.Warnings = append(out.Warnings, rosterWarnings(len(hostRows), hostNames, unmappedHosts)...)
	// v0.10.818 — is_local: her host'un KENDİ küme görünümünde kendini bulması
	// gerekir; bulamayan (0) ya da bu küme adını hiç tanımayan (satır yok) host
	// ON CLUSTER DDL'i işlemez (tablolar eksik / Replicated değil kalır) ve boot
	// bunu null_status_on_timeout ile sessiz geçer.
	lrows, err := s.conn.Query(ctx, fmt.Sprintf(`
		SELECT hostName(), toUInt32(countIf(is_local))
		FROM clusterAllReplicas('%s', system.clusters)
		WHERE cluster = ?
		GROUP BY hostName()
		SETTINGS max_execution_time = 10, skip_unavailable_shards = 1`, cluster), cluster)
	if err != nil {
		out.Notes = append(out.Notes, "is_local denetimi okunamadı: "+err.Error())
	} else {
		isLocal := map[string]uint32{}
		for lrows.Next() {
			var host string
			var n uint32
			if err := lrows.Scan(&host, &n); err != nil {
				lrows.Close()
				return nil, err
			}
			isLocal[host] = n
		}
		lrows.Close()
		if err := lrows.Err(); err != nil {
			out.Notes = append(out.Notes, "is_local denetimi yarıda kesildi: "+err.Error())
		} else {
			zero, absent := blindHosts(hostNames, isLocal)
			if len(zero) > 0 {
				out.Warnings = append(out.Warnings, fmt.Sprintf("%s: küme tanımında kendini is_local görmüyor (remote_servers IP/başka adla yazılmış) — ON CLUSTER DDL bu host'ta UYGULANMAZ; Coremetry'nin boot DDL'i burada tablo yaratmaz/değiştirmez, boot sessiz geçer. Küme tanımını host'un kendi adıyla düzelt.", strings.Join(zero, ", ")))
			}
			if len(absent) > 0 {
				out.Warnings = append(out.Warnings, fmt.Sprintf("%s: küme tanımı (remote_servers) bu host'ta '%s' kümesini içermiyor — ON CLUSTER DDL burada UYGULANMAZ. Küme tanımını her host'a aynı adla yay.", strings.Join(absent, ", "), cluster))
			}
		}
	}

	// v0.10.818 — motor envanteri: hangi host'ta tablo var, Replicated mı.
	// v0.10.824 — AYNI okuma MV kimliğini de taşır (uuid + DDL öneki): iç
	// tablo → view eşlemesi buradan çıkar, ikinci bir küme geneli okuma
	// açılmaz. create_table_query yalnız MV satırlarında taşınır (ham tablo
	// DDL'i kilobaytlarca ve işe yaramaz).
	engineOf := map[string]map[string]string{} // table → host → engine
	var mvRows []mvTableRow                    // v0.10.824 — yalnız engine = 'MaterializedView'
	trows, err := s.conn.Query(ctx, fmt.Sprintf(`
		SELECT hostName(), name, engine, toString(uuid),
		       if(engine = 'MaterializedView', substring(create_table_query, 1, 400), '')
		FROM clusterAllReplicas('%s', system.tables)
		WHERE database = ? AND (engine LIKE '%%MergeTree%%' OR engine = 'MaterializedView')
		SETTINGS max_execution_time = 15, skip_unavailable_shards = 1`, cluster), out.Database)
	if err != nil {
		return nil, fmt.Errorf("system.tables: %w", err)
	}
	for trows.Next() {
		var r mvTableRow
		if err := trows.Scan(&r.Host, &r.Name, &r.Engine, &r.UUID, &r.CreateQuery); err != nil {
			trows.Close()
			return nil, err
		}
		if r.Engine == "MaterializedView" {
			mvRows = append(mvRows, r) // MV NESNESİ tablo satırı değil: kartta listelenmez
			continue
		}
		if engineOf[r.Name] == nil {
			engineOf[r.Name] = map[string]string{}
		}
		engineOf[r.Name][r.Host] = r.Engine
	}
	trows.Close()
	if err := trows.Err(); err != nil {
		return nil, fmt.Errorf("system.tables: %w", err) // yarım envanter = yanlış "tablo yok"
	}
	innerOwners := innerTableOwners(mvRows)
	// v0.10.830 — "sahibi yok" iddiası ancak KÜME TANIMINDAKİ her host cevap
	// verdiyse kurulabilir: bu okuma skip_unavailable_shards taşır, sessizce
	// düşen bir host'un MV satırı eksik gelir ve sahipli bir iç tablo
	// "öksüz" görünürdü. Eksik rosterde Orphan hep false kalır (kart
	// "çözülemedi" der); kesin ölçüm MV onarımı kartındadır.
	ownersComplete := len(hostNames) >= len(hostRows)

	// Replikalar — bu veritabanının TÜM Replicated tabloları.
	rrows, err := s.conn.Query(ctx, fmt.Sprintf(`
		SELECT hostName(), table, zookeeper_path, replica_name,
		       toUInt32(total_replicas), toUInt32(active_replicas),
		       toUInt8(is_readonly), toUInt8(is_session_expired),
		       toUInt64(absolute_delay), toUInt32(queue_size),
		       substring(last_queue_update_exception, 1, 300)
		FROM clusterAllReplicas('%s', system.replicas)
		WHERE database = ?
		ORDER BY table, hostName()
		SETTINGS max_execution_time = 15, skip_unavailable_shards = 1`, cluster), out.Database)
	if err != nil {
		return nil, fmt.Errorf("system.replicas: %w", err)
	}
	byTable := map[string][]ReplicaState{}
	for rrows.Next() {
		var r ReplicaState
		var table string
		var total, active uint32
		var ro, sess uint8
		if err := rrows.Scan(&r.Host, &table, &r.ZKPath, &r.ReplicaName, &total, &active, &ro, &sess, &r.DelayS, &r.Queue, &r.LastException); err != nil {
			rrows.Close()
			return nil, err
		}
		r.TotalReplicas, r.ActiveReplicas = int(total), int(active)
		r.ReadOnly, r.SessionExpired = ro == 1, sess == 1
		r.Rows, r.partSet, r.localTable = map[string]uint64{}, map[string]uint64{}, table
		if ref, ok := refOf[r.Host]; ok {
			r.Shard, r.ReplicaNum = ref[0], ref[1]
		} else {
			sh, rep, _ := shardRefFor(r.Host, hostRows, nil, nil)
			r.Shard, r.ReplicaNum = sh, rep
		}
		byTable[table] = append(byTable[table], r)
	}
	rrows.Close()
	if err := rrows.Err(); err != nil {
		return nil, err
	}

	// Parçalar — partition başına aktif satır ve parça listesinin parmak izi.
	prows, err := s.conn.Query(ctx, fmt.Sprintf(`
		SELECT hostName(), table, partition, sum(rows), groupBitXor(cityHash64(name, rows))
		FROM clusterAllReplicas('%s', system.parts)
		WHERE database = ? AND active
		GROUP BY hostName(), table, partition
		SETTINGS max_execution_time = 15, skip_unavailable_shards = 1`, cluster), out.Database)
	if err != nil {
		return nil, fmt.Errorf("system.parts: %w", err)
	}
	for prows.Next() {
		var host, table, partition string
		var rows, fp uint64
		if err := prows.Scan(&host, &table, &partition, &rows, &fp); err != nil {
			prows.Close()
			return nil, err
		}
		rs := byTable[table]
		for i := range rs {
			if rs[i].Host == host {
				rs[i].Rows[partition] += rows
				rs[i].TotalRows += rows
				rs[i].partSet[partition] = fp
			}
		}
	}
	prows.Close()
	if err := prows.Err(); err != nil {
		return nil, fmt.Errorf("system.parts: %w", err) // yarım okuma = sahte fark
	}

	// v0.10.2434 — host başına kurulmuş MV'lerin farklı adlı iç tabloları tek
	// satırda (sahip view / ZK yolu); parça sayımından SONRA (sayım adla eşler).
	out.Notes = append(out.Notes, innerAliasNotes(mergeInnerAliases(byTable, engineOf, innerOwners), innerOwners)...)

	// Replika farkı: yalnız kapanmış ve parça listesi farklı partition'lar için
	// ikinci okuma (replica_divergence.go).
	loss := s.replicaLosses(ctx, cluster, out.Database, byTable)
	out.LossError, out.LossUnjudged, out.LossSmall = loss.err, loss.unjudged, loss.small
	out.Notes = append(out.Notes, loss.notes...)

	// v0.10.965 — state tablolarının ZK yolu hükmü: aynı okumalardan, SAF.
	out.StatePaths = statePathCheckFor(byTable, engineOf, hostNames, len(hostRows), s.zkPrefix())

	// Grupla + karar. v0.10.818: hiçbir host'ta Replicated olmayan MergeTree
	// tabloları da listeye girer (engineOf'tan) — eskiden kart onları hiç
	// görmüyordu (spans_local tamamen düz MergeTree olsa sessizdi).
	tableSet := map[string]bool{}
	for t := range byTable {
		tableSet[t] = true
	}
	for t := range engineOf {
		tableSet[t] = true
	}
	tables := make([]string, 0, len(tableSet))
	for t := range tableSet {
		tables = append(tables, t)
	}
	sort.Strings(tables)
	// v0.10.846 — ürün kataloğu bir KEZ kurulur (kanonik boot DDL'i +
	// gömülü migration'lar). nil dönerse (migrate koşmamış / gömülü dosyalar
	// okunamamış) sınıflandırma KAPALI kalır: yanlış bir "yönetmiyoruz"
	// kararı gerçek bir eksik replikayı gizlerdi (table_catalog.go).
	managedTables := s.productTableNames()
	var unmanagedSeen []string
	for _, t := range tables {
		byShard := map[int][]ReplicaState{}
		for _, r := range byTable[t] {
			byShard[r.Shard] = append(byShard[r.Shard], r)
		}
		// Kapsama: tablonun bulunduğu (Replicated ya da düz) her host'un shard'ı
		// ve kayıtlı replikaların shard'ları birlikte.
		shardSet := map[int]bool{}
		for sh := range byShard {
			shardSet[sh] = true
		}
		for h := range engineOf[t] {
			if ref, ok := refOf[h]; ok && ref[0] >= 0 {
				shardSet[ref[0]] = true
			}
		}
		// v0.10.818 — bütün bir shard'da tablo yoksa (DDL o shard'ın iki host'unda
		// da atlanmış) hiçbir okuma satır vermez; beklenen shard'lar da gezilir.
		for sh := range expectedByShard {
			shardSet[sh] = true
		}
		shards := make([]int, 0, len(shardSet))
		for sh := range shardSet {
			shards = append(shards, sh)
		}
		sort.Ints(shards)
		tbl := ReplicaTable{Table: t}
		if stateProbeTable(t) {
			tbl.StatePath = statePathKind(byTable[t], s.zkPrefix(), t) // v0.10.965
		}
		// v0.10.846 — ürün bu tabloyu yönetiyor mu? Karar shard'lardan ÖNCE
		// verilir, çünkü kapsama ölçüsünün koşup koşmayacağını o belirler.
		tbl.Catalog, tbl.RemovedSince = catalogVerdictFor(t, managedTables)
		if tbl.Catalog == ReplicaUnmanaged {
			unmanagedSeen = append(unmanagedSeen, t)
		}
		// v0.10.846 — "İlk replikayı kur" ÖLÇÜLMÜŞ cevap: sihirbazın bu ad
		// için kanonik tanımı var mı? Katalog dışı satırda sormuyoruz bile
		// (o satırda düğme zaten çizilmez) — bedava değil, katalog üzerinde
		// regex koşuyor.
		// catalogInnerName (GENİŞ `.inner` öneki) bilerek: Ordinary motorlu
		// bir veritabanında iç tablo `.inner.<view>` olur ve dar `.inner_id.`
		// biçimiyle eşleşmezdi — sihirbaz orada kanonik tanım aramaya kalkardı.
		if tbl.Catalog == "" && !catalogInnerName(t) {
			_, serr := s.seedCanonicalArgs(t)
			tbl.Seedable = serr == nil
		}
		// v0.10.824 — iç tablo satırı: FE runbook'u tablo merdivenine değil MV
		// onarımına yollasın diye view adı (çözülebildiyse) satırda taşınır.
		if isInnerTable(t) {
			o := innerOwners[t]
			tbl.Inner, tbl.View, tbl.ViewHosts = true, o.View, o.Hosts
			tbl.Orphan = o.View == "" && ownersComplete
		}
		var verdicts []string
		for _, sh := range shards {
			rs := byShard[sh]
			if rs == nil {
				rs = []ReplicaState{} // JSON `[]` — FE sh.replicas[0]/map null'da patlamasın
			}
			sort.Slice(rs, func(i, j int) bool { return rs[i].Host < rs[j].Host })
			for i := range rs {
				rs[i].Engine = engineOf[t][rs[i].Host] // v0.10.818 — runbook aynı aileyi kurar
			}
			// v0.10.846 — ölçüm + kapsama + katalog kararı (ve eşlenemeyen
			// host dalı) tek SAF gövdede: shardDecision. Katalog dışı
			// tabloda kapsama HİÇ koşmaz.
			rsh, unseen := shardDecision(t, tbl.Catalog, tbl.RemovedSince, sh, expectedByShard[sh], rs, engineOf[t], loss.byShard[divergeKey{t, sh}])
			if len(unseen) > 0 {
				out.Notes = append(out.Notes, fmt.Sprintf("%s · shard %d: %s Replicated ama system.replicas satırı yok (iki okuma arasında yaratıldı ya da o host replicas okumasında atlandı) — yeniden ölç; sürüyorsa SYSTEM RESTART REPLICA.", t, sh, strings.Join(unseen, ", ")))
			}
			// v0.10.824 — yapısal kararda iç tabloya tablo merdiveni yazılmaz.
			rsh.Hint = innerShardHint(rsh.Hint, tbl.Inner, tbl.Orphan, rsh.Verdict)
			verdicts = append(verdicts, rsh.Verdict)
			tbl.Shards = append(tbl.Shards, rsh)
		}
		tbl.Verdict = worstVerdict(verdicts)
		out.Tables = append(out.Tables, tbl)
	}
	// v0.10.846 — katalog dışı sayılan adlar NOT olarak yazılır. Bu karar bir
	// ölçüyü (kapsama) KAPATIYOR: yanlış bir "yönetmiyoruz" gerçek bir eksik
	// replikayı gizlerdi, o yüzden görünmez kalmamalı — operatör listede
	// ürünün bir tablosunu görürse katalog eksiktir ve bu bir hatadır.
	if len(unmanagedSeen) > 0 {
		out.Notes = append(out.Notes, fmt.Sprintf("%s: ürün kataloğunda yok (Coremetry yönetmiyor) — kapsama ölçüsü bu tablolarda koşmadı, satırlarında onarım önerilmez. Listede ürünün bir tablosunu görüyorsan bunu bildir.", strings.Join(unmanagedSeen, ", ")))
	}
	if out.LoadBalancing == "random" || out.LoadBalancing == "" {
		out.Notes = append(out.Notes, "load_balancing=random: her Distributed sorgu shard başına rastgele replika seçer; replikalar ıraksamışsa sonuç okumadan okumaya değişir.")
	}
	return out, nil
}
