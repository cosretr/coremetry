// @vitest-environment jsdom
//
// TraceChainBody.longlog — v0.10.2524 (operatör: "Bazı loglar daha uzun, çok satırlı olabiliyor";
// "Sınırlama kendini"). Belirleyici log satırı satırlarını korur (pre-wrap) ve 40 satıra dek TAM görünür;
// ötesinde tek düğme (devamı / kısalt, aria-expanded) açar ve kapatır; kısa satırda düğme yok; kapalı
// ayrıntı listesinde tek satır.
import { describe, it, expect, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { TraceChainBody } from './TraceChainBody';
import type { TraceEvidenceView } from '@/lib/types';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const JSON12 = ['{', '  "errors": [', '    {', '      "field": "session_id",', '      "code": "NOT_FOUND_CODE",',
  '      "message": "session expired"', '    }', '  ],', '  "traceRef": "r-1001",', '  "retryable": false,', '  "status": 404', '}'].join('\n');
const LINES60 = Array.from({ length: 60 }, (_, i) => `step ${String(i + 1).padStart(2, '0')}: ledger posting check`).join('\n');

const VIEW: TraceEvidenceView = {
  style: 'zincir', spans: 2, totalSpans: 2, logRows: 3, logState: 'rows', oracleRows: 0, fallback: 'x',
  logIndex: [
    { id: 'L1', tsNs: 1, service: 'card-api', level: 'ERROR', key: JSON12 },
    { id: 'L2', tsNs: 2, service: 'card-api', level: 'INFO', key: 'card list request received' },
    { id: 'L3', tsNs: 3, service: 'ledger-core', level: 'WARN', key: LINES60 },
  ],
  logsReviewed: { total: 3, sent: 3 },
};
const TEXT = 'Bağımlılık hatası\nKARAR: a.\nLOGLAR: b.\nBelirleyici satır: L1, L3\nSonraki adım:\n- c.';

let root: Root;
let host: HTMLDivElement;
const mount = (text: string) => act(() => root.render(<MemoryRouter><TraceChainBody text={text} busy={false} view={VIEW} traceId="t" /></MemoryRouter>));
beforeEach(() => {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  mount(TEXT);
});
afterEach(() => {
  act(() => root.unmount());
  host.remove();
});

const rows = () => [...host.querySelectorAll<HTMLElement>('[data-tc-decrow]')];

describe('TraceChainBody uzun log', () => {
  it('12 satırlık JSON gövdesi satırlarıyla TAM görünür, düğme yok; kodlar vurgulu', () => {
    const [json] = rows();
    const text = json.querySelector<HTMLElement>('[data-tc-logtext]')!;
    expect(text.style.whiteSpace).toBe('pre-wrap');
    expect(text.textContent).toBe(JSON12);
    expect(json.querySelector('button')).toBeNull();
    expect(json.querySelectorAll('code').length).toBeGreaterThan(0);
  });

  it('40 satırdan uzun kayıt: 40 satır + düğme; açar ve kapatır (aria-expanded)', () => {
    const long = rows()[1];
    const text = () => long.querySelector<HTMLElement>('[data-tc-logtext]')!.textContent!;
    expect(text().split('\n')).toHaveLength(40);
    const btn = long.querySelector<HTMLButtonElement>('button[data-tc-logtoggle]')!;
    expect(btn.type).toBe('button');
    expect(btn.getAttribute('aria-expanded')).toBe('false');
    expect(btn.textContent).toBe('devamı');
    act(() => btn.click());
    expect(btn.getAttribute('aria-expanded')).toBe('true');
    expect(btn.textContent).toBe('kısalt');
    expect(text()).toBe(LINES60);
    act(() => btn.click());
    expect(btn.getAttribute('aria-expanded')).toBe('false');
    expect(text().split('\n')).toHaveLength(40);
  });

  it('kısa kayıtta düğme yok', () => {
    mount('Bağımlılık hatası\nKARAR: a.\nBelirleyici satır: L2');
    const [short] = rows();
    expect(short.querySelector('button')).toBeNull();
    expect(short.querySelector('[data-tc-logtext]')!.textContent).toBe('card list request received');
  });

  it('kapalı ayrıntı listesinde tek satır (ilk satır + …)', () => {
    const li = [...host.querySelectorAll<HTMLElement>('[data-tc-logline]')];
    expect(li).toHaveLength(3);
    expect(li[0].textContent).toContain('{…');
    expect(li[0].textContent).not.toContain('\n');
    expect(li[0].style.whiteSpace).toBe('nowrap');
    expect(li[0].style.textOverflow).toBe('ellipsis');
    expect(li[1].textContent).toContain('card list request received');
  });
});
