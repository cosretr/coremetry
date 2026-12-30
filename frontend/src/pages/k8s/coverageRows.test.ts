import { describe, it, expect, vi } from 'vitest';
import { TR } from '@/lib/i18n.tr';
import { readFileSync } from 'node:fs';
import {
  fieldState, fieldPct, fleetSummary, fieldSeen, COVERAGE_FIELDS, coverageHeaderTitle,
  podSeenWindow, podStabilityWarning,
} from './coverageRows';
import type { K8sCoverageRow, PodRow } from '@/lib/types';

vi.mock('@/lib/i18n', async orig => (await import('@/test/trLang')).trLang(await orig())); // metinler Türkçe sabitlenir

// v0.10.36 — K8s entity katmanı Faz 0: bağlam kapsama kartı.
//
// Kartın var oluş sebebi: entity katmanının asıl adımı (k8sattributes +
// RBAC) prod'da collector restart'ı istiyor ve collector pod bounce'ta
// wedge oluyor. O riski ÖLÇÜLMEMİŞ gerekçeyle almak yanlış sıra — bugün
// elimizde yalnız TEK bir prod span'inin resource seti var.
//
// ⚠ Kart aynı zamanda sonraki fazın KABUL TESTİ: değişiklikten önce ve
// sonra aynı tablo. Bu yüzden kartın kendi yargısı yanlışsa, düzeltmek
// için var olduğu şeyi bozar.

const row = (o: Partial<K8sCoverageRow> = {}): K8sCoverageRow => ({
  service: 'svc-a', sampled: 100,
  namespace: 0, deployment: 0, pod: 0, podUid: 0, node: 0, container: 0, cluster: 0,
  replicaset: 0, image: 0, clusterK8s: 0, clusterOpenshift: 0,
  serviceVersion: 0, imageTag: 0, envName: 0,
  ...o,
});

describe('fieldState', () => {
  it('tam kapsama', () => expect(fieldState(100, 100)).toBe('full'));
  it('fazlası da tam', () => expect(fieldState(120, 100)).toBe('full'));
  it('kısmi', () => expect(fieldState(40, 100)).toBe('partial'));
  it('hiç yok', () => expect(fieldState(0, 100)).toBe('none'));

  // ⚠ EN ÖNEMLİ SÖZLEŞME. Örneklemde o servisten hiç satır görülmediyse
  // "alan yok" demek YANLIŞ olur — ölçüm yapılmadı. İkisini karıştırmak
  // kabul testini çürütür: collector düzgün kurulmuşken bile kart
  // "yaymıyor" der.
  // v0.10.964 — alan yükte hiç yoksa (eski yük) sayım undefined: ölçülmedi.
  it('sayım yoksa (undefined) unknown', () => {
    expect(fieldState(undefined, 100)).toBe('unknown');
    expect(fieldPct(undefined, 100)).toBeNull();
  });

  describe('ölçüm yoksa UNKNOWN, none DEĞİL', () => {
    for (const s of [0, -1]) {
      it(`sampled=${s}`, () => {
        expect(fieldState(0, s)).toBe('unknown');
        expect(fieldState(5, s)).toBe('unknown');
      });
    }
  });
});

describe('fieldPct', () => {
  it('yüzde', () => expect(fieldPct(40, 100)).toBe(40));
  it('ondalık bir basamak', () => expect(fieldPct(1, 3)).toBe(33.3));
  it('tam', () => expect(fieldPct(100, 100)).toBe(100));
  // Sıfıra bölme değil, BİLGİ yok.
  it('ölçüm yoksa null', () => {
    expect(fieldPct(0, 0)).toBeNull();
    expect(fieldPct(5, -1)).toBeNull();
  });
});

