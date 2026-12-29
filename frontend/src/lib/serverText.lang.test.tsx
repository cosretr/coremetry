// Sunucu metinleri (Go internal/api/server_text.go) — TR arayüz sunucu metnini
// AYNEN, EN arayüz katalog karşılığını gösterir; tabloda olmayan metin düşmez.
import { describe, it, expect, vi, afterEach } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import type { DashboardTemplate, HttpEnvScope, MetricResultMeta, Panel, StdMsg } from './types';
import { stdMsgText } from './problemStandardView';
import { isCosrePath, localizeErrorBody, looksTurkish, requestErrorBody, serverText, serverTexts } from './serverText';
import { seedDescription, seedPanels } from './dashboardSeedText';
import seed from './dashboardSeedText.json';
import { metricNoticeLines } from './metricMeta';
import { api } from './api';
import { templateDescription, templateTags } from '@/components/coremetry/dashboard/TemplateGallery';
import { changeTitle } from '@/features/entityTrio/tabs';

const m = vi.hoisted(() => ({ lang: 'en' as 'en' | 'tr' }));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), currentLang: () => m.lang }));

const GO = readFileSync(resolve(__dirname, '../../../internal/api/server_text.go'), 'utf8');
const DEFS = [...GO.matchAll(/^\t\{"([a-zA-Z0-9.]+)", (?:"((?:[^"\\]|\\.)*)"|`([^`]*)`)\}/gm)]
  .map(x => ({ k: x[1], tr: x[3] ?? (JSON.parse(`"${x[2]}"`) as string) }));
const TR_CHARS = /[çğışöüÇĞİŞÖÜ]/;
const VM_OFF = 'metricsrc=vm — VictoriaMetrics yapılandırılmamış (Settings → Metrics backend: base URL girin)';
const VM_MSG: StdMsg = { k: 'err.vmNotConfigured', a: { p: 'metricsrc' } };

afterEach(() => { m.lang = 'en'; vi.unstubAllGlobals(); });

describe('katalog', () => {
  it('tablodaki her anahtar EN katalogda, yer tutucu ve Türkçe kalmadan çizilir', () => {
    expect(DEFS.length).toBe((GO.match(/^\t\{"[a-z]/gm) ?? []).length);
    expect(DEFS.length).toBeGreaterThan(150);
    for (const d of DEFS) {
      const args: Record<string, string | StdMsg> = {};
      for (const [, n] of d.tr.matchAll(/‹(\w+)›/g)) args[n] = n.endsWith('M') ? { k: 'fc.flat' } : `<${n}>`;
      const en = stdMsgText({ k: d.k, a: args }, 'en');
      expect(en, d.k).toBeTruthy();
      // Çözülmemiş yer tutucu {ad}; söz dizimi örneği ({…}, {__name__="…"}, {service,name}) serbest.
      expect(en, d.k).not.toMatch(/\{\w+\}/);
      expect(en!.replace(/metricsrc=vm/g, ''), d.k).not.toMatch(TR_CHARS);
      // Sunucunun taşıdığı hiçbir değer (ad, sayı, neden) EN metinde kaybolmaz.
      for (const [n, v] of Object.entries(args)) expect(en, `${d.k}.${n}`).toContain(typeof v === 'string' ? v : 'flat');
    }
  });
  it('birleşik notlar', () => {
    const x: StdMsg = { k: 'fc.flat' }, y: StdMsg = { k: 'fc.falling' };
    for (const [k, w] of [['semi', '; '], ['dot', ' · '], ['dash', ' — '], ['space', ' ']]) {
      expect(stdMsgText({ k: `join.${k}`, a: { xM: x, yM: y } }, 'en')).toBe(`flat${w}falling`);
    }
  });
});

describe('metin seçimi', () => {
  it('TR aynen; EN katalog; anahtarsız metin (TR) işaretiyle; boş metin undefined', () => {
    expect(serverText('servis listesi kesildi (ilk 20)', { k: 'ro.servicesCut' }, 'tr')).toBe('servis listesi kesildi (ilk 20)');
    expect(serverText('servis listesi kesildi (ilk 20)', { k: 'ro.servicesCut' }, 'en')).toBe('the service list was cut (first 20)');
    expect(serverText('yeni cümle', undefined, 'en')).toBe('yeni cümle (TR)');
    expect(serverText('connection refused', undefined, 'en')).toBe('connection refused');
    expect(serverText('', { k: 'fc.flat' }, 'en')).toBeUndefined();
    expect(serverTexts(['düz', 'yeni cümle'], [{ k: 'fc.flat' }, null], 'en')).toEqual(['flat', 'yeni cümle (TR)']);
    expect(serverTexts(undefined, undefined, 'en')).toEqual([]);
  });
  it('metrik notu: tek satır, meta anahtarıyla', () => {
    const meta = { note: 'yatay', noteMsg: { k: 'fc.flat' } } as MetricResultMeta;
    expect(metricNoticeLines(meta, 'yatay', 'en')).toEqual(['flat']);
    expect(metricNoticeLines(meta, 'yatay', 'tr')).toEqual(['yatay']);
  });
});

describe('Türkçe tanıma', () => {
  it('tablodaki her sunucu cümlesi, Türkçeye özgü harf taşımasa da tanınır', () => {
    // Yalnız yer tutucu ve noktalama taşıyan biçimlerin kendi dili yoktur.
    const missed = DEFS.filter(d => /[a-z]{2}/i.test(d.tr.replace(/‹\w+›/g, '')) && !looksTurkish(d.tr.replace(/‹\w+›/g, 'x'))).map(d => d.k);
    expect(missed).toEqual([]);
  });
  it('anahtarsız ASCII Türkçe metin (TR) işareti alır; İngilizce hata almaz', () => {
    expect(serverText('katalogda yok', undefined, 'en')).toBe('katalogda yok (TR)');
    expect(serverText('beklenmeyen karakter "x"', undefined, 'en')).toBe('beklenmeyen karakter "x" (TR)');
    for (const en of ['connection refused', 'http 401 — check the PAT and its scopes (Code: Read)', 'unknown field "x"', 'series limit exceeded: 30 > 10',
      'dial tcp: lookup sorgu-api.example.test: no such host', 'context deadline exceeded', 'cannot parse terms', 'limit']) {
      expect(serverText(en, undefined, 'en'), en).toBe(en);
    }
  });
  it('‹x› argümanı: tanınan iç hata çevrilir, ham hata aynen', () => {
    expect(stdMsgText({ k: 'dv.searchHttp', a: { n: '500', xM: { k: 'dv.branches' } } }, 'en')).toBe('code search http 500: the branch list could not be parsed');
    expect(stdMsgText({ k: 'dv.searchHttp', a: { n: '500', x: 'boom' } }, 'en')).toBe('code search http 500: boom');
  });
});

describe('hata gövdesi', () => {
  const body = JSON.stringify({ error: VM_OFF, errorMsg: VM_MSG });
  it('EN: cümle çevrilir, anahtar gövdede kalmaz; TR: cümle aynen', () => {
    expect(JSON.parse(localizeErrorBody(body, 'en'))).toEqual({ error: 'metricsrc=vm — VictoriaMetrics is not configured (Settings → Metrics backend: enter a base URL)' });
    expect(localizeErrorBody(body, 'tr')).toBe(JSON.stringify({ error: VM_OFF }));
  });
  it('anahtarsız / JSON olmayan gövde bayt bayt aynı; bilinmeyen anahtar metni düşürmez', () => {
    for (const b of ['{"error": "x"}', 'Bad Gateway', '"Msg"', '[{"errorMsg":1}]', '{"error":"x","errorMsg":3}']) expect(localizeErrorBody(b, 'en')).toBe(b);
    expect(localizeErrorBody('{"error":"x","errorMsg":{"k":"err.yok"}}', 'en')).toBe('{"error":"x"}');
  });
  it('log sorgu hatası: detail de', () => {
    const b = JSON.stringify({ error: 'a', errorMsg: { k: 'lq.quote' }, detail: 'b', detailMsg: { k: 'lq.emptyParen' }, code: 'syntax', position: 3 });
    expect(JSON.parse(localizeErrorBody(b, 'en'))).toEqual({ error: 'unclosed quote', detail: 'empty parentheses', code: 'syntax', position: 3 });
  });
  it('api isteği hatayı arayüz dilinde fırlatır', async () => {
    vi.stubGlobal('fetch', async () => new Response(body, { status: 400 }));
    await expect(api.rollouts({ from: 1, to: 2 })).rejects.toThrow('HTTP 400: {"error":"metricsrc=vm — VictoriaMetrics is not configured');
    m.lang = 'tr';
    await expect(api.rollouts({ from: 1, to: 2 })).rejects.toThrow(`HTTP 400: ${JSON.stringify({ error: VM_OFF })}`);
  });
});

describe('CoSRE yolları Türkçe kalır', () => {
  const TR = 'geçersiz JSON: EOF';
  const body = JSON.stringify({ error: TR, errorMsg: { k: 'err.badJson', a: { d: 'EOF' } } });
  const reply = () => vi.stubGlobal('fetch', async () => new Response(body, { status: 400 }));
  it('EN arayüz: CoSRE ucunda Türkçe, başka uçta İngilizce; anahtar gövdede kalmaz', () => {
    expect(requestErrorBody('/api/ai/rules', body)).toBe(JSON.stringify({ error: TR }));
    expect(requestErrorBody('/api/rollouts?from=1', body)).toBe(JSON.stringify({ error: 'invalid JSON: EOF' }));
    m.lang = 'tr';
    expect(requestErrorBody('/api/rollouts?from=1', body)).toBe(JSON.stringify({ error: TR }));
  });
  it('yol ayrımı', () => {
    for (const p of ['/api/copilot/explain-log', '/api/copilot/operation-search?q=x', '/api/ai/rules/r1', '/api/cosre/v2/briefing', '/api/insight/anomaly/a?windowSec=60',
      '/api/sre/status', '/api/mcp', '/api/rag/config', '/api/settings/ai', '/api/settings/ai/key-reveal', '/api/settings/mcp-servers/test', '/api/settings/sre',
      '/api/admin/cosre-v2', '/api/admin/cosre/signal-weights', '/api/dashboards/from-chat', '/api/problems/p%2F1/notes', '/api/problems/p1/insight']) expect(isCosrePath(p), p).toBe(true);
    for (const p of ['/api/rollouts', '/api/problems/p1', '/api/problems/p1/affected', '/api/problems?x=/api/ai/', '/api/settings/airflow', '/api/dashboards/d1/panels',
      '/api/dashboards/from-template', '/api/settings/thanos', '/api/services/insight']) expect(isCosrePath(p), p).toBe(false);
  });
  it('istek, açıklama akışı, kart akışı ve dosya indirme aynı ayrımı kullanır', async () => {
    reply();
    const tr = `HTTP 400: ${JSON.stringify({ error: TR })}`;
    await expect(api.cosreRules()).rejects.toThrow(tr);
    await expect(api.insight('slow-query', 'x', { onDelta: () => {} })).rejects.toThrow(tr);
    await expect(api.runbookUpdateSuggestion('e1', { onDelta: () => {} })).rejects.toThrow(tr);
    await expect(api.aiEvalsetExport()).rejects.toThrow(tr);
    await expect(api.exportConfig()).rejects.toThrow('HTTP 400: {"error":"invalid JSON: EOF"}');
  });
});

describe('söz dizimi örnekleri', () => {
  it('EN metin Türkçedeki ayraçları korur', () => {
    expect(stdMsgText({ k: 'err.matchName' }, 'en')).toContain('http_server_request_duration_seconds_count{…} or {__name__="…"}');
    expect(stdMsgText({ k: 'req.navPath', a: { d: 'EOF' } }, 'en')).toBe('path: JSON [{service,name}] is expected: EOF');
  });
});

describe('pano şablonları ve hazır panolar', () => {
  it('şablon galerisi açıklaması ve etiketi', () => {
    const src = readFileSync(resolve(__dirname, '../../../internal/api/dashboard_templates.go'), 'utf8');
    const ids = [...new Set([...src.matchAll(/"(vm-[a-z-]+)"/g)].map(x => x[1]))];
    expect(ids).toHaveLength(4);
    for (const id of ids) {
      const tpl = { id, description: 'Türkçe açıklama', tags: ['servis', 'vm'] } as DashboardTemplate;
      expect(templateDescription(tpl, 'en')).not.toMatch(TR_CHARS);
      expect(templateDescription(tpl, 'tr')).toBe('Türkçe açıklama');
      expect(templateTags(tpl, 'en')).toEqual(['service', 'vm']);
      expect(templateTags(tpl, 'tr')).toEqual(['servis', 'vm']);
    }
  });
  const dep = seed['preset-dependencies'];
  const panels = [
    { id: 'row-kpi', type: 'row', title: dep['row-kpi'].tr, width: 4, config: {} },
    { id: 'intro', type: 'markdown', title: '', width: 4, config: { text: dep.intro.tr } },
    { id: 'rate-peer', type: 'spanmetric', title: 'Benim başlığım', width: 2, config: {} },
  ] as unknown as Panel[];
  it('EN: tohum metni çevrilir, kullanıcının düzenlediği ve kaydettiği kalır', () => {
    const before = JSON.stringify(panels);
    const out = seedPanels('preset-dependencies', panels, 'en');
    expect(out[0].title).toBe('Outbound traffic');
    expect((out[1].config as { text: string }).text).toBe(dep.intro.en);
    expect(out[2]).toBe(panels[2]);
    expect(JSON.stringify(panels)).toBe(before);
    expect(seedPanels('kullanici-panosu', panels, 'en')).toBe(panels);
    expect(seedPanels('preset-dependencies', panels, 'tr')).toBe(panels);
  });
  it('açıklama', () => {
    expect(seedDescription({ id: 'preset-dependencies', description: dep.description.tr }, 'en')).toBe(dep.description.en);
    expect(seedDescription({ id: 'preset-dependencies', description: dep.description.tr }, 'tr')).toBe(dep.description.tr);
    expect(seedDescription({ id: 'preset-dependencies', description: 'benim' }, 'en')).toBe('benim');
  });
});

it('değişiklik satırı: çözülen alarm öneki', () => {
  const r = { kind: 'alert_resolved', title: 'çözüldü · Yüksek hata' } as Parameters<typeof changeTitle>[0];
  expect(changeTitle(r, 'en')).toBe('resolved · Yüksek hata');
  expect(changeTitle(r, 'tr')).toBe(r.title);
});

it('env kapsamı gerekçesi tipi anahtar taşır', () => {
  const sc: Pick<HttpEnvScope, 'reason' | 'reasonMsg'> = { reason: 'süzgeç terimi yok', reasonMsg: { k: 'env.noTerm' } };
  expect(serverText(sc.reason, sc.reasonMsg, 'en')).toBe('no filter term');
});
