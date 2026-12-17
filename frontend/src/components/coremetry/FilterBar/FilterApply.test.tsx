// @vitest-environment jsdom
//
// FilterApply + useApplyShortcut + FilterUndo — filtre çubuğu FAZ 3 (karar 5
// "B"): bekleyen değişiklik "● uygulanmadı" ile görünür, Ara ya da ⌘Enter /
// Ctrl+Enter tek çağrı; Geri al bildirimi 8 sn, üstüne gelince durur.
import '@/test/radixJsdom';
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { FilterApply } from './FilterApply';
import { FilterUndo } from './FilterUndo';
import { useApplyShortcut } from './hooks';
import { UNDO_TIMEOUT_MS } from './fbParts';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let host: HTMLDivElement | null = null; let root: Root | null = null;
afterEach(() => { act(() => root?.unmount()); host?.remove(); root = null; host = null; document.body.innerHTML = ''; vi.useRealTimers(); });
const render = (el: React.ReactElement) => {
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  act(() => root!.render(el));
};

describe('FilterApply', () => {
  it('bekleyen yokken yalnız Ara; varken "● not applied"; tık onApply', () => {
    const onApply = vi.fn();
    render(<FilterApply data-pc-pin pending={false} onApply={onApply} />);
    expect(host!.textContent).toBe('Search');
    expect(host!.querySelector('[data-pc-pin]')).not.toBeNull();
    act(() => root!.render(<FilterApply pending onApply={onApply} />));
    expect(host!.querySelector('[role="status"]')!.textContent).toBe('● not applied');
    act(() => host!.querySelector('button')!.click());
    expect(onApply).toHaveBeenCalledTimes(1);
  });

  it('⌘Enter / Ctrl+Enter onApply; düz Enter değil', () => {
    const onApply = vi.fn();
    function H() { const onKeyDown = useApplyShortcut(onApply); return <div onKeyDown={onKeyDown}><input /></div>; }
    render(<H />);
    const inp = host!.querySelector('input')!;
    const press = (init: KeyboardEventInit) => act(() => { inp.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true, ...init })); });
    press({});
    expect(onApply).not.toHaveBeenCalled();
    press({ metaKey: true });
    press({ ctrlKey: true });
    expect(onApply).toHaveBeenCalledTimes(2);
  });
});

describe('FilterUndo', () => {
  it('8 sn sonra kapanır; üstüne gelince süre durur; Geri al çağrılır', () => {
    vi.useFakeTimers();
    const onDismiss = vi.fn(); const undo = vi.fn();
    render(<FilterUndo entry={{ id: 1, message: 'Filter removed', text: 'http.method = GET', undo }} onDismiss={onDismiss} />);
    const box = host!.querySelector('[role="status"]') as HTMLElement;
    expect(box.textContent).toContain('http.method = GET');
    act(() => { box.dispatchEvent(new MouseEvent('mouseover', { bubbles: true })); });
    act(() => { vi.advanceTimersByTime(UNDO_TIMEOUT_MS + 1000); });
    expect(onDismiss).not.toHaveBeenCalled();
    act(() => { box.dispatchEvent(new MouseEvent('mouseout', { bubbles: true })); });
    act(() => { vi.advanceTimersByTime(UNDO_TIMEOUT_MS); });
    expect(onDismiss).toHaveBeenCalledTimes(1);
    act(() => ([...host!.querySelectorAll('button')].find(b => b.textContent === 'Undo')!).click());
    expect(undo).toHaveBeenCalledTimes(1);
  });
});