describe('fieldSeen — her alan doğru sayıya bağlı', () => {
  // Alanlar tek tek çiviliyor: bir eşleme kayarsa kart YANLIŞ alanı
  // "yayılıyor" gösterir ve hata sessiz kalır (sayılar makul görünür).
  const r = row({
    cluster: 1, namespace: 2, deployment: 3, pod: 4, podUid: 5, node: 6, container: 7,
  });
  it.each([
    ['cluster', 1], ['namespace', 2], ['deployment', 3],
    ['pod', 4], ['podUid', 5], ['node', 6], ['container', 7],
  ] as const)('%s → %i', (k, want) => expect(fieldSeen(r, k)).toBe(want));

  it('kartta on dört alan var (v0.10.964) ve sıra hiyerarşiyi izliyor; sürüm/ortam sayaçları sonda', () => {
    expect(COVERAGE_FIELDS.map(f => f.key)).toEqual([
      'cluster', 'clusterK8s', 'clusterOpenshift', 'namespace', 'deployment', 'replicaset', 'pod', 'podUid', 'node', 'container', 'image',
      'imageTag', 'serviceVersion', 'envName',
    ]);
  });
});

// v0.10.964 — Rollouts v2 P5.3 (docs/rollouts/v2-audit.md §9): sürüm ve
// ortam sayaçları. Alanlar OPSİYONEL: eski sunucu / önbellekteki eski yük
// onları taşımaz. Taşımayan yük "alan yok" (✗) DEĞİL "ölçülmedi" (—) —
// kartın en önemli sözleşmesi, bu kez alanın yokluğu için.
describe('sürüm/ortam sayaçları (v0.10.964)', () => {
  it.each([
    ['imageTag', 11], ['serviceVersion', 12], ['envName', 13],
  ] as const)('%s → %i', (k, want) => {
    const r = row({ imageTag: 11, serviceVersion: 12, envName: 13 });
    expect(fieldSeen(r, k)).toBe(want);
  });

  // Eski yük: alanlar HİÇ yok.
  const legacy = (): K8sCoverageRow => {
    const r: K8sCoverageRow = row({ sampled: 100 });
    delete r.serviceVersion; delete r.imageTag; delete r.envName;
    delete r.replicaset; delete r.image; delete r.clusterK8s; delete r.clusterOpenshift;
    return r;
  };

  it.each(['imageTag', 'serviceVersion', 'envName', 'replicaset', 'image', 'clusterK8s', 'clusterOpenshift'] as const)(
    'yükte olmayan %s → ölçülmedi (unknown), yok DEĞİL', k => {
      const r = legacy();
      expect(fieldSeen(r, k)).toBeUndefined();
      expect(fieldState(fieldSeen(r, k), r.sampled)).toBe('unknown');
      expect(fieldPct(fieldSeen(r, k), r.sampled)).toBeNull();
    });

  it('yükte olmayan alan filo özetinde HİÇBİR kovaya girmez; zorunlu alanlar sayılır', () => {
    const s = fleetSummary([legacy(), legacy()]);
    for (const k of ['imageTag', 'serviceVersion', 'envName'] as const) {
      expect(s.find(x => x.field === k)).toMatchObject({ full: 0, partial: 0, none: 0 });
    }
    // Aynı satırların zorunlu alanı (namespace = 0) ölçülmüş: "yok".
    expect(s.find(x => x.field === 'namespace')).toMatchObject({ none: 2 });
  });

  it('sıfır sayım ölçülmüş "yok"tur (alan yükte var)', () => {
    expect(fieldState(fieldSeen(row({ sampled: 100, envName: 0 }), 'envName'), 100)).toBe('none');
  });

  it('başlık ipucu SAYILAN anahtarı söyler', () => {
    expect(coverageHeaderTitle('serviceVersion')).toContain('service.version');
    expect(coverageHeaderTitle('imageTag')).toContain('container.image.tag | k8s.container.image.tag');
    // env yalnız yeni anahtar (§11.8 T1, §9.3.2): eski yazım ya da iki
    // yazımı birleştiren deploy_env kolonu başlıkta görünmemeli.
    const env = coverageHeaderTitle('envName') ?? '';
    expect(env).toBe('deployment.environment.name — env');
    expect(env).not.toContain('deployment.environment |');
    expect(env).not.toContain('deploy_env');
  });
});

