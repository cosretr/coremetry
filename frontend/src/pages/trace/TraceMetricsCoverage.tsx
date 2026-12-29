// TraceMetricsCoverage — v0.10.968 — özet şeridindeki "Metrik kapsamı a/b pod ⓘ"
// tetiği + kapsam diyaloğu (ui/Popover kind='dialog').
//
// v0.10.968 — Onaylı mockup: hangi span cluster değeri bir Remote Cluster
// kaydına eşlendi, hangisi eşlenmedi ve NEDEN; ardından pod sonuçlarının
// dökümü (veri var / örnek yok / okunamadı / belirsiz / yüklenmedi — sıfır
// olan parça yazılmaz). Tetik yalnız eşlenmeyen pod varken uyarı renginde
// (renk yalnız sapmada); sonuç beklenirken nötr kalır (yükleme bir sapma değil).
//
// v0.10.968 — inceleme turu: okunamayan (502) cluster kapsam açığı sayılmaz
// (coverageSummary; tetik zaman aşımında "12/64" + uyarı demez), sonuç
// satırı hash eki değil SERVİS adı söyler (mockup "(audit-log-prod, 10 sn
// zaman aşımı)").
import { useRef, useState } from 'react';
import { Link } from 'react-router';
import { LinkButton, Popover } from '@/components/ui';
import type { CoverageLine, CoverageSummary } from './traceMetrics';
import { currentLang, t, tf, useLang, type Lang } from '@/lib/i18n';

function lineText(l: CoverageLine, lang: Lang = currentLang()): { lead: string; rest: string } {
  const n = `${l.pods} pod`;
  switch (l.status) {
    case 'mapped': return { lead: l.name, rest: tf('ui.g.thanosMapped', lang, { a: n }) };
    case 'unmapped': return { lead: l.clusterValue, rest: tf('ui.g.notMappedNoRemoteCluster', lang, { a: n }) };
    case 'no_cluster': return { lead: t('ov.split.unknown', lang), rest: tf('ui.g.notMappedNoClusterAttribute', lang, { a: n }) };
    case 'off': return { lead: l.clusterValue || t('ov.split.unknown', lang), rest: tf('ui.g.noThanosRemoteClusterIs', lang, { a: n }) };
    case 'pending': return { lead: l.clusterValue || t('ov.split.unknown', lang), rest: tf('ui.g.loading', lang, { a: n }) };
    default: return { lead: l.clusterValue || t('ov.split.unknown', lang), rest: tf('ui.g.couldNotBeRead', lang, { a: n }) };
  }
}

/** v0.10.968 — en çok 3 servis adı, fazlası "+N". */
const names = (xs: string[]) => (xs.length > 3 ? `${xs.slice(0, 3).join(', ')} +${xs.length - 3}` : xs.join(', '));

/** v0.10.968 — sonuç satırı: sıfır olan parça yazılmaz. */
function resultParts(c: CoverageSummary, lang: Lang = currentLang()): string[] {
  const parts: string[] = [];
  if (c.withData) parts.push(tf('ui.g.podsHaveData', lang, { a: c.withData }));
  if (c.noSamples.length) parts.push(tf('ui.g.podsHaveNoSamples', lang, { a: c.noSamples.length, b: names(c.noSamplesSvcs) }));
  if (c.failed.length) parts.push(tf('ui.g.podsCouldNotBeRead', lang, { n: c.failed.length, s: names(c.failedSvcs), x: c.timeout ? t('ui.g.10STimeout', lang) : '' }));
  if (c.ambiguous.length) parts.push(tf('ui.g.ambiguous', lang, { a: c.ambiguous.length }));
  if (c.idle.length) parts.push(tf('ui.g.notLoaded', lang, { a: c.idle.length }));
  return parts;
}

export function TraceMetricsCoverage({ summary }: { summary: CoverageSummary }) {
  const lang = useLang();
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLButtonElement>(null);
  const warn = summary.mapped < summary.total && !summary.pending;
  const parts = resultParts(summary, lang);
  return (
    <>
      <LinkButton ref={ref} underline="dotted" className={warn ? 'tpm-cov is-warn' : 'tpm-cov'}
        aria-haspopup="dialog" aria-expanded={open}
        onClick={() => setOpen(o => !o)}>
        {t('ui.t.metricCoverage', lang)} {summary.mapped}/{summary.total} pod ⓘ
      </LinkButton>
      <Popover anchorRef={ref} open={open} onClose={() => setOpen(false)} kind="dialog" ariaLabel={t('ui.t.metricCoverage', lang)} width={380}>
        <div className="tpm-cov-title">{t('ui.t.metricCoverage', lang)}</div>
        <ul className="tpm-cov-list">
          {summary.lines.map(l => {
            const ln = lineText(l, lang);
            return (
              <li key={l.clusterValue || '·'} className={l.status === 'mapped' ? undefined : 'tpm-cov-off'}>
                <span className="mono">{ln.lead}</span>{ln.rest}
              </li>
            );
          })}
        </ul>
        {parts.length > 0 && <div className="tpm-cov-result">{parts.join(' · ')}</div>}
        <Link to="/settings/clusters" className="tpm-cov-link" onClick={() => setOpen(false)}>{t('tpp.settingsLink', lang)}</Link>
      </Popover>
    </>
  );
}
