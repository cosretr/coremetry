import type { ReactNode } from 'react';
import { Button } from '@/components/shadcn/button';
import { t, tf, type Lang } from '@/lib/i18n';

// TableViewBar — v0.10.2141 (servis sekmeleri sadeleştirme S3,
// docs/frontend/service-tabs-plan.md; mockup operatör onayı 2026-11-13).
// Sadeleştirilmiş kayıt tablosunun ALT satırı: katlanan normal satırların
// cümlesi ("N daha, hepsi normal · hepsini göster"), "Tüm kolonlar" düğmesi
// ve küçük "kaynak" satırı (eski başlık rozeti — "bu sayı nereden" sorusu
// kaybolmaz, yalnız yer değiştirir; CollapsedSection ile aynı dil).
//
// Hiçbir şey çekmez, hiçbir şey saklamaz: katlama (lib/normalFold) ve kolon
// modeli (useDataTable columnModel.hidden) çağıranda; kalıcılık çağıranda.
export interface TableViewBarProps {
  /** Katlanabilir (normal) satır sayısı; 0 ise satır cümlesi çizilmez. */
  foldable: number;
  /** Katlanan satırlar şu an görünüyor mu. */
  expanded: boolean;
  onExpandedChange: (expanded: boolean) => void;
  /** "Tüm kolonlar" açık mı; verilmezse düğme çizilmez. */
  allColumns?: boolean;
  onAllColumnsChange?: (all: boolean) => void;
  /** Okunan kaynak — tablonun altındaki "kaynak" satırı. */
  source?: ReactNode;
  /** v0.10.2189 — arayüz dili; verilmezse bugünkü Türkçe metin (çağıran sayfa geçer). */
  lang?: Lang;
}

// AllColumnsToggle — 2026-12-14: "Tüm kolonlar" düğmesinin tek tanımı. Katlanan
// satırı olmayan tabloda alt satır yalnız bu düğme için açılmaz; çağıran onu
// bölüm başlığının eylem yuvasına koyar (ServiceInfraTab).
export function AllColumnsToggle({ value, onChange, lang = 'tr' }: { value: boolean; onChange: (all: boolean) => void; lang?: Lang }) {
  return (
    <Button variant="outline" size="xs" aria-pressed={value} onClick={() => onChange(!value)}>
      {t('tableView.allColumns', lang)}
    </Button>
  );
}

/** Uzun, katlanan satırı olmayan listede (Clusters node / namespace / pod) düğme tablonun
 *  ÜSTÜNDE, sağda: altta dursa görmek için listenin sonuna kaydırmak gerekir. */
export function AllColumnsBar(props: { value: boolean; onChange: (all: boolean) => void; lang?: Lang }) {
  return <div className="mb-1.5 flex justify-end"><AllColumnsToggle {...props} /></div>;
}

export function TableViewBar({ foldable, expanded, onExpandedChange, allColumns, onAllColumnsChange, source, lang = 'tr' }: TableViewBarProps) {
  const hasCols = allColumns !== undefined && !!onAllColumnsChange;
  if (foldable <= 0 && !hasCols && !source) return null;
  return (
    <div className="mt-1.5 flex flex-col gap-1 text-[length:var(--fs-xs)] text-(--text3)">
      {(foldable > 0 || hasCols) && (
        <div className="flex min-h-6 items-center gap-1">
          {foldable > 0 && (expanded ? (
            <Button variant="link" size="xs" className="px-0" onClick={() => onExpandedChange(false)}>
              {tf('tableView.hide', lang, { n: foldable })}
            </Button>
          ) : (
            <>
              <span>{tf('tableView.more', lang, { n: foldable })}</span>
              <Button variant="link" size="xs" className="px-0" onClick={() => onExpandedChange(true)}>
                {t('tableView.showAll', lang)}
              </Button>
            </>
          ))}
          <span className="flex-1" />
          {hasCols && <AllColumnsToggle value={allColumns} onChange={onAllColumnsChange} lang={lang} />}
        </div>
      )}
      {source && <p className="m-0">{t('tableView.source', lang)} {source}</p>}
    </div>
  );
}
