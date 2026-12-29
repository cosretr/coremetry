import type { ReactNode } from 'react';

// Son çizilen üst çubuk. Sayfa kodu inerken RouteFallback onu gidilen sayfanın başlığıyla
// yeniden çizer: menü ve üst çubuk sayfa geçişinde kaybolmaz. Kabuk Topbar'ı içe AKTARMAZ
// (ilk yükleme bütçesi); Topbar kendini buraya yazar.
type DrawTopbar = (title: string) => ReactNode;

let draw: DrawTopbar | null = null;
export const rememberTopbar = (d: DrawTopbar | null) => { draw = d; };
export const drawLastTopbar = (title: string): ReactNode => draw?.(title) ?? null;
