package chstore

// ddl_host_probe.go — v0.10.2631 (operator-reported, test ortamı).
//
// Bir düğümün açılış DDL işçisi başlamamışsa (ddl_worker_down.go) o düğüm
// BAŞLATICI olarak hiçbir ON CLUSTER sorgusunu kuyruğa koyamaz; küme adına
// DDL'i diğer düğümlerden biri hâlâ başlatabilir. Setup ve ana bağlantı
// host'ları sırayla denediği için bozuk düğüm listede ilk sıradaysa her
// açılış aynı kod 722'ye çarpıp pod dönüp duruyordu.
//
// Çare yalnız o hata görüldüğünde devreye girer: host'lar tek tek sondalanır,
// DDL işçisi düşük olanlar DDL taşıyan bağlantıların listesinden çıkarılır.
// Okuma ve ingest havuzları dokunulmaz (o düğüm okuma / yazmaya cevap verir).
// 722 yoksa hiçbir şey değişmez: aynı host listesi, aynı sıra.
//
// SINIR: sağlam başlatıcıdan giden ON CLUSTER DDL bozuk düğümde uygulanmaz
// (işçisi yok); her ifade o düğümü ddlTaskTimeoutSeconds kadar bekler ve
// null_status_on_timeout ile döner. Düğüm onarılınca kuyruğu kendi işler.

// ddlProbeTaskTimeoutSeconds — sonda ifadesinin dağıtık DDL bekleme bütçesi.
// Sonda yalnız "bu host DDL başlatabiliyor mu" sorusunu sorar; 722 kuyruğa
// yazmadan ÖNCE atılır, sağlam host ise en çok bu kadar bekleyip döner.
const ddlProbeTaskTimeoutSeconds = 2

// pickDDLHosts — SAF: host listesi + host başına sonda → DDL başlatabilecek
// host'lar. Sonda nil ya da "kuyruğa alındı" (kod 159) ise host DOĞRULANMIŞ;
// ddlWorkerDown ise düşük (listeden çıkar); başka hata (erişilemiyor vb.)
// bilinmiyor — listede kalır ama doğrulanmışların ARKASINDA (sürücü
// erişilemeyen host'u zaten atlar; bugünkü davranış). Doğrulanmışlar kendi
// aralarında yapılandırma sırasını korur.
//
// ok=false: hiçbir host doğrulanamadı — çağıran listeyi DEĞİŞTİRMEZ, bugünkü
// hata + yeniden deneme yolunda kalır.
func pickDDLHosts(hosts []string, probe func(host string) error) (usable, down []string, ok bool) {
	var unknown []string
	for _, h := range hosts {
		err := probe(h)
		switch {
		case err == nil || isDistributedDDLQueued(err):
			usable = append(usable, h)
		case ddlWorkerDown(err):
			down = append(down, h)
		default:
			unknown = append(unknown, h)
		}
	}
	if len(usable) == 0 {
		return nil, down, false
	}
	return append(usable, unknown...), down, true
}
