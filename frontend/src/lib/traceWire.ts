// traceWire.ts — v0.10.2546 (operator-reported, prod: kısmi trace yanıtı
// ~67 MB). Sunucu (internal/api/trace_wire.go) kaynak özniteliklerini tekil
// gönderir: gövdede `resources` + her span'de `resIdx`. Bu çözücü TEK noktada
// (api.trace / api.traceBundle) geri açar: span.resourceAttributes okuyan
// kod değişmez; aynı kaynağı taşıyan span'ler AYNI nesneyi paylaşır (salt
// okunur kullanılır; kimse span.resourceAttributes'ı yerinde değiştirmez).
// Eski biçimli gövde (resources yok) aynen geçer.

import type { SpanRow } from './types';

type WireSpan = SpanRow & { resIdx?: number };

export function expandTraceResources<T extends { spans?: SpanRow[] | null; resources?: Array<Record<string, string>> }>(d: T): T {
  const res = d?.resources;
  if (!d || !Array.isArray(res) || !Array.isArray(d.spans)) return d;
  for (const sp of d.spans as WireSpan[]) {
    if (typeof sp.resIdx === 'number') {
      sp.resourceAttributes = res[sp.resIdx] ?? {};
      delete sp.resIdx;
    }
  }
  delete d.resources;
  return d;
}
