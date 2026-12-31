// v0.10.415 — log arama denetimi B1: üç yüzey de sunucunun 200 {degraded}
// sözleşmesini OKUR. Kaynak pini (Logs.prefs.test deseni): bayrağı okuyan
// satır kaybolursa yavaş backend gene "No logs found" gibi görünür.
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const read = (p: string) => readFileSync(resolve(__dirname, p), 'utf8');

describe('degraded log backend surfaces (B1)', () => {
  it('Logs.tsx: rozet + degraded boş durum + normal boş durum kapısı', () => {
    const src = read('./Logs.tsx');
    // v0.10.1498 — rozet LogsNotices'a taşındı (aynı kapı; `data` = staticQ.data).
    expect(read('./logs/LogsNotices.tsx')).toContain("!live && !!data?.degraded && (");
    expect(src).toContain('data={live ? liveNotes : staticQ.data} />');
    // v0.10.967 — tablo standardı T12: degraded boş durumu artık tablonun
    // içinde hata satırı (⚠ + ↻ Retry); kapı aynı, metin logsState'te.
    // Metin katalogda: kaynak anahtarı okur, TR değeri katalogda aynen.
    expect(src).toContain("message: tf('logs.x.slowList', uiLang");
    expect(read('../lib/i18n.tr.ts')).toContain('Log backend yavaş — bu liste eksik: {reason}.');
    expect(src).toContain("(live || !staticQ.data?.degraded) ? (");
  });
  it('ProblemLogEvidence: degraded → partial → boş sırası (v0.10.452)', () => {
    const src = read('../features/anomalies/ProblemLogEvidence.tsx');
    // v0.10.967 — tablo standardı T12 (dilim 5): durumlar tablonun İÇİNDE.
    // Sıra aynı: degraded (hata satırı, "hiçbir sayı gerçek değil") → partial
    // notu (degraded değilken) → boş (en son dal); satırlar degraded'da çizilmez.
    expect(src).toMatch(/d\?\.degraded \? \{\s*kind: 'error'/);
    // v0.10.2286 — metin katalogda: kaynak anahtarı okur, TR değeri katalogda aynen.
    expect(src).toContain("message: tf('plog.degraded', lang");
    expect(read('../lib/i18n.tr.ts')).toContain("'plog.degraded': 'Log kanıtı alınamadı: log arka ucu yavaş ya da ulaşılamıyor, hiçbir sayı gerçek değil ({r})'");
    expect(src).toContain('d?.partial && !d.degraded && !q.isError &&');
    expect(src).toContain('!d.degraded && rows.length > 0');
    expect(src).toMatch(/: \{ kind: 'empty', message: tf\('plog\.empty'/);
  });
  it('FieldSidebar: degraded ve partial "değer yok" ile karışmaz', () => {
    const src = read('../components/coremetry/logs/FieldSidebar.tsx'); // v0.10.1853
    expect(src).toContain('d?.degraded &&');
    expect(src).toContain('d?.partial &&');
    expect(src).toContain('d && !none && !d.degraded && d.values.length === 0');
  });
  it('LogContextModal: degraded state okunur, sıfırlanır, çizilir', () => {
    const src = read('../components/LogContextModal.tsx');
    // 2026-11-21 — durum artık useLogsContext'ten TÜRETİLİYOR (setState yok):
    // degraded yalnız başarılı cevapta, hata/yükleniyorken null.
    expect(src).toContain("const degraded: string | null = !ctxQ.isError && ctx?.degraded ?");
    expect(src).toContain(": null;");
    expect(src).toContain('{degraded && (');
  });
});
