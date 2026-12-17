// Dar kontrol hücreleri — 2026-12-17: Problems seçim kutusu (34 px), Endpoints aç/kapa
// oku (22 px) ve Traces Status rozeti hücre dolgusu yüzünden kırpılıyor, yanlarında
// anlamsız "…" çıkıyordu (1280 / 1440 / 1920'de ölçüldü).
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';
import { readLegacyCss } from './legacyCss';

const src = (p: string) => readFileSync(resolve(__dirname, '..', p), 'utf8');

describe('dar kontrol hücreleri kırpılmaz', () => {
  it('.cell-ctl dolgusuz ve "…"siz; yoğunluk kurallarını da yener', () => {
    expect(readLegacyCss().replace(/\s+/g, ' ')).toMatch(
      /tbody td\.cell-ctl, \[data-density\] tbody td\.cell-ctl, thead th\.cell-ctl, \[data-density\] thead th\.cell-ctl \{[^}]*padding-left: 0; padding-right: 0;[^}]*text-overflow: clip;/);
  });
  it.each(['pages/Inbox.tsx', 'pages/Endpoints.tsx'])('%s başlık ve satırda .cell-ctl kullanır', p => {
    expect(src(p)).toContain('<th className="cell-ctl"');
    expect(src(p)).toContain('<td className="cell-ctl"');
  });
  it('Traces Status kolonu sığdırmada rozetin altına inmez', () => {
    expect(src('pages/Traces.tsx')).toContain("id === 'status' ? { minWidth: COL_W.status }");
  });
});
