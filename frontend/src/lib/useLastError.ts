import { useState } from 'react';

// useLastError — hiç verisi olmayan sorgunun son hatası. Yeniden denenirken react-query durumu
// "bekliyor"a döner ve hatayı siler. Bekleme yalnız İLK okumada gerçektir; aksi hâlde kapı gövdeyi
// söker ya da öteki gözlemciyi kapatır, geri gelince aynı sorgu yine başlar ve istekler durmaz
// (2027-01-02: Altyapı'da 22 sn'de 53, Metrik'te saniyede 2-3 istek).
// `subject`: sorgunun konusu (servis, kapsam); değişince eski konunun hatası taşınmaz.
export function useLastError(q: { isError: boolean; isPending: boolean; error: unknown }, subject = ''): string | null {
  const [last, setLast] = useState<{ subject: string; error: string } | null>(null);
  const prev = last?.subject === subject ? last.error : null;
  const now = q.isError ? String(q.error) : q.isPending ? prev : null;
  if (now !== prev || (last !== null && last.subject !== subject)) setLast(now === null ? null : { subject, error: now });
  return now;
}
