// UnitValue — biçimlenmiş "850 ms" / "1,2 bin" değerini sayı + sabit genişlikte soluk
// birim olarak basar; "ms" ile "s" alt alta gelince sayıların son hanesi hizalı kalır.
// Metin içeriği değişmez (kopyalama ve ekran okuyucu aynı dizeyi görür).

/** SAF: son boşluktan ayırır; birim yoksa (tek parça) unit boş. */
export function splitUnit(text: string): { num: string; unit: string } {
  const i = text.lastIndexOf(' ');
  return i < 0 ? { num: text, unit: '' } : { num: text.slice(0, i), unit: text.slice(i + 1) };
}

export function UnitValue({ text, pad = false }: {
  text: string;
  /** Birimsiz değerde de birim yeri açık kalsın (aynı sütunda "512" ile "1,2 bin"). */
  pad?: boolean;
}) {
  const { num, unit } = splitUnit(text);
  if (!unit && !pad) return <>{num}</>;
  return (
    <span className="whitespace-nowrap">
      {num}{unit && ' '}
      <span className={unit
        ? 'inline-block min-w-[19px] text-left text-[12px] text-(--text3)'
        : 'ml-[3px] inline-block w-[19px]'}>{unit}</span>
    </span>
  );
}
