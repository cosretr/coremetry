// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const m = vi.hoisted(() => ({ info: [] as string[], error: [] as string[], bundle: 0 }));
vi.mock('@/lib/toast', () => ({ toast: { info: (s: string) => m.info.push(s), error: (s: string) => m.error.push(s) } }));
vi.mock('@/lib/api', () => ({ api: { exportTriageBundle: () => { m.bundle++; } } }));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' }));
import { ExportButton } from './ExportButton';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let host: HTMLDivElement; let root: Root;
beforeEach(() => { m.info = []; m.error = []; m.bundle = 0; host = document.body.appendChild(document.createElement('div')); root = createRoot(host); });
afterEach(() => { act(() => root.unmount()); host.remove(); });
const click = (el: Element) => act(async () => {
  el.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true, button: 0 }));
  (el as HTMLElement).click();
});

describe('ExportButton', () => {
  it('admin değilse tek tık listeyi indirir; eksik dosya ve hata sessiz kalmaz', async () => {
    const onExport = vi.fn().mockResolvedValueOnce(false).mockResolvedValueOnce(true).mockRejectedValueOnce(new Error('HTTP 500'));
    act(() => root.render(<ExportButton full={false} onExport={onExport} />));
    const b = host.querySelector('button')!;
    await click(b);
    expect([onExport.mock.calls.length, m.info.length]).toEqual([1, 0]);
    await click(b);
    expect(m.info[0]).toContain('Dosya eksik');
    await click(b);
    expect(m.error[0]).toContain('HTTP 500');
    expect(b.disabled).toBe(false);
  });
  it('admin menüsünde liste ve 30 günlük paket ayrı', async () => {
    const onExport = vi.fn().mockResolvedValue(false);
    act(() => root.render(<ExportButton full onExport={onExport} />));
    await click(host.querySelector('button')!);
    const items = [...document.querySelectorAll('[role="menuitem"]')];
    expect(items.map(i => i.textContent)).toEqual(['Bu liste (CSV)', 'Hepsi, son 30 gün (ZIP)']);
    await click(items[1]);
    expect([m.bundle, onExport.mock.calls.length]).toEqual([1, 0]);
  });
});
