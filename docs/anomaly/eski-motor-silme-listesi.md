# Eski Problem motoru: silme listesi (karar 8)

**Bugün hiçbir şey silinmedi.** Yeni motor `on` kipinde 30 gün sorunsuz koşunca, operatörün ayrı onayıyla silinir. 30 gün dolmadan silinirse geri dönüş (`on` → `shadow`) eski motoru bulamaz.
Veri silinmez: `problems`, `anomaly_events`, `root_cause_hypotheses`, `ml_events` tabloları ve eski satırlar kalır, okuma yolları çalışır. Hatalar sayfası listede yok.
Liste kod okunarak çıkarıldı; silme denenmedi. Her sıra ayrı sürüm olur ve başlamadan önce çağıranlar yeniden aranır.

## Silinecekler (bu sırayla)
| Sıra | Ne | Dosyalar | Ayar anahtarı | Bağlı olduğu |
|---|---|---|---|---|
| 1 | Kapalı yerleşik kurallar | `evaluator/builtins_default_off.go`, `evaluator.go` `seedBuiltinRules` | `builtin_rules_default_off` | Açık bırakılmış yerleşik kural varsa önce operatöre sorulur |
| 2 | Yaygın yavaşlama | `evaluator/service_slowdown.go`, `chstore/service_slowdown.go` | `anomaly_sensitivity` içindeki alanı | `svc_breadth` ayrıdır, kalır |
| 3 | Anomaliden Problem'e terfi | `evaluator.go` `promoteStrongAnomalies`, `resolveClearedAnomalyPromotions`; `evaluator/promotion_shortfall.go`, `anomaly_subject_group.go`, `anomaly_subject_sweep.go` | `anomaly_promotion` | 4'ten önce: terfi, anomali olaylarını okur |
| 4 | Eski anomali döngüsü (`anomaly:<servis>:*`), küme (`anomaly-cluster:<servis>`), özneler | `anomaly/anomaly.go` döngüsü, `clustering.go`, `error_ramp.go`, `batch_load.go`, `subjects*.go` | `anomaly_tracked`, `anomaly_sensitivity`in artan kısmı | Çekirdek işlevler kalır, aşağıya bak |
| 5 | ML'in kendi Problem açması | `ml/group_gate.go`, `group_live.go`, `publish_gate*.go`; `svc_error_rate`, `svc_response_time` içindeki Problem yazımı | yok (`ml` ayarı kalır) | Dedektörün `ml_events` yazımı kalır. `anomaly-auto:svc:` ve `group:` satırı artık açılmaz |
| 6 | Graf ile birleştirme | `evaluator/problem_graph*.go`, `problem_merge.go`, `chstore/problem_graph_*.go`, `api/inbox_graph_fold.go` | `problem_graph_merge`, `problem_graph_shadow` | 5'ten sonra. Listenin "küme" satırı ve üye açılımı kalkar: işlev kaybı, ayrıca sorulur |
| 7 | Hipotez puanlaması | `anomaly/rootcause_*.go`, `fusion.go`, `correlator/` | yok | En pahalı sıra. Okuyanlar: kök neden paneli, CoSRE, MCP araçları, AI SRE, olay raporu taslağı, bildirim metni, Oracle zenginleştirme. Önce hepsi yeni motorun kök nedenine bağlanır |
| 8 | Incident artıkları | `chstore/incident*.go`, `incidents_settings.go`, `api/inbox_incident_fold.go`, `inbox_incidents_retired.go`, `incidents_gone.go`, `notify/incident_alert.go` | incident ana anahtarı | `incident_cases.go` **kalır** (CoSRE ve AI SRE öğrenmesi okur). `incidents_gone.go` kabuk bayraklarını da taşır, bayraklar başka dosyaya geçer |

## Kalacaklar
- **Yeni motorun okuduğu kaynaklar.** Silinirse yeni motor o arızayı göremez: ML dedektörlerinin `ml_events` yazımı (yayılım, uç nokta süresi, trace hatası, pod, JVM, havuz, ES log dedektörleri), `db-health`, `db-capacity`, `db-slow-stmt`, `runtime:*`, `monitor:*`, dış kaynak serileri, host diski ve servisi, IIS havuzu, `exception-storm`, `exception:shared-dependency`, `exception:fatal-infrastructure`.
- **Yeni motorun dokunmadıkları:** kullanıcı kuralları, ES log kuralları, watcher, SLO, `self-*`. Yaşla yükseltme (`problem_escalation`) kullanıcı kuralları için gerekir.
- **Eski dosyada duran ortak parçalar:** `evaluateAnomaly` ve `verdict.go` (dış kaynak serileri, açıklama), `medianMAD` (heap bandı), `anomaly/red_vm_*.go` (yeni motorun VM okuyucusu), `anomaly_sensitivity`in dış kaynak, heap, host ve Oracle önizlemesinin okuduğu alanları.
- **Anomaliler sayfası**, exception grupları ve kendi bildirimleri, bakım, susturma ve bildirim politikası.

## Silmeden önce bakılacaklar
1. `on` kipinde 30 gün kesintisiz: Ayarlar → Problem motoru.
2. Eski motorun açıp yenisinin açmadığı P1 kalmamış olmalı.
3. 30 gün içinde `shadow`a dönüş olmadı; olduysa süre baştan sayılır.
