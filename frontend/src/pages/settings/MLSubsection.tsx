// MLSubsection — Settings › Anomaly › "Log ML" (dilim 0; operatör
// 2026-10-31). Ana anahtar (kapalıyken ES'e sorgu yok), dedektör başına
// anahtar, temel eşikler. v0.10.2067: dedektör başına "Problem'e terfi"
// anahtarı kalktı — Problem'i yalnız anomali grubu açar. Hepsi varsayılan KAPALI. Blob bir sonraki tikte okunur (restart yok);
// PUT audit'e eski/yeni değerle düşer (sunucu).
import { useContext, useEffect, useState } from 'react';
import { uiT } from '@/lib/i18n';
import { Spinner } from '@/components/Spinner';
import { Button } from '@/components/shadcn/button';
import { Field, CheckboxField, SelectField } from '@/components/coremetry/Field';
import { ActionRow } from '@/components/coremetry/ActionRow';
import { api } from '@/lib/api';
import type { MLConfig, MLGatesMode, MLQuality, MLMetricSource, MLPrecisionMode, MLPrecisionView } from '@/lib/types';
import { ConfirmCtx } from '@/components/coremetry/Confirm/context';
import { MLPrecisionShadowSettings, PrecisionBadge, PrecisionOnConfirmBody } from './MLPrecisionShadowSettings';
import { precisionOnTransition } from '@/components/coremetry/anomalies/mlPrecisionShadow';
import { FlashBox, humanize } from './shared';
import { MLBaselineSections } from './MLBaselineSections';
import { MLRecommendedCard } from './MLRecommendedCard';
import { metricSourceLabel, shadowScoreLine } from './mlMetricSource';

