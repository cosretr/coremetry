import { enTerms } from '@/lib/enTerms';
import type { ReactNode } from 'react';
import { t, useLang } from '@/lib/i18n';

// SectionHead — v0.10.715 (Faz 2 dilim 1 R4: ui/ → coremetry/, değişmeden + `description`) (servis sekmeleri tasarım etüdü, mockup 3b03fe22,
// operatör onayı 2026-09-13). Sayfa içi bölüm başlığının TEK atomu: ad ·
// kaynak rozeti (hangi tablodan/depodan okunuyor) · ek rozetler (kapsam) ·
// çizgi · sağda sayı/tazelik ve eylemler. Details'in `.dtl-sech` mikro
// başlık dilini (uppercase, çizgi) temel alır; slotlar eklenir. Kaynak
// rozeti dürüstlük içindir: operatör "bu sayı nereden" sorusunu başlıktan
// okur. `id` ToC scroll-spy için elemanın kendisinde kalır.
export interface SectionHeadProps {
  id?: string;
  title: ReactNode;
  /** Başlık sayfanın dilinde değilse (büyük harfe çevirme dile bakar: i → İ). */
  titleLang?: 'en';
  /** Okunan kaynak (tablo/MV/depo adı) — mono rozet. */
  source?: string;
  /** Kapsam vb. ek rozetler (başlığın hemen sağında). */
  badges?: ReactNode;
  /** Sağ uç: sayı, tazelik, link. */
  meta?: ReactNode;
  /** Sağ uç: düğmeler. */
  actions?: ReactNode;
  /** Faz 2 dilim 1 R4 (G6, additive): başlığın ALTINDA bir satır açıklama
   *  (13px --text2). Verilmezse çıktı bugünküyle birebir aynı. */
  description?: ReactNode;
}

export function SectionHead({ id, title, titleLang, source, badges, meta, actions, description }: SectionHeadProps) {
  const lang = useLang();
  const head = (
    <div className="dtl-sech sec-head" id={id}>
      <span className="sec-head__title" lang={titleLang}>{enTerms(title)}</span>
      {source && <span className="badge b-gray sec-head__src" title={t('ui.t.sourceSectionReads', lang)}>{source}</span>}
      {badges}
      <span className="sec-head__rule" aria-hidden="true" />
      {meta && <span className="sec-head__meta">{meta}</span>}
      {actions && <span className="sec-head__actions">{actions}</span>}
    </div>
  );
  if (!description) return head;
  return (
    <>
      {head}
      <p className="-mt-1 mb-2.5 text-[length:var(--fs-md)] text-(--text2)">{description}</p>
    </>
  );
}
