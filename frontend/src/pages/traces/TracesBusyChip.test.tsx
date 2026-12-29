// @vitest-environment jsdom
//
// TracesBusyChip — Operator-reported 2026-12-18: sorgu sürerken görünür gösterge.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { TracesBusyChip, busyChipSecs, BUSY_CHIP_DELAY_MS } from './TracesBusyChip';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

function render(el: React.ReactElement) {
  const container = document.createElement('div');
  document.body.appendChild(container);
  const root = createRoot(container);
  act(() => root.render(el));
  return { container, unmount: () => act(() => root.unmount()) };
}

describe('busyChipSecs', () => {
  it('kısa beklemede süre yazılmaz, 2 saniyeden itibaren tam saniye', () => {
    expect(busyChipSecs(0)).toBeNull();
    expect(busyChipSecs(1999)).toBeNull();
    expect(busyChipSecs(2000)).toBe(2);
    expect(busyChipSecs(7400)).toBe(7);
  });
});

describe('TracesBusyChip', () => {
  beforeEach(() => { vi.useFakeTimers(); });
  afterEach(() => { vi.useRealTimers(); });

  it('hızlı yanıtta yanıp sönmez: gecikmeden önce hiçbir şey çizmez', () => {
    const { container } = render(<TracesBusyChip lang="tr" />);
    expect(container.querySelector('[data-traces-busy]')).toBeNull();
    act(() => { vi.advanceTimersByTime(BUSY_CHIP_DELAY_MS - 1); });
    expect(container.querySelector('[data-traces-busy]')).toBeNull();
  });

  it('gecikmeden sonra durum satırı olarak görünür; yüzde yazmaz', () => {
    const { container } = render(<TracesBusyChip lang="tr" />);
    act(() => { vi.advanceTimersByTime(BUSY_CHIP_DELAY_MS); });
    const chip = container.querySelector('[data-traces-busy]');
    expect(chip).not.toBeNull();
    expect(chip?.getAttribute('role')).toBe('status');
    expect(chip?.textContent).toContain('aranıyor');
    expect(chip?.textContent).not.toContain('%');
    expect(container.querySelector('.trl-loading-secs')?.textContent).toBe('2 sn');
  });

  it('uzun beklemede geçen saniyeyi yazar', () => {
    const { container } = render(<TracesBusyChip lang="en" />);
    act(() => { vi.advanceTimersByTime(3100); });
    expect(container.querySelector('.trl-loading-secs')?.textContent).toBe('3 s');
    expect(container.querySelector('[data-traces-busy]')?.textContent).toContain('Searching traces');
  });

  it('kaldırılınca zamanlayıcı bırakmaz', () => {
    const { unmount } = render(<TracesBusyChip lang="tr" />);
    unmount();
    expect(vi.getTimerCount()).toBe(0);
  });
});
