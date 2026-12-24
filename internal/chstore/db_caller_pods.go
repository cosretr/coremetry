package chstore

// db_caller_pods.go — v0.10.2693: /database "çağıranlar" satırındaki pod'un
// kimliği (cluster + namespace), pod sayfasına bağlanabilsin diye.
//
// Neden ayrı okuma: db_caller_summary_5m yalnız (service, host_name) taşır;
// MV'ye iki boyut eklemek satır sayısını ve şemayı büyütürdü. Aynı bilgi
// entity_seen_5m'de hazır ve servis listesi ORDER BY önekine oturur.
//
// Kural: çift tek bir (cluster, namespace) gösteriyorsa yazılır; hiç yoksa
// (VM hostu, namespace basmayan collector) ya da birden çoksa boş kalır ve
// ekranda pod adı düz metin durur — yanlış pod'a bağlantı verilmez. Boş
// cluster / namespace satırları da okunur: aynı adlı pod ikinci bir cluster'da
// namespace basmadan duruyorsa çift "tek" görünmemeli.

import (
	"context"
	"log"
	"time"
)

const dbCallerPodsMax = 500

type callerPodLoc struct{ service, pod, cluster, namespace string }

// dbCallerPodsSQL — SAF: servis öneki, zaman sınırı, LIMIT, max_execution_time.
func dbCallerPodsSQL() string {
	return `SELECT service_name, k8s_pod, cluster, k8s_namespace
	FROM entity_seen_5m
	WHERE service_name IN (?) AND k8s_pod IN (?)
	  AND time_bucket >= toStartOfFiveMinute(?) AND time_bucket <= ?
	GROUP BY service_name, k8s_pod, cluster, k8s_namespace
	LIMIT 2000
	SETTINGS max_execution_time = 5`
}

// singleCallerPodLoc — SAF: bütün satırlar aynı, dolu cluster'da ve dolu
// namespace'ler tekse o konum. Aynı cluster'da namespace'siz satır (attribute'u
// eksik basan SDK) konumu bozmaz; cluster'sız satır bozar: nerede olduğu belirsiz.
func singleCallerPodLoc(locs []callerPodLoc) (callerPodLoc, bool) {
	var out callerPodLoc
	for i, l := range locs {
		if l.cluster == "" || (i > 0 && l.cluster != out.cluster) {
			return callerPodLoc{}, false
		}
		if l.namespace != "" && out.namespace != "" && l.namespace != out.namespace {
			return callerPodLoc{}, false
		}
		ns := out.namespace
		if ns == "" {
			ns = l.namespace
		}
		out = l
		out.namespace = ns
	}
	return out, out.namespace != ""
}

// applyCallerPodLocs — SAF: yalnız tek anlamlı (service, pod) çifti dolar.
func applyCallerPodLocs(callers []DBCallerBreakdown, locs []callerPodLoc) {
	type key struct{ service, pod string }
	byKey := map[key][]callerPodLoc{}
	for _, l := range locs {
		k := key{l.service, l.pod}
		byKey[k] = append(byKey[k], l)
	}
	for i := range callers {
		if l, ok := singleCallerPodLoc(byKey[key{callers[i].Service, callers[i].Pod}]); ok {
			callers[i].Cluster, callers[i].Namespace = l.cluster, l.namespace
		}
	}
}

// AttachDBCallerPods — en iyi çaba: okuma düşerse satırlar olduğu gibi kalır
// (bağlantısız ad), sayfanın sayıları etkilenmez.
func (s *Store) AttachDBCallerPods(ctx context.Context, callers []DBCallerBreakdown, from, to time.Time) {
	services := distinctCallerServices(callers)
	seen := map[string]bool{}
	pods := make([]string, 0, len(callers))
	for _, c := range callers {
		if c.Pod != "" && !seen[c.Pod] && len(pods) < dbCallerPodsMax {
			seen[c.Pod] = true
			pods = append(pods, c.Pod)
		}
	}
	if len(services) == 0 || len(pods) == 0 {
		return
	}
	rows, err := s.conn.Query(ctx, dbCallerPodsSQL(), services, pods, from, to)
	if err != nil {
		log.Printf("[db-detail] caller pod identity: %v", err)
		return
	}
	defer rows.Close()
	var locs []callerPodLoc
	for rows.Next() {
		var l callerPodLoc
		if err := rows.Scan(&l.service, &l.pod, &l.cluster, &l.namespace); err != nil {
			log.Printf("[db-detail] caller pod identity scan: %v", err)
			return
		}
		locs = append(locs, l)
	}
	// Yarım okuma "tek" görünen çifti yanlış bağlayabilir: hata varsa hiç yazma.
	if err := rows.Err(); err != nil {
		log.Printf("[db-detail] caller pod identity: %v", err)
		return
	}
	applyCallerPodLocs(callers, locs)
}
