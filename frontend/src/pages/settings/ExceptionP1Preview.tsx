import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/shadcn/table';
import { count } from '@/lib/format/number';
import { useExceptionP1Preview } from '@/lib/queries';
import type { ExceptionP1Counts } from '@/lib/types';
import { humanize } from './shared';

// ExceptionP1Preview — eski ve yeni P1 kuralında kaç grubun P1 olduğu, yan yana;
// hangi kural açık olursa olsun iki sayı da durur. Kural ve gerekçesi:
// internal/chstore/exception_p1_entry.go.
const total = (c: ExceptionP1Counts) => c.now - c.chronic;

/** `rev`: triyaj ayarı her kaydedildiğinde artar, sayım yeni eşikle okunur. */
export function ExceptionP1Preview({ rev }: { rev: number }) {
  const { data, error } = useExceptionP1Preview(rev);
  if (error) return <div className="text-[length:var(--fs-xs)] text-(--warn)">P1 sayımı okunamadı: {humanize(error)}</div>;
  if (!data) return null;
  const min = count(data.p1MinOccurrences, 'tr');
  const rows: { label: string; value: (c: ExceptionP1Counts) => number; part?: boolean }[] = [
    { label: 'Eski kuralda P1', value: c => c.now },
    { label: 'Yeni kuralda P1', value: total },
    { label: `İlk ${data.entryDays} gününde ${min} olayı geçen`, value: c => c.new, part: true },
    { label: `Elle kapatıldıktan sonra ${data.entryDays} gün içinde ${min} kez geri gelen`, value: c => c.returned, part: true },
    { label: 'Patlama', value: c => c.burst, part: true },
    { label: `Bir saatte olağanının ${data.surgeFactor} katına ve en az ${data.surgeMinHour} olaya çıkan`, value: c => c.surge, part: true },
    { label: 'Kronik (yeni kuralda P1 değil)', value: c => c.chronic },
  ];
  return (
    <section aria-label="İki kuralda P1 sayısı" className="border-l-2 border-(--border) pl-3">
      <div className="text-[length:var(--fs-sm)] font-semibold">İki kuralda P1 sayısı</div>
      <div className="mb-2 text-[length:var(--fs-xs)] leading-normal text-(--text3)">
        {data.active ? 'Şu an yeni kural geçerli.' : 'Şu an eski kural geçerli.'} P1&apos;e giren grup kapatılana kadar P1
        kalır. Oracle grupları kendi kuralıyla çalışır, burada yok.
        {!data.tracked && ' Veritabanı kolonu henüz eklenmedi, yeni kural o eklenince başlar.'}
        {data.capped && ' Çok fazla grup var, sayılar en az bu kadardır.'}
      </div>
      {/* Statik tablo (T1): 7 sabit satır, sıralanmaz. */}
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Grup sayısı</TableHead>
            <TableHead className="text-right">Exceptions</TableHead>
            <TableHead className="text-right">HTTP hataları</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map(r => (
            <TableRow key={r.label}>
              <TableCell className={r.part ? 'pl-6 whitespace-normal text-(--text2)' : 'whitespace-normal font-medium'}>{r.label}</TableCell>
              <TableCell className="text-right tabular-nums">{count(r.value(data.exceptions), 'tr')}</TableCell>
              <TableCell className="text-right tabular-nums">{count(r.value(data.httpErrors), 'tr')}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </section>
  );
}