describe('fleetSummary', () => {
  it('PROD DURUMU — node var, namespace ve uid yok', () => {
    // Operatörün prod ekranından: k8s.node.name VAR, k8s.namespace.name
    // ve k8s.pod.uid YOK. Kartın bunu böyle göstermesi gerek.
    const rows = [
      row({ service: 'a', sampled: 100, node: 100, pod: 100, cluster: 100 }),
      row({ service: 'b', sampled: 100, node: 100, pod: 100, cluster: 100 }),
    ];
    const s = fleetSummary(rows);
    const by = (k: string) => s.find(x => x.field === k)!;
    expect(by('node').full).toBe(2);
    expect(by('namespace').none).toBe(2);
    expect(by('podUid').none).toBe(2);
  });

  it('kısmi yayan servis kendi kovasında', () => {
    const s = fleetSummary([row({ sampled: 100, pod: 50 })]);
    const pod = s.find(x => x.field === 'pod')!;
    expect(pod).toMatchObject({ full: 0, partial: 1, none: 0 });
  });

  // ⚠ Ölçülmemiş servis HİÇBİR kovaya girmiyor. "Yaymıyor" saymak,
  // kabul testini çürüten aynı hata.
  it('ölçülmemiş servis hiçbir kovaya girmez', () => {
    const s = fleetSummary([row({ sampled: 0 })]);
    for (const f of s) {
      expect(f.full + f.partial + f.none).toBe(0);
    }
  });

  it('boş girdi çökmez', () => {
    expect(fleetSummary([])).toHaveLength(COVERAGE_FIELDS.length);
    expect(fleetSummary(undefined)).toHaveLength(COVERAGE_FIELDS.length);
  });

  it('karışık filo doğru bölünür', () => {
    const s = fleetSummary([
      row({ service: 'a', sampled: 100, node: 100 }),   // full
      row({ service: 'b', sampled: 100, node: 30 }),    // partial
      row({ service: 'c', sampled: 100, node: 0 }),     // none
      row({ service: 'd', sampled: 0, node: 0 }),       // unknown → sayılmaz
    ]);
    expect(s.find(x => x.field === 'node')).toMatchObject({ full: 1, partial: 1, none: 1 });
  });
});

// KABLOLAMA PİNİ — saf çekirdek yeşil ama sayfa onu kullanmıyorsa kart
// yanlış yargı gösterebilir ve KABUL TESTİ çürür.
describe('kablolama', () => {
  const page = readFileSync(new URL('../AdminK8sCoverage.tsx', import.meta.url), 'utf8');
  const sys = readFileSync(new URL('../System.tsx', import.meta.url), 'utf8');

  it('sayfa saf çekirdeği kullanıyor', () => {
    for (const f of ['fleetSummary(rows)', 'fieldState(seen, r.sampled)', 'fieldSeen(r, f.key)']) {
      expect(page).toContain(f);
    }
  });

  it('örneklem uyarısı sayfada ve "ölçülmedi ≠ yok" diyor', () => {
    // Bu uyarı kartın tüm yargısının dayanağı; dipnota atmak okunmaması
    // demek olurdu.
    expect(page).toContain('ÖRNEKLEM');
    expect(page).toContain('ölçülmedi');
  });

  it('sekme kayıtlı', () => {
    expect(sys).toContain("slug: 'k8s'");
    expect(sys).toContain('AdminK8sCoverage');
  });

  it('>100 satırlı tablo content-visibility taşıyor', () => {
    // CLAUDE.md sert kısıtı: satır sayısı 100'ü aşabilen tablolar.
    // v0.10.942 — satır içi stil yerine tek sınıf `.cv-row` (T6).
    expect(page).toContain('className="cv-row"');
  });
});

// ── POD ENVANTERİ (v0.10.41) ────────────────────────────────────────────

const pod = (o: Partial<PodRow> = {}): PodRow => ({
  namespace: 'demo', pod: 'svc-abc12', service: 'svc', spans: 100,
  firstSeen: 0, lastSeen: 0, nameStable: false, ...o,
});

describe('podSeenWindow', () => {
  const NS = 1e6; // ms → ns
  it.each([
    [30_000 * NS, '30 sn boyunca görüldü'],
    [5 * 60_000 * NS, '5 dk boyunca görüldü'],
    [3 * 3_600_000 * NS, '3 sa boyunca görüldü'],
  ])('%i ns', (span, want) => {
    expect(podSeenWindow(pod({ firstSeen: 0, lastSeen: span }))).toBe(want);
  });

  // ⚠ ADLANDIRMA SÖZLEŞMESİ: "görüldü", "ayakta" DEĞİL. Bu bir örneklem
  // penceresi; pod ondan önce de sonra da yaşıyor olabilir. Arayüzün
  // ürettiği cümle, ölçtüğü şeyden fazlasını iddia etmemeli.
  it('cümle "ayakta" demiyor', () => {
    const s = podSeenWindow(pod({ firstSeen: 0, lastSeen: 60_000 * NS }));
    expect(s).toContain('görüldü');
    expect(s).not.toContain('ayakta');
  });

  it('bozuk aralıkta çökmez', () => {
    expect(podSeenWindow(pod({ firstSeen: 100, lastSeen: 0 }))).toBe('—');
    expect(podSeenWindow(pod({ firstSeen: NaN, lastSeen: 0 }))).toBe('—');
  });
});