export const ML_LOG_DETECTORS: { id: string; label: string; hint: string }[] = [
  { id: 'log_volume', label: 'Log hacmi', hint: 'Servis × seviye hacmi, mevsimsel median+MAD, iki yönlü' },
  { id: 'error_rate', label: 'Hata oranı', hint: 'Error seviyesi sayısı, yalnız yukarı, mevsimsel' },
  { id: 'service_silent', label: 'Servis sustu', hint: 'Beklenen hacim varken log gelmiyor' },
  { id: 'template_spike', label: 'Şablon spike', hint: 'Şablon ailesinin ES\'te gerçek sayımı kendi tabanının üstüne çıktı (tik başına 1 istek, ≤100 aile)' },
  { id: 'rare_template', label: 'Nadir şablon', hint: 'Taban günlerinde hiç görülmeyen şablon ailesi belirdi (yeni aileye bir kez geçmiş sayımı)' },
  { id: 'new_template', label: 'Yeni log kalıbı', hint: 'Drain kalıbı ilk kez görüldü (en az 20 satır; batch serviste yalnız ERROR). Eski "yeni log kalıbı" kararının aynısı, ES isteği yok' },
  { id: 'rare_error_code', label: 'Nadir hata kodu', hint: 'Serviste 14 gündür görülmemiş kod' },
  { id: 'pod_outlier', label: 'Aykırı pod', hint: 'Aynı servisin pod\'ları arasında hata sayısı sapması' },
  { id: 'change_point', label: 'Kırılma noktası', hint: 'CUSUM; ±15 dk içinde rollout varsa eşlenir' },
];
export const ML_TRACE_DETECTORS: { id: string; label: string; hint: string }[] = [
  { id: 'op_latency', label: 'Endpoint gecikmesi', hint: 'Servis × endpoint: p95 (en az 100 ms) ve yavaş istek oranı, tek olay; mevsimsel, yukarı (VM RED)' },
  { id: 'op_error_rate', label: 'Endpoint hata oranı', hint: 'Servis × endpoint hata oranı, yukarı' },
  { id: 'throughput_drop', label: 'Trafik düşüşü', hint: 'Endpoint çağrı sayısı tabanın altına düştü' },
  { id: 'dependency_latency', label: 'Bağımlılık gecikmesi', hint: 'VM client histogramları: HTTP/DB/messaging hedefi bazında p95 (rollup yok — tail sampling)' },
  // v0.10.2063 — Davis S2: oran VM'den; CH özet tabloları örneklenmiş (başarılı %5) olduğu için kullanılmaz.
  { id: 'dependency_error_rate', label: 'Bağımlılık hata oranı', hint: 'VM DB/messaging client histogramları: çağıran × hedef hata oranı (error_type etiketi); etiket yoksa "ölçülemedi"' },
  // v0.10.2077 — spec-ml-service-level dilim 1: eski "servis hata oranı" anomalisinin ML karşılığı; span'ler örneklendiği için yalnız VM.
  { id: 'svc_error_rate', label: 'Servis hata oranı', hint: 'VM sunucu RED (HTTP/gRPC), 1 dakikalık örnek: son 5 dakikanın en az 3\'ünde hata oranı en az %1, normalin en az 1,5 katı ve 1 puan üstü; dakikada en az 10 istek. Tek başına Problem açar. Tik başına aile başına 2 ek sorgu' },
  // v0.10.2385 — etki olayı I4: servis düzeyi yanıt süresi (Davis "response time degradation"); varsayılan açık.
  { id: 'svc_response_time', label: 'Servis yanıt süresi', hint: 'VM sunucu RED (HTTP/gRPC), 1 dakikalık örnek: son 5 dakikanın en az 3\'ünde medyan normalin en az 1,5 katı ve 100 ms üstü, ya da en yavaş %10 normalin en az 2 katı ve 1 sn üstü; dakikada en az 10 istek; aynı 5 dakikanın toplu (havuz) değeri de eşiğin üstünde. Açık Problem yalnız aynı koşulla sürer. Tek başına Problem açar. Dakikada aile başına 1, tik başına 1 ek bucket sorgusu; taban oluşana dek sessiz' },
  // v0.10.2474 — uç nokta etki olayı: büyük serviste tek bozuk uç nokta servis eşiğini aşmasa da Problem; varsayılan açık.
  { id: 'endpoint_impact', label: 'Uç nokta etkisi', hint: 'VM sunucu RED (HTTP/gRPC), servis × uç nokta, 1 dakikalık örnek: servis kuralıyla aynı (son 5 dakikanın en az 3\'ünde hata oranı en az %1, normalin 1,5 katı ve 1 puan üstü; ya da medyan normalin 1,5 katı ve 100 ms üstü; ya da en yavaş %10 normalin 2 katı ve 1 sn üstü; dakikada en az 10 istek). Yalnız taban trafiği dakikada en az 10 istek olan, servis başına en çok 10, toplam en çok 2.000 uç nokta. Servisin tek Problem\'ine üye olur, açık Problem yoksa uç noktayı adlandırarak açar. Dakikada aile başına 3, tik başına 1 ek sorgu; yanıt süresi tabanı oluşana dek yalnız hata oranı' },
  { id: 'endpoint_tail', label: 'Uç nokta yavaş istek / 4xx (gölge)', hint: 'GÖLGE — Problem açmaz, bildirim göndermez; olay Anomaliler\'de görünür. VM HTTP sunucu histogramı, servis × uç nokta, 1 dakikalık örnek: son 5 dakikanın en az 3\'ünde ve 5 dakikalık havuzda yavaş istek payı (Yavaş istek eşiğini aşan) en az %2, normalin 3 katı ve 2 puan üstü; ya da 4xx payı (404 hariç) en az %5, normalin 3 katı ve 5 puan üstü; dakikada en az 10 istek, pencerede en az 30 etkilenen istek. İhlali olan her uç nokta aday (ilk-10 sınırı yok). Tik başına HTTP ailesi başına 3 aralık + 1 taban sorgusu; 4xx tabanı oluşana dek yalnız mutlak eşik.' },
  { id: 'svc_downstream_error', label: 'Downstream hata oranı (gölge)', hint: 'GÖLGE — Problem açmaz, bildirim göndermez; olay Anomaliler\'de görünür. Collector spanmetrics CLIENT span\'leri (örneklemeden önce sayılır), servis başına dakikalık hata çağrısı / toplam çağrı; servis hata oranıyla aynı etki kuralı (son 5 dakikanın 3\'ü, dakikada en az 10 çağrı) ve kendi 5 dakikalık tabanı. Tik başına 1 aralık sorgusu; taban oluşana dek sessiz.' },
  // v0.10.2086 — dilim 2: eski "yaygın yavaşlama" Problem'inin ML karşılığı; yeni sorgu yok.
  { id: 'svc_breadth', label: 'Yaygın yavaşlama', hint: 'Aynı serviste en az 3 endpoint birlikte yavaşladı (her biri p95 en az 1 sn ve normalin en az 2 katı), 10 dk sürdü; batch servisler hariç. Endpoint gecikmesi olaylarından türetilir' },
  { id: 'trace_pod_outlier', label: 'Aykırı pod (trace)', hint: 'VM server RED, pod etiketi varsa: pod\'lar arasında hata oranı / p95 sapması' },
  { id: 'trace_change_point', label: 'Kırılma (trace)', hint: 'CUSUM + rollout eşleştirmesi' },
  // v0.10.2018 — T-err: hata span'leri örneklenmediği için sayı CH'de tam; oran DEĞİL.
  { id: 'trace_error_count', label: 'Operasyon hata sayısı', hint: 'ClickHouse spanmetrics_1m: servis × operasyon (server/consumer) hata span sayısı kendi tabanının üstüne çıktı; oran hesaplanmaz' },
];
export const ML_METRIC_DETECTORS: { id: string; label: string; hint: string }[] = [
  { id: 'metric_jvm', label: 'JVM', hint: 'Heap, GC, thread (servis düzeyi; Thanos\'ta cluster başına)' },
  { id: 'metric_pool', label: 'Connection pool', hint: 'Havuz kullanımı, bekleme' },
  { id: 'metric_kafka', label: 'Kafka', hint: 'Consumer lag servis × topic (servis başına en çok 20 topic), 1 dakikalık örnek: son 5 dakikanın en az 3\'ünde lag en az 1.000 kayıt ve normalin en az 2 katı; tek başına Problem açar (Thanos kaynaklı lag eski 5 dakikalık kuralda). Throttle' },
  { id: 'metric_http_client', label: 'HTTP client', hint: 'Dış çağrı p95, 5xx oranı' },
  { id: 'metric_k8s', label: 'Kubernetes', hint: 'CPU, bellek, restart (pod → servis toplanır)' },
  // v0.10.2476 — tek güçlü altyapı olayı (aile değil, ifadesi yok); varsayılan açık.
  { id: 'pod_oom', label: 'OOMKilled pod', hint: 'Remote Cluster kube-state-metrics: restart sayacı son tikte arttı VE son sonlanma nedeni OOMKilled (neden tek başına tetiklemez). İş yükü başına tek olay (pod → iş yükü → servis entity modelinden), servisin tek Problem\'ine üye olur, açık Problem yoksa açar. P2; 30 dk\'da en az 3 kill ya da en az 2 pod\'lu iş yükünde pod\'ların en az yarısı 15 dk\'da → P1 (tek replika yalnız tekrarla). Cluster başına tik başına 1 anlık sorgu, kill varsa +1' },
  // v0.10.2515 — belleği düzenli artan pod (OOM öncesi); varsayılan açık. Eşikler ml.memLeak.
  { id: 'pod_mem_leak', label: 'Bellek sızıntısı (pod)', hint: 'Remote Cluster container working set: 6 saatte en az %20 ve 100 MiB büyüyen, restart etmemiş pod; doğrusal uyum R² ≥ 0,85, üçte birler artan, son üçte bir hâlâ yükseliyor, tek basamak değil; art arda 2 değerlendirme (15 dk). Limit var ve limite ≤ 24 sa ya da limitin ≥ %80\'i dolu → Problem (P3; ≤ 2 sa ya da ≥ %90 → P2; asla P1), aksi sinyal. Cluster başına en çok 10 Problem. Cluster başına değerlendirmede 1 anlık + aday varsa 1 aralık sorgusu' },
  // Uzun süren CPU throttle (spec 2026-12-05); varsayılan açık; dilim 2 (2026-12-18) kip ayarı, varsayılan Problem.
  { id: 'pod_cpu_throttle', label: 'CPU throttle (pod)', hint: 'Remote Cluster cAdvisor CFS: throttle oranı (kısılan / toplam periyot) container başına, pod değeri en kötü container; son 30 dakikanın en az 25\'inde %50 ve üstü. Öncelik P3; 2 saat %90 ve üstü → P2; asla P1. Servisin hata / gecikme Problem\'i varsa ona üye olur (neden), yoksa Problem\'i tek başına açar. Pod → iş yükü → servis entity modelinden; sahipsiz ve altyapı pod\'ları atlanır. 15 dakikada bir, cluster başına 1 anlık + ihlalci varsa 1 aralık sorgusu, en çok 200 pod' },
];

