import { useEffect, useRef } from 'react';

interface Held<T> { subject: string; from: number; to: number; rows: T[] }

// useHeldQueries: useQueries, anahtar değişince önceki cevabı tutmaz (main.tsx'teki genel
// keepPreviousData yalnız useQuery'de işler). Otomatik yenileme pencereyi kaydırınca kartlar bir an
// kayboluyor, sayfa kısalıyor ve alttaki paneller görünür sayılıp sorgu atıyordu (v1.0.63).
// Yalnız KAYAN pencerede tutar: aralık gerçekten değişirse eski veri yeni eksende çizilmez.
// `each`: sorgular birbirinden bağımsızsa her satır kendi cevabı gelince yenilenir; aksi hâlde
// hepsi birlikte (kullanılan / üst sınır gibi çiftler iki ayrı pencereden karışmasın).
export function useHeldQueries<T extends { isPending: boolean }>(
  queries: T[], subject: string, from: number, to: number, each = false,
): T[] {
  const held = useRef<Held<T> | null>(null);
  const h = held.current;
  const pending = queries.some(q => q.isPending);
  const usable = pending && !!h && h.subject === subject && h.rows.length === queries.length
    && Math.max(Math.abs(from - h.from), Math.abs(to - h.to)) <= (to - from) / 2;
  const rows = !usable || !h ? queries
    : each ? queries.map((q, i) => (q.isPending ? h.rows[i] : q))
      : h.rows;
  useEffect(() => {
    if (!pending) held.current = { subject, from, to, rows: queries };
  }, [pending, subject, from, to, queries]);
  return rows;
}
