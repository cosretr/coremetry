// chipText — filtre çubuğu FAZ 3. Geri al bildirimi ve son kullanılan hızlı
// çip, çipin kendisiyle AYNI düz dil işleç adını yazar ("şunlardan biri",
// "var" …; = ≠ ≥ ≤ simgeyle). Ham OP_SHORT ("IN", "EXISTS") yalnız çipe
// dönüşemeyen ifadede kalır (çip de onu ham gösterir).
import { opShort } from '@/components/coremetry/FilterBar/fbParts';
import { exprToChip } from '@/lib/filterChipExpr';
import { chipDisplay } from '@/lib/filterQuery';
import type { Lang } from '@/lib/i18n';
import type { FilterExpr } from '@/lib/types';

export function exprPlainText(f: FilterExpr, lang: Lang): string {
  const d = chipDisplay(f);
  const r = exprToChip(f);
  // Özel anahtarlar (statement, şekil) kendi gösterimini taşır; "=" orada boş.
  const op = r.ok && d.op !== '' ? opShort(r.chip.op, lang) : d.op;
  return `${d.key} ${op} ${d.value}`.replace(/\s+/g, ' ').trim();
}