// v0.10.2517 — bellek sızıntısı kipi (operatör kararı: önce sinyal; alan yok = signal).
const MEMLEAK_MODE: { label: string; hint: string; options: { value: 'signal' | 'problem'; label: string }[] }[] = [
  { label: 'Kip', hint: 'Sinyal: yalnız Sinyaller sekmesine yazılır, Problem ve bildirim yok; satırda ne olurdu (Problem olurdu P3/P2 ya da sinyal kalırdı) görünür. Problem: kurala uyan iş yükü servis Problem\'i açar ve diğer servis Problem\'leri gibi bildirim gönderir.',
    options: [{ value: 'signal', label: 'Sinyal (varsayılan)' }, { value: 'problem', label: 'Problem' }] },
];

// CPU throttle dilim 2 — kip (operatör onayı 2026-12-18: alan yok = problem). Yalnız-sinyalin
// kayıtlı değeri 'signal_only': dilim 1'in zorla yazdığı 'signal' sunucuda problem'e döner.
const THROTTLE_MODE: { label: string; hint: string; options: { value: 'signal_only' | 'problem'; label: string }[] }[] = [
  { label: 'Kip', hint: 'Sinyal: yalnız Sinyaller sekmesine yazılır, Problem ve bildirim yok; satırda ne olurdu (Problem olurdu P3/P2) görünür. Problem: kurala uyan iş yükü servis Problem\'ine girer ve diğer servis Problem\'leri gibi bildirim gönderir.',
    options: [{ value: 'signal_only', label: 'Sinyal' }, { value: 'problem', label: 'Problem (varsayılan)' }] },
];

