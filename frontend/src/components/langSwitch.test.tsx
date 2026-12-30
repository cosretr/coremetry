// @vitest-environment jsdom
//
// Derlenmiş sayfalar (Logs / Traces / Service, 'use memo') çocuk öğelerini
// önbelleğe alır; sayfa dilden yeniden çizilse de çocuk çizilmez. Bu yüzden
// uiT kullanan çocuk dile KENDİSİ abone olur. Üst öğe burada hiç yeniden çizilmez.
import '@/test/pageJsdom';
import { afterEach, describe, expect, it } from 'vitest';
import { act, type ReactElement } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { setUserLang } from '@/lib/i18n';
import { CopyButton } from './CopyButton';
import { DensityToggle } from './DensityToggle';
import { FilterGroupBuilder } from './FilterGroupBuilder';
import { QueryError, QueryErrorInline } from './QueryError';
import { ThemeToggle } from './ThemeToggle';
import { TrendDelta } from './TrendDelta';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let root: Root | null = null;
afterEach(() => { act(() => { root?.unmount(); setUserLang(null); }); root = null; });

describe('çocuk bileşen dile kendisi abone', () => {
  it.each<[string, ReactElement, string, string]>([
    ['QueryError', <QueryError onRetry={() => {}} />, 'Sorgu', 'Query failed'],
    ['QueryErrorInline', <QueryErrorInline />, 'Sorgu', 'Query failed'],
    ['CopyButton', <CopyButton value="x" />, 'Kopyala', 'Copy'],
    ['FilterGroupBuilder', <FilterGroupBuilder value={{ join: 'AND', items: [] } as never} onChange={() => {}} />, 'Grup ekle', 'group'],
    ['ThemeToggle', <ThemeToggle />, 'tema seç', 'choose a theme'],
    ['DensityToggle', <DensityToggle />, 'Sıklık', 'Density'],
    ['TrendDelta', <TrendDelta cur={100} prior={1421.84} kind="neutral" />, '1.421,8', '1,421.8'],
  ])('%s', (_n, el, tr, en) => {
    setUserLang('tr');
    const host = document.createElement('div');
    root = createRoot(host);
    act(() => root!.render(<MemoryRouter>{el}</MemoryRouter>));
    expect(host.innerHTML).toContain(tr);
    act(() => setUserLang('en'));
    expect(host.innerHTML).toContain(en);
    expect(host.innerHTML).not.toContain(tr);
  });
});
