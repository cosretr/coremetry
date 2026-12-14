import { useState } from 'react';
import { CollapsedSection } from '@/components/coremetry/CollapsedSection';
import { t, tf, useLang, type Lang } from '@/lib/i18n';
import { clusterWord } from './infraSummary';

// InfraSourceNote — v0.10.2145 (servis sekmeleri S6, docs/frontend/
// service-tabs-plan.md §3; mockup operatör onayı 2026-11-13). Infrastructure
// sayfasının ALTINDA kapalı tek satır: eskiden tablo başlıklarında duran
// kaynak rozetleri (E / T / E+T, eşleşme kuralı, unmapped, topk kısmi,
// "entity katmanı okunamadı") burada düz cümle. Hiçbiri silinmedi; yalnız
// varsayılan görünümden çıktı. Hiçbir şey çekmez — yanıtlar çağıranda.
export interface InfraSourceNoteProps {
  entityEnabled: boolean;
  /** Eşleşme kuralı cümlesi ("k8s.namespace=… · deploy" ya da pod adı kalıbı). */
  match: string;
  /** Pod sayıları, kaynağa göre. */
  counts: { both: number; entity: number; thanos: number };
  scanned: string;
  unmapped: string[];
  ambiguous: string[];
  statusNotes: string[];
  truncated: string[];
  unreachable: string[];
  /** Thanos kaynak listesi yenilemesi düştü (önbellekteki liste duruyor). */
  sourcesError: string;
  entityError: string;
}

/**
 * Kapalı satırın cümlesi. Uyarı / hata varken onları ADLARIYLA sayar: kapalı
 * satır bir okuma hatasını gizleyemez (eski başlık rozetlerinin görünürlüğü).
 */
export function infraSourceSummary(p: Pick<InfraSourceNoteProps, 'unmapped' | 'statusNotes' | 'truncated' | 'unreachable' | 'sourcesError' | 'entityError'>, lang: Lang = 'tr'): string {
  const flags: string[] = [];
  const n = (key: string, k: number) => flags.push(tf(key, lang, { n: k, clW: clusterWord(k, lang) }));
  if (p.sourcesError) flags.push(t('svcinfra.srcn.sourcesErr', lang));
  if (p.unreachable.length > 0) n('svcinfra.srcn.unreach', p.unreachable.length);
  if (p.entityError) flags.push(t('svcinfra.srcn.entityErr', lang));
  if (p.truncated.length > 0) n('svcinfra.srcn.trunc', p.truncated.length);
  if (p.unmapped.length > 0) n('svcinfra.srcn.unmapped', p.unmapped.length);
  if (p.statusNotes.length > 0) n('svcinfra.srcn.notes', p.statusNotes.length);
  if (flags.length > 0) return tf('svcinfra.srcn.flags', lang, { flags: flags.join(' · ') });
  return t('svcinfra.srcn.plain', lang);
}

export function InfraSourceNote(p: InfraSourceNoteProps) {
  const [open, setOpen] = useState(false);
  const lang = useLang();
  return (
    <CollapsedSection id="infra-source" title={t('svcinfra.srcn.title', lang)} open={open} onOpenChange={setOpen}
      summary={infraSourceSummary(p, lang)}>
      <ul className="infra-src">
        <li>{t('svcinfra.srcn.thanos', lang)} <span className="mono">{p.match}</span>. {p.scanned}</li>
        <li>{t(p.entityEnabled ? 'svcinfra.srcn.spans' : 'svcinfra.srcn.entityOff', lang)}</li>
        {p.entityEnabled && (
          <li>
            {t('svcinfra.srcn.cLead', lang)} <b>{p.counts.both}</b> {t('svcinfra.srcn.cBoth', lang)} <b>{p.counts.entity}</b> {t('svcinfra.srcn.cEntity', lang)}{' '}
            <b>{p.counts.thanos}</b> {t('svcinfra.srcn.cThanos', lang)} {t('svcinfra.srcn.cBadge', lang)}
          </li>
        )}
        {p.unmapped.length > 0 && (
          <li className="cell-warn">{t('svcinfra.srcn.unmappedA', lang)} <span className="mono">{p.unmapped.join(', ')}</span> {t('svcinfra.srcn.unmappedB', lang)}</li>
        )}
        {p.ambiguous.length > 1 && (
          <li className="cell-warn">{tf('svcinfra.srcn.ambiguous', lang, { n: p.ambiguous.length })}</li>
        )}
        {p.statusNotes.map(n => <li key={n} className="cell-warn">{n}</li>)}
        {p.truncated.length > 0 && (
          <li className="cell-warn">{t('svcinfra.srcn.truncA', lang)} <span className="mono">{p.truncated.join(', ')}</span>{t('svcinfra.srcn.truncB', lang)}</li>
        )}
        {p.unreachable.length > 0 && (
          <li className="cell-err">{t('svcinfra.srcn.unreachLi', lang)} <span className="mono">{p.unreachable.join(', ')}</span>.</li>
        )}
        {p.sourcesError && <li className="cell-err">{tf('svcinfra.srcn.sourcesErrLi', lang, { err: p.sourcesError })}</li>}
        {p.entityError && <li className="cell-err">{tf('svcinfra.srcn.entityErrLi', lang, { err: p.entityError })}</li>}
      </ul>
    </CollapsedSection>
  );
}