describe('podStabilityWarning', () => {
  // ⚠ Kimliğin tek zayıf noktası — sessiz bırakılırsa entity katmanının
  // İLK çıktısı yanlış olur.
  it('StatefulSet pod\'unda uyarı VAR ve sebebini söylüyor', () => {
    const w = podStabilityWarning(pod({ pod: 'kafka-0', nameStable: true }));
    expect(w).not.toBeNull();
    expect(w).toContain('İKİ ayrı pod ömrünü');
    expect(w).toContain('pod.uid');
  });

  it('Deployment pod\'unda uyarı YOK', () => {
    // Rastgele sonek ömürleri zaten ayırıyor; her satırda duran bir
    // uyarı, hiçbir satırda okunmayan bir uyarıdır.
    expect(podStabilityWarning(pod({ nameStable: false }))).toBeNull();
  });
});

describe('pod envanteri kablolaması', () => {
  const page = readFileSync(new URL('../AdminK8sCoverage.tsx', import.meta.url), 'utf8');

  it('sayfa pod envanterini çekiyor', () => {
    expect(page).toContain('api.k8sPods(');
  });

  // ⚠ Uyarı SATIRIN İÇİNDE olmalı. Dipnota atmak, birleşmiş ömrün
  // sessiz kalması demek — kimliğin tek zayıf noktası görünmez olur.
  it('ömür uyarısı satır içinde çiziliyor', () => {
    expect(page).toContain('podStabilityWarning(r)');
    expect(page).toContain(`{uiT('ui.m.ageUnknown')}`);
  });

  it('görülme aralığı saf yardımcıdan geliyor', () => {
    expect(page).toContain('podSeenWindow(r)');
  });

  // Hook'lar erken dönüşten ÖNCE — v0.10.36'da bu kuralı bir kez ihlal
  // ettim ve tsc görmedi.
  it('pod sorgusu erken dönüşten ÖNCE kuruluyor', () => {
    // ⚠ YORUMLARI ÖNCE SÖK. İlk yazımda ham metinde arıyordum ve test
    // KIRMIZI verdi — oysa sıra doğruydu: aranan dizge, v0.10.36'da
    // yazdığım bir YORUMUN içinde de geçiyordu ("… satırlarının ALTINA
    // koymuştum"). Kapının kendi dokümantasyonunu ısırması bu depoda
    // tekrar eden sınıf (v0.9.1375, v0.9.1382, v0.10.17, v0.10.25).
    const code = page
      .replace(/\/\*[\s\S]*?\*\//g, ' ')
      .split('\n').map(l => l.replace(/\/\/.*$/, '')).join('\n');
    const iQuery = code.indexOf("queryKey: ['k8s-pods']");
    const iReturn = code.indexOf('if (q.isPending) return');
    expect(iQuery).toBeGreaterThan(-1);
    expect(iReturn).toBeGreaterThan(-1);
    expect(iQuery).toBeLessThan(iReturn);
  });
});

// ── v0.10.62 — SÖZLEŞME NEREDE KARŞILANIYOR ────────────────────────────
//
// `fieldState`ın `unknown` dalı bugünkü arka uçta ULAŞILAMAZ: sorgu
// GROUP BY yapıyor ve sıfır satırlı bir grup HİÇ SATIR üretmiyor, yani
// `sampled` asla 0 gelmiyor. Kartın "en önemli sözleşmesi" diye yazılan
// ayrım hiç çalışmıyordu ([[feedback-empty-set-vanishes-not-zero]]).
//
// Dal silinmedi — sözleşme doğru, üreteni yok. Ama iddianın NEREDE
// karşılandığı yazılı olmak zorunda, yoksa bir sonraki okuyan yine
// çalıştığını sanar.
describe('unknown dalı ulaşılamaz — ama sözleşme yazılı', () => {
  it('fonksiyon hâlâ doğru davranıyor (girdi 0 ise unknown)', () => {
    expect(fieldState(0, 0)).toBe('unknown');
    expect(fieldState(0, 10)).toBe('none');
  });

  it('ulaşılamazlık ve gerçek işaretin yeri KAYNAKTA yazılı', () => {
    const src = readFileSync(new URL('./coverageRows.ts', import.meta.url), 'utf8');
    expect(src).toContain('ULAŞILAMAZ');
    // Ölçülmemişliğin gerçek işareti nerede: capped + servis-başına kota.
    expect(src).toContain('capped');
    expect(src).toContain('SERVİS BAŞINA');
  });
});

// TestCappedIsDeclared — TAVAN DOLDUYSA OPERATÖR GÖRMELİ.
describe('örneklem tavanı doldu uyarısı', () => {
  it('sayfa capped bayrağını çiziyor', () => {
    const page = readFileSync(new URL('../AdminK8sCoverage.tsx', import.meta.url), 'utf8');
    expect(page).toContain('data?.capped');
    expect(page).toContain("uiT('ui.m.theSampleLimitWasReachedSome')");
    expect(TR['ui.m.theSampleLimitWasReachedSome']).toContain('HİÇ girmemiş');
  });
});

// ── v0.10.67 — İKİ SERT KISIT, AYNI DOSYADA ────────────────────────────
describe('pod envanteri tablosu ve hata durumu', () => {
  const page = () => readFileSync(new URL('../AdminK8sCoverage.tsx', import.meta.url), 'utf8');

  // ⚠ İstek HATA verdiğinde `pods` boş kalıyor ve panel eskiden
  // "Span'ler k8s.pod.name taşımıyor olabilir" diye YANLIŞ TEŞHİS
  // basıyordu. Ölçüm yapılmadı; "pod yok" demek ölçtüğümüz bir şeyi
  // söylemek olurdu — ve operatörü olmayan bir collector sorununu
  // aramaya gönderirdi.
  it('hata durumu boş durumdan AYRI', () => {
    const src = page();
    expect(src).toContain('pq.isError');
    expect(src).toContain("uiT('ui.m.couldNotReadThePodInventory')");
    expect(TR['ui.m.couldNotReadThePodInventory']).toContain('ÖLÇÜM YAPILMADI');
    // Hata dalı, boş daldan ÖNCE gelmeli; sonra gelirse boş dal onu yutar.
    expect(src.indexOf('pq.isError')).toBeLessThan(src.indexOf('pods.length === 0'));
  });

  // CLAUDE.md sert kısıtı: her veri tablosu useDataTable. Aynı dosyada
  // kapsama tablosu uyuyordu, 300 satıra çıkan pod tablosu uymuyordu.
  it('pod tablosu useDataTable kullanıyor', () => {
    const src = page();
    expect(src).toContain('POD_COLS');
    expect(src).toContain('useDataTable<PodRow>');
    expect(src).toContain('<DataTableHead dt={podDt} />');
    expect(src).toContain('podDt.sortedRows.map');
    // Elle yazılmış başlık satırı KALMAMALI.
    expect(src).not.toContain('<th style={{ width: 140 }}>namespace</th>');
  });
});

// v0.10.196 — kısa başlıklar: hepsi ≤4 karakter (40 px'e sığar), benzersiz
// (iki "CLU…" bir daha olmasın), title tam anahtarı taşır.
describe('coverage short headers (v0.10.196)', () => {
  it('short ≤ 4 chars and unique', () => {
    const shorts = COVERAGE_FIELDS.map(f => f.short);
    for (const s of shorts) expect(s.length).toBeLessThanOrEqual(4);
    expect(new Set(shorts).size).toBe(shorts.length);
  });
  it('header title carries the full attribute key', () => {
    expect(coverageHeaderTitle('clusterOpenshift')).toBe('openshift.cluster.name — cluster (openshift)');
    expect(coverageHeaderTitle('image')).toContain('container.image.name');
    expect(coverageHeaderTitle('nope')).toBeUndefined();
  });
});
