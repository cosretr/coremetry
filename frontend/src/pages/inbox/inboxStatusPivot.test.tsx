// @vitest-environment jsdom
//
// v0.10.2476 (operatör: "problemler kapanınca ayrıca gözüksün aktifler
// arasında kalmasın") — Problems durum pivotu: Açık · Kapanan · Susturulan ·
// Tümü; ?status=closed codec'i; Kapanan satırının zaman hücresi.
import { describe, it, expect, vi } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

vi.mock('uplot', () => ({ default: function UPlot() {} })); // InboxCells → ProblemDetail zinciri
import { renderToStaticMarkup } from 'react-dom/server';
import { STATUS_PIVOTS, STATUS_LABEL, INBOX_STATUS_CODEC } from './inboxFilters';
import { ClosedWhen } from './InboxCells';
import { inboxCols } from './inboxColumns';
import { t } from '@/lib/i18n';

describe('Problems durum pivotu', () => {
  it('sıra Açık · Kronik · Kapanan · Susturulan · Tümü, iki dilde', () => {
    expect(STATUS_PIVOTS).toEqual(['open', 'chronic', 'closed', 'ignored', 'all']);
    expect(STATUS_PIVOTS.map(s => t(STATUS_LABEL[s], 'tr'))).toEqual(['Açık', 'Kronik', 'Kapanan', 'Susturulan', 'Tümü']);
    expect(STATUS_PIVOTS.map(s => t(STATUS_LABEL[s], 'en'))).toEqual(['Open', 'Chronic', 'Closed', 'Ignored', 'All']);
  });

  it('?status codec: closed okunur/yazılır, varsayılan ve bozuk değer açık', () => {
    expect(INBOX_STATUS_CODEC.decode('closed')).toBe('closed');
    expect(INBOX_STATUS_CODEC.decode(null)).toBe('open');
    expect(INBOX_STATUS_CODEC.decode('resolved')).toBe('open');
    expect(INBOX_STATUS_CODEC.encode('closed')).toBe('closed');
    expect(INBOX_STATUS_CODEC.encode('open')).toBe(''); // varsayılan → param silinir
  });

  // Liste şablonu K26 (a), 2026-12-18 — sayfa altı "Kapananlar · Susturulanlar" bağlantıları
  // kalktı. Kanıt: bağlantıların yazabildiği her `status` değeri (closed, ignored) Durum
  // süzgecinin seçeneği; süzgeç aynı paramı aynı codec'le yazar ve okur (render pini:
  // Inbox.listPage.test "K26").
  it('Durum süzgeci sayfa altı bağlantılarının her durumunu yazar; bağlantılar yok', () => {
    for (const s of ['closed', 'ignored'] as const) {
      expect(STATUS_PIVOTS).toContain(s);
      expect(INBOX_STATUS_CODEC.decode(INBOX_STATUS_CODEC.encode(s))).toBe(s);
    }
    const page = readFileSync(join(__dirname, '..', 'Inbox.tsx'), 'utf8');
    expect(page).not.toContain('inboxStatusHref');
    expect(page).not.toContain('ib-foot');
    expect(page).toContain("const setStatusFilter = (s: InboxStatus) => setParam('status', INBOX_STATUS_CODEC.encode(s) || null);");
    // pivot ana çubukta, codec'ten okunur ve sunucuya gider (anahtar = filter nesnesi)
    expect(page).toContain("INBOX_STATUS_CODEC.decode(searchParams.get('status'))");
    expect(page).toContain('status: statusFilter,');
  });

  it('Kapanan görünümünde zaman kolonu "Kapandı"', () => {
    expect(inboxCols('tr', true).find(c => c.id === 'firstSeen')?.label).toBe('Kapandı');
    expect(inboxCols('tr').find(c => c.id === 'firstSeen')?.label).toBe('Ne zamandan beri');
  });

  it('kapanış anı + süre çizilir', () => {
    const start = 1_800_000_000e9;
    const html = renderToStaticMarkup(<ClosedWhen startedAt={start} resolvedAt={start + 47 * 60e9} lang="tr" />);
    expect(html).toContain('47 min sürdü') // v0.10.2484 — lib/format/duration;
    const en = renderToStaticMarkup(<ClosedWhen startedAt={start} resolvedAt={start + 2 * 3600e9} lang="en" />);
    expect(en).toContain('lasted 2 h');
  });
});