const H3 = 'mt-4 mb-1 text-[length:var(--fs-md)] font-semibold';
const ML_DETECTOR_LABEL: Record<string, string> = Object.fromEntries(
  [...ML_LOG_DETECTORS, ...ML_TRACE_DETECTORS, ...ML_METRIC_DETECTORS].map(d => [d.id, d.label]));
/** Dedektör adı → ekrandaki etiket (bilinmeyen ad aynen). */
const mlDetectorLabel = (id: string) => ML_DETECTOR_LABEL[id] ?? id;
const NOTE = 'text-[length:var(--fs-xs)] leading-normal text-(--text3)';

export function MLSubsection() {
  const [cfg, setCfg] = useState<MLConfig | null>(null);
  const [busy, setBusy] = useState(false);
  const [flash, setFlash] = useState<{ kind: 'ok' | 'err'; text: string } | null>(null);
  // v0.10.2019 — metrik ailesi kaynağı (salt-okunur; ML lideri saatte bir seçer).
  const [sources, setSources] = useState<Record<string, MLMetricSource> | null>({}) /* null = okunamadı */;
  // v0.10.2597 — gölge dedektörün karne satırı (son N gün olay sayısı).
  const [tailLine, setTailLine] = useState('');
  // v0.10.2486 — gölge kuralı durumu (karne zarfı) + kayıtlı kip (on geçişi onay ister).
  const [pview, setPview] = useState<MLPrecisionView | undefined>(undefined);
  const [savedMode, setSavedMode] = useState<MLPrecisionMode | undefined>(undefined);
  // Kapı yoksa (yalın test ağacı) on geçişi onaysız YAPILMAZ: askConfirm null → kayıt reddedilir.
  const askConfirm = useContext(ConfirmCtx);

  useEffect(() => {
    api.getMl().then(c => { setCfg(c); setSavedMode(c.precisionShadow?.mode); }).catch(err => setFlash({ kind: 'err', text: humanize(err) }));
    // tek seferlik okuma (karne ucu, 60 sn sunucu önbelleği); okunamazsa satır "okunamadı" der.
    api.mlScorecard().then(sc => { setSources(sc?.tick?.metricSources ?? {}); setPview(sc?.precisionShadow); setTailLine(shadowScoreLine(sc?.detectors?.find(x => x.detector === 'endpoint_tail')?.events ?? (sc ? 0 : undefined), sc?.windowDays)); }).catch(() => setSources(null));
  }, []);

  const save = async () => {
    if (!cfg) return;
    // v0.10.2486 — gölge kuralını on'a almak açık onay ister: düşerdi listesi + kesilecek gerçek Problem.
    const goingOn = precisionOnTransition(savedMode, cfg.precisionShadow?.mode);
    if (goingOn && !(askConfirm && await askConfirm({
      title: 'Otomatik gölge kuralı uygulansın mı?', confirmLabel: 'Kuralı on kipine al', danger: true,
      body: <PrecisionOnConfirmBody view={pview} labelOf={mlDetectorLabel} />,
    }))) return;
    setBusy(true); setFlash(null);
    try {
      const saved = await api.putMl(cfg, { confirmPrecisionOn: goingOn });
      setCfg(saved);
      setSavedMode(saved.precisionShadow?.mode);
      setFlash({ kind: 'ok', text: 'Kaydedildi — bir sonraki ML tikinde geçerli, restart gerekmez.' });
    } catch (err) {
      setFlash({ kind: 'err', text: humanize(err) });
    } finally {
      setBusy(false);
    }
  };

  const num = (label: string, key: keyof MLConfig, hint: string, step = 1) => cfg && (
    <Field type="number" label={label} hint={hint} controlClassName="max-w-[180px]" step={step}
      value={String(cfg[key] as number)}
      onChange={e => setCfg({ ...cfg, [key]: Number(e.target.value) })} />
  );

  const qnum = (label: string, key: keyof MLQuality, hint: string, step = 1) => cfg && (
    <Field type="number" label={label} hint={hint} controlClassName="max-w-[180px]" step={step}
      value={String(cfg.quality?.[key] as number)}
      onChange={e => setCfg({ ...cfg, quality: { ...cfg.quality, [key]: Number(e.target.value) } })} />
  );

  return (
    <div data-testid="ml-settings">
      <h2 className="mb-1.5 text-[length:var(--fs-lg)] font-semibold">ML</h2>
      <p className="mb-[18px] text-[length:var(--fs-sm)] leading-[1.55] text-(--text2)">
        ML dedektörleri: log sinyali (Elasticsearch: hacim, hata oranı, şablon, nadir kod, pod, kırılma) ve
        trace sinyali (rollup: endpoint gecikmesi/hata/trafik, bağımlılık, exception, pod, kırılma). Olaylar
        /anomalies listesine düşer. Kullanıcıyı etkileyen ölçüler (servis hata oranı, servis yanıt süresi, consumer lag)
        1 dakikalık örnekle yargılanır ve son 5 dakikanın en az 3&apos;ünde eşiği aşınca tek başına Problem açar. Diğerlerinde
        aynı serviste en az 2 farklı sinyal birlikte bozulursa grup Problem açar (aşağıdaki anahtar); tek sinyal yalnız
        güçlü (normalin en az 2 katı) ve en az 10 dakika sürerse Problem açar. Ana anahtar kapalıyken ES&apos;e hiç sorgu atılmaz.
      </p>
      {!cfg ? (
        flash ? <FlashBox kind={flash.kind}>{flash.text}</FlashBox> : <Spinner />
      ) : (
        <>
          {/* v0.10.1886 — tek düğmeyle önerilen kurulum (VM'de verisi olan dedektörler). */}
          <MLRecommendedCard labelOf={mlDetectorLabel}
            onApplied={c => { setCfg(c); setFlash(null); }} />
          <CheckboxField className="mb-3" checked={cfg.enabled}
            onCheckedChange={v => setCfg({ ...cfg, enabled: v })}
            label="ML açık (ana anahtar)"
            hint="Kapalı: tik yalnız sayaç günceller, Elasticsearch'e sorgu yok." />
          <CheckboxField className="mb-3" checked={cfg.baseline?.enabled === true} disabled={!cfg.enabled}
            onCheckedChange={v => setCfg({ ...cfg, baseline: { enabled: v } })}
            label="Baseline gözlem işi (günlük)"
            hint="03:00 sonrası dünün ml_series kovalarından saatlik bant gözlemi yazar (ml_baseline_obs). Tespit bu sürümde değişmez; yalnız CH okur." />
          {/* v0.10.2054 (D4) — tek anahtar; yok = açık. */}
          <CheckboxField className="mb-3" checked={cfg.groupProblems !== false} disabled={!cfg.enabled}
            onCheckedChange={v => setCfg({ ...cfg, groupProblems: v })}
            label="Anomali grubu Problem açar"
            hint="Aynı serviste en az 2 farklı sinyalde (trace, log, metrik) anomali varsa ya da tek sinyal güçlü (normalin en az 2 katı) ve en az 10 dk sürerse grup bir Problem açar (P2) ve bildirim mevcut kanallardan gider. Kapalı: yalnız kayıt (Problem açardı)." />
          {/* v0.10.2476 — lag günlük desen → P3; alan yok = açık. */}
          <CheckboxField className="mb-3" checked={cfg.lagDailyPattern !== false} disabled={!cfg.enabled}
            onCheckedChange={v => setCfg({ ...cfg, lagDailyPattern: v })}
            label="Günlük tekrarlayan consumer lag P3 (beklenen desen)"
            hint="Aynı servis ve topic'te consumer lag önceki 7 günün en az 3'ünde benzer saatte (başlangıç saati ± 1 sa) görüldüyse Problem P3 açılır ve 'beklenen günlük desen' gerekçesini taşır; gizlenmez. Kapalı: v0.10.2396 önceliği (normalin 2 katı ve üstü P1)." />
          {/* v0.10.2473 — gürültü kapısı kipi; alan yok = on (varsayılan). */}
          <SelectField className="mb-3" controlClassName="max-w-[320px]" label="Gürültü kapıları" disabled={!cfg.enabled}
            value={cfg.publishGates ?? 'on'}
            onChange={e => setCfg({ ...cfg, publishGates: e.target.value as MLGatesMode })}
            hint="on: olay penceresinde 100'den az çağrısı olan, tepe ile beklenen arasındaki farkı 25 ms'nin altında kalan ya da görünür sapması olmayan (gecikmede art arda 3 kovadan az, diğerlerinde bant dışı kova yok) olay Anomaliler listesinde görünmez ve Problem adayı olmaz; Anomaliler › Elenenler'de nedeniyle okunur. Etki kuralı olayları (servis hata oranı, servis yanıt süresi, uç nokta hata oranı ve yanıt süresi, OOMKilled pod, consumer lag) muaftır; bağımsız kanıt sayısı hiçbir kipte aranmaz. shadow: kapılar yalnız kayda yazılır. off: değerlendirilmez.">
            <option value="on">on — ele (varsayılan)</option>
            <option value="shadow">shadow — yalnız kaydet</option>
            <option value="off">off — değerlendirme</option>
          </SelectField>
          {/* v0.10.2486 — precision B.2: otomatik gölge kuralı; alan yok = shadow (yalnız rapor). */}
          <MLPrecisionShadowSettings cfg={cfg} setCfg={setCfg} view={pview} labelOf={mlDetectorLabel}
            detectors={[...ML_LOG_DETECTORS, ...ML_TRACE_DETECTORS, ...ML_METRIC_DETECTORS].map(d => d.id)} />

          <p className={NOTE}>Anahtar dedektörü açar; dedektör anomali kaydeder, Problem açmaz.</p>
          {([['Log dedektörleri', ML_LOG_DETECTORS], ['Trace dedektörleri', ML_TRACE_DETECTORS], ['Metrik aileleri', ML_METRIC_DETECTORS]] as const).map(([title, list]) => (<div key={title}>
          <h3 className={H3}>{title}</h3>
          <div className="mt-2 grid gap-2">
            {list.map(d => (<div key={d.id}>
              <CheckboxField checked={cfg.detectors[d.id] === true} disabled={!cfg.enabled}
                onCheckedChange={v => setCfg({ ...cfg, detectors: { ...cfg.detectors, [d.id]: v } })}
                label={<>{d.label}<PrecisionBadge view={pview} detector={d.id} /></>} hint={d.id.startsWith('metric_') ? `${d.hint} · ${(sources ? metricSourceLabel(sources[d.id], cfg.enabled && cfg.detectors[d.id] === true) : uiT('ui.m.couldNotReadMlSource'))}` : d.id === 'endpoint_tail' && tailLine ? `${d.hint} · ${tailLine}` : d.hint} />
              {/* v0.10.2517 — bellek sızıntısı kipi; alan yok = signal (operatör kararı: önce sinyal). */}
              {d.id === 'pod_mem_leak' && MEMLEAK_MODE.map(m => (
                <SelectField key="mode" className="ml-6 mt-1" controlClassName="max-w-[220px]" label={m.label} hint={m.hint} data-testid="ml-memleak-mode"
                  disabled={!cfg.enabled || cfg.detectors[d.id] !== true}
                  value={cfg.memLeak?.mode === 'problem' ? 'problem' : 'signal'}
                  onChange={e => setCfg({ ...cfg, memLeak: { ...cfg.memLeak, mode: e.target.value === 'problem' ? 'problem' : 'signal' } })}>
                  {m.options.map(o => <option key={o.value} value={o.value}>{o.label}</option>)}
                </SelectField>
              ))}
              {/* CPU throttle dilim 2 — kip; alan yok = problem (operatör onayı 2026-12-18). */}
              {d.id === 'pod_cpu_throttle' && THROTTLE_MODE.map(m => (
                <SelectField key="mode" className="ml-6 mt-1" controlClassName="max-w-[220px]" label={m.label} hint={m.hint} data-testid="ml-cputhrottle-mode"
                  disabled={!cfg.enabled || cfg.detectors[d.id] !== true}
                  value={cfg.cpuThrottle?.mode === 'signal_only' ? 'signal_only' : 'problem'}
                  onChange={e => setCfg({ ...cfg, cpuThrottle: { ...cfg.cpuThrottle, mode: e.target.value === 'signal_only' ? 'signal_only' : 'problem' } })}>
                  {m.options.map(o => <option key={o.value} value={o.value}>{o.label}</option>)}
                </SelectField>
              ))}
            </div>))}
          </div>
          </div>))}

          {/* v0.10.1886 — ifadeler, eşikler ve kalite çerçevesi varsayılan KAPALI
              tek bölümde: gündelik kurulum yukarıdaki anahtarlarla biter. Alanlar
              kapalıyken de bağlı kalır (Save hepsini gönderir). */}
          <details data-testid="ml-advanced" className="mt-4 rounded-md border border-border px-3 py-2">
          <summary className="cursor-pointer text-[length:var(--fs-sm)] font-semibold text-(--text2)">
            Gelişmiş ayarlar — MetricsQL ifadeleri, eşikler, kalite çerçevesi
          </summary>
          <p className={`${NOTE} mt-2`}>Varsayılanlar çoğu kurulum için yeterlidir; değiştirmeniz gerekmez.</p>
          <h3 className={H3}>Metrik MetricsQL ifadeleri</h3>
          <p className={NOTE}>Varsayılanlar OTel/Prometheus adlarıdır; kendi metrik adlarınla düzenle. <code>{'{svc}'}</code> servis etiketi, <code>{'{win}'}</code> kova penceresi. Pod etiketi ifadede servis düzeyine toplanır.</p>
          <div className="mt-2 grid gap-2">
            {ML_METRIC_DETECTORS.map(f => (cfg.metricFamilies?.[f.id] ?? []).map((e, i) => (
              <div key={`${f.id}:${e.id}`}>
                <Field label={`${f.label} · ${e.label || e.id}`} hint={`yön: ${e.direction}${e.unit ? ` · ${e.unit}` : ''}`} small
                  value={e.expr} onChange={ev => setCfg({ ...cfg, metricFamilies: { ...cfg.metricFamilies, [f.id]: cfg.metricFamilies[f.id].map((x, j) => (j === i ? { ...x, expr: ev.target.value } : x)) } })} />
                <CheckboxField className="mt-1" checked={!!e.load}
                  onCheckedChange={v => setCfg({ ...cfg, metricFamilies: { ...cfg.metricFamilies, [f.id]: cfg.metricFamilies[f.id].map((x, j) => (j === i ? { ...x, load: v } : x)) } })}
                  label="Yük serisi"
                  hint="İstek/mesaj hızı gibi servisin yükünü ölçer; adı batch kalıbına giren serviste değerlendirilmez (Settings › Anomaly › Batch servis ad kalıpları)." />
              </div>
            )))}
          </div>

          <h3 className={H3}>Eşikler</h3>
          <div className="grid gap-3 md:grid-cols-2">
            {num('Taban (gün)', 'baselineDays', 'Mevsimsel taban için geriye bakış (3–28); 21 = her takvim sınıfından ≥3 gün')}
            {num('Servis tavanı', 'maxServices', 'ES servis terms tavanı; bundan fazlası izlenmez (10–5000)')}
            {num('Hacim tabanı (satır/kova)', 'minBaselineRate', 'Tabanı bunun altında kalan servis için hacim/susma sessiz', 1)}
            {num('Dwell (kova)', 'dwellBuckets', 'Olay açılmadan art arda sapmalı kova (1–12)')}
            {num('Günlük tavan', 'dailyEventCap', 'Dedektör başına günlük yeni olay (10–10000)')}
            {num('ES tik tavanı', 'maxEsQueriesPerTick', 'Tik başına en çok ES sorgusu (1–20); log RED 1 + şablon 1 + kod/pod 1 + seyrek geçmiş 1 = 4')}
            {num('Kova (sn)', 'bucketSec', 'date_histogram kovası (60–3600)')}
            {num('Tik (sn)', 'tickSec', 'Alt sistem tiki (60–3600)')}
            {num('ES zaman aşımı (ms)', 'timeoutMs', 'Tik içi istek (1000–60000)')}
            {num('Yavaş istek eşiği (sn)', 'slowRequestSec', 'op_latency: bu süreden uzun istek "yavaş"; oranı değerlendirilir (0.05–60)', 0.1)}
            {num('Asgari etkilenen istek', 'minAffectedRequests', 'Kovada yavaş istek sayısı bundan azsa olay yok (1–10000)')}
            {num('Kronik eşiği (epizot / 7 g)', 'chronicEpisodes', 'Bu kadar epizottan sonra yeni olay yerine tek kronik kaydı (2–100)')}
            {num('VM hedef tavanı (servis başına)', 'vmTargetCardinality', 'Bağımlılık gecikmesi: servis başına en çok K hedef, topk (1–200)')}
            {num('VM servis grubu', 'vmServiceBatch', 'Ham histogram sorgusunda bir gruptaki servis sayısı (5–500)')}
            {num('Geçmiş doldurma zaman aşımı (ms)', 'backfillTimeoutMs', 'Saatlik geçmiş isteği için ES zaman aşımı (5000–120000)')}
            {num('Geçmiş doldurma aralığı (ms)', 'backfillIntervalMs', 'İki geçmiş isteği arası bekleme (200–60000)')}
            {num('ES ingest gecikme payı (sn)', 'ingestLagSec', 'Son kova ancak kova sonu + bu pay geçince değerlendirilir (0–3600)')}
            {num('Asgari taban örneği', 'minBaselineSamples', 'Eksik veri kuralı: taban örneği bundan azsa sessiz (5–500)')}
            {num('Kritik z', 'criticalZ', 'Robust z eşiği (1–20)', 0.5)}
            <Field label="Influencer alanı (kanal kodu)" hint="ES keyword alanı; boş = adaylardan keşfet" controlClassName="max-w-[260px]"
              value={cfg.influencerField ?? ''} onChange={e => setCfg({ ...cfg, influencerField: e.target.value })} />
          </div>

          <h3 className={H3}>Kalite çerçevesi</h3>
          <p className={NOTE}>Log, trace ve metrik için ortak. Olay yazılmadan önce etki eşiği ve rejim kapılarından geçer; "Gerçek anomali / Sorun değil" kararları eşiği, tabanı ya da tespiti değiştirmez, yalnız karne için saklanır; bastırılanlar /admin/stats › ml sayaçlarında. Aynı servisin başka sinyaldeki olayı teyit sayılır.</p>
          <div className="grid gap-3 md:grid-cols-2" data-testid="ml-quality">
            {qnum('Etki eşiği (göreli)', 'impactMinRel', '|gözlenen − taban| / taban en az (0.2 = %20)', 0.05)}
            {qnum('Etki eşiği (mutlak)', 'impactMinAbs', 'Serinin biriminde en az fark (0 = yok)', 1)}
            {qnum('Rejim değişimi (saat)', 'regimeHours', 'Bu kadar kesintisiz süren sapma yeni normal sayılır, uzatılmaz (1–168)')}
            {qnum('Teyit penceresi (dk)', 'confirmWindowMin', 'Aynı servisin başka dedektör/sinyal olayı ± bu sürede (1–120)')}
          </div>
          </details>

          <div className="mt-[18px]">
            <ActionRow confirm={<Button onClick={save} loading={busy}>{uiT('ui.m.save')}</Button>} />
            {flash && <FlashBox kind={flash.kind}>{flash.text}</FlashBox>}
          </div>
        </>
      )}
      <MLBaselineSections />
    </div>
  );
}
