import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { hostStatus } from './host/hostRows';

// k5PagesAM.pin.test.ts — v0.10.929 (K5 artıkları, üst düzey sayfalar A–M).
//
// KURAL (operatör kararı K5, v0.10.920/922): sağlıklı/normal durum NÖTR.
// Yeşil yalnız bir GEÇİŞ (resolved / tamamlandı / kullanıcının az önce
// yaptığı eylemin başarı geri bildirimi) ve VERİ (grafik serisi) için.
// Renk bunun dışında yalnız sapma (warn/err) ve seçim (accent).
// Normal bir durum için kırmızı/amber de aynı hatadır (OPEN kırmızı, ACK
// amber, sonuçsuz monitör amber PENDING).
//
// Kaynak-okuma pini (servicesPalette deseni): yorumlar soyulur ki gerekçe
// metnindeki eski sınıf adları testi yanıltmasın.
function stripComments(src: string): string {
  return src
    .replace(/\/\*[\s\S]*?\*\//g, m => m.replace(/[^\n]/g, ' '))
    .replace(/^\s*\/\/.*$/gm, '');
}
const read = (rel: string) => stripComments(readFileSync(resolve(__dirname, rel), 'utf8'));
// v0.10.929 (K5) — incelemesi: `var(--ok, …)` geri-dönüş biçimi ve rgba yeşil
// literalleri de yakalanır (literal desenleri k5Residue.pin.test.ts ile aynı:
// 46,160,67 / 63,185,80 = eski GitHub yeşilleri #2ea043 / #3fb950 —
// k5Residue ile aynı literal desenler).
const GREEN = /\bb-ok\b|var\(--ok\s*[,)]|--ok-bg|tone="success"|46,\s*160,\s*67|63,\s*185,\s*80/;

describe('v0.10.929 — sağlıklı durum yeşil almaz (A–M sayfaları)', () => {
  // Bu dosyalarda hiçbir yeşil kalmamalı: hepsi durum/normal gösteriyordu.
  const noGreen = [
    'AIObservability.tsx', 'AdminCluster.tsx', 'AdminElastic.tsx', 'AdminK8sCoverage.tsx',
    'AdminStats.tsx', 'AdminStatusPage.tsx', 'Alerts.tsx', 'Endpoints.tsx', 'EntityDetail.tsx',
    'Events.tsx', 'External.tsx', 'Hosts.tsx', 'login/LoginPage.tsx', 'MessagingTopic.tsx', 'Monitors.tsx',
  ];
  it.each(noGreen)('%s: b-ok / var(--ok) / --ok-bg / tone="success" yok', f => {
    expect(read(`./${f}`)).not.toMatch(GREEN);
  });

  it('hata oranı: eşikler aynı, yalnız sağlıklı dal nötr', () => {
    expect(read('./Endpoints.tsx')).toContain("const errCls = r.errorRate >= 5 ? 'b-err' : r.errorRate >= 1 ? 'b-warn' : 'b-gray';");
    expect(read('./MessagingTopic.tsx')).toContain("const errCls = o.errorRate > 5 ? 'err' : o.errorRate > 0 ? 'warn' : 'gray';");
  });

  it('Endpoints: 2xx nötr rozet, iyileşme deltası --text2 (kötüleşme kırmızı kalır)', () => {
    const src = read('./Endpoints.tsx');
    expect(src).toContain('<span className="badge b-gray" title={tf(\'ep.st.2xx\', lang, { v: s2.toLocaleString() })}>');
    expect(src).toContain("const cls = d.pct > 5 ? 'var(--err)' : d.pct < -5 ? 'var(--text2)' : 'var(--text3)';");
  });

  it('External: kategori rozeti tek nötr ton (renkli sözlük yok)', () => {
    const src = read('./External.tsx');
    expect(src).not.toContain('CATEGORY_TONE');
    // v0.10.2688 — rozet host adının yanında (Kategori sütunu kalktı); ton aynı.
    expect(src).toContain('<span className="badge b-gray ext-list-host__cat">');
  });

  it('Events: deploy kategorisi --text2 (AnnotationLane ile aynı)', () => {
    expect(read('./Events.tsx')).toContain("deploy:      'var(--text2)',");
  });

  it('Monitors: sonuçsuz (PENDING) nötr sınıf, gerçek degraded amber kalır', () => {
    const src = read('./Monitors.tsx');
    expect(src).toContain("const cls = status === 'down' ? 'outage' : status === 'degraded' ? 'degraded' : 'operational';");
    expect(src).toContain("{status === 'unknown' ? 'PENDING' : status.toUpperCase()}");
    expect(src).toContain("const c = r.status === 'up' ? 'var(--text3)' : r.status === 'down' ? 'var(--err)' : 'var(--warn)';");
  });

  it('AIObservability KPI: ok tonu nötr metin, warn/err renkli', () => {
    const src = read('./AIObservability.tsx');
    expect(src).toContain("const color = cls === 'err' ? 'var(--err)'\n    : cls === 'warn' ? 'var(--warn)' : 'var(--text)';");
  });

  it('Hosts: up nötr, stale bir sapma → amber', () => {
    // v0.10.929 (K5) — incelemesi: bayat host sağlıklı değil; nötr gri onu 'up' ile aynı gösteriyordu.
    // Karar hostStatus'ta (birleşmiş node'un sorunu "up"ı ezer), sınıf eşlemesi sayfada.
    expect(hostStatus({ up: true, lastSeen: 0 }, 0, 'tr')).toEqual({ word: 'ayakta', rank: 2 });
    expect(hostStatus({ up: false, lastSeen: 0 }, 0, 'tr')).toEqual({ word: 'veri yok', tone: 'warn', rank: 0 });
    // 2026-12-25 — rozet yerine düz metin; renk yalnız sapmada.
    expect(read('./Hosts.tsx')).toContain('className={st.tone && `cell-${st.tone}`}');
  });

  it('GREEN deseni geri-dönüş ve rgba literal biçimlerini de yakalar', () => {
    // v0.10.929 (K5) — desen gevşerse noGreen listesi sessizce yeşil geçerdi.
    const hits = [
      "color: 'var(--ok)'", "color: 'var(--ok, #3fb950)'", "background: 'var(--ok-bg)'",
      "background: 'rgba(63,185,80,0.08)'", "'rgba(46, 160, 67, .15)'",
      'className="badge b-ok"', 'tone="success"',
    ];
    for (const s of hits) expect(s, s).toMatch(GREEN);
    for (const s of ["color: 'var(--okish)'", "color: 'var(--text2)'", 'className="b-okay"']) {
      expect(s, s).not.toMatch(GREEN);
    }
  });

  it('Login demo notu: yeşil literal yok, nötr token', () => {
    const src = read('./login/LoginPage.tsx');
    expect(src).not.toMatch(/rgba\(63,\s*185,\s*80/);
    // v0.10.1906 — Tailwind + i18n: başlık nötr `text-foreground`, metin anahtardan.
    expect(src).toContain("<b className=\"text-foreground\">{t('login.demoTitle')}</b>");
  });
});

describe('v0.10.929 — AdminClickhouse: yeşil yalnız ön kontrol ve eylem sonucunda', () => {
  const src = read('./AdminClickhouse.tsx');

  it('sağlıklı durum tonları nötr', () => {
    expect(src).toContain("if (v <= 1.25) return 'b-gray';");
    expect(src).toContain("healthy: 'b-gray', single_node: 'b-gray',");
    expect(src).toContain("return maxPP >= 1000 ? 'b-err' : maxPP >= 300 ? 'b-warn' : 'b-gray';");
    expect(src).toContain("function rootTone(pct: number): string { return pct >= 90 ? 'b-gray' : pct >= 50 ? 'b-warn' : 'b-err'; }");
    expect(src).toContain('<span className="badge b-gray">MV&apos;ler sağlıklı');
  });

  // v0.10.2410 — kurulum sihirbazları adminch/AutoWizard'a geçti: AdminClickhouse
  // artık hiç yeşil taşımaz; AutoWizard'da yeşil YALNIZ az önceki koşunun TAMAM'ı.
  it('kalan her yeşil satır az önceki eylemin sonucu', () => {
    expect(src.split('\n').filter(l => GREEN.test(l))).toEqual([]);
    const wiz = read('./adminch/AutoWizard.tsx');
    const greens = wiz.split('\n').filter(l => GREEN.test(l));
    expect(greens).toHaveLength(1);
    expect(greens[0]).toMatch(/res\.ok \? <span className="badge b-ok">TAMAM/);
  });

  it('ön kontrol satırları durum kontrolü: ✓ nötr --text2, ✗ engelleyici kırmızı / uyarı sarı', () => {
    const wiz = read('./adminch/AutoWizard.tsx');
    expect(wiz).toContain("<span style={{ color: c.ok ? 'var(--text2)' : c.blocking ? 'var(--err)' : 'var(--warn)' }}>");
    expect(wiz).not.toMatch(/color: c\.ok \? 'var\(--ok/);
  });

  it('runbook adımı renge bağlı değil (sağlıklı hâl artık yeşil değil)', () => {
    // v0.10.929 (K5) — "yeşile döndükten sonra" nötr rozette imkânsız bir koşuldu.
    expect(src).not.toContain('yeşile döndükten sonra');
    expect(src).toContain('<li>Kartı yeniden <b>Ölç</b>; &quot;MV&apos;ler sağlıklı&quot; rozeti görünüp satır listeden düşünce yeniden adlandırılan kopyayı düşür.</li>');
  });
});
