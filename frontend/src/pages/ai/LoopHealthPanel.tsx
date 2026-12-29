// LoopHealthPanel — v0.10.2532 (chat-improvement audit dilim 1): CoSRE döngü
// sağlığı. loop_stop künyesi ve cosre_interactions.verify yazılıyordu ama
// okunmuyordu; panel ikisini GET /api/ai/loop-health'ten çizer. Kısa başlık,
// değer, çizgi; açıklama HelpTip arkasında. Yalnız okuma (eylem yok) — admin,
// editör ve viewer aynı görünümü görür (uç yalnız sayı taşır).
import { useMemo, useState } from 'react';
import { SegmentedControl, StatTile } from '@/components/ui';
import { KeyValue } from '@/components/coremetry/KeyValue';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { MultiLineChart } from '@/components/MultiLineChart';
import { Spinner } from '@/components/Spinner';
import { useLoopHealth } from '@/lib/queries';
import { tf, useLang, useT } from '@/lib/i18n';
import { count, fixed } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';
import { bytes } from '@/lib/format/bytes';
import type { LoopHealthCount, LoopHealthReport } from '@/lib/types';
import { argBadShare, argBadTopTools, capTurns, catCount, catTotal, dailySeries, flagRows, isByteKey, linkFixShare, mismatchShare, negClaimShare, scopeDailySeries, scopeShare, SIZE_KEYS, SUM_KEYS } from './loopHealthView';

function Facet({ title, rows }: { title: string; rows: { k: string; v: string }[] }) {
  if (rows.length === 0) return null;
  return (
    <div style={{ minWidth: 0 }}>
      <div className="ov-sub" style={{ marginBottom: 4 }}>{title}</div>
      <KeyValue items={rows.map(r => ({ id: r.k, k: r.k, v: r.v, mono: true }))} />
    </div>
  );
}

export function LoopHealthPanel() {
  const tn = useT();
  const lang = useLang();
  const [days, setDays] = useState<1 | 7 | 30>(7);
  const q = useLoopHealth(days);
  const data: LoopHealthReport | null | undefined = q.isError ? null : q.data?.days === days ? q.data : undefined;
  const series = useMemo(() => (data ? dailySeries(data, {
    turns: tn('loopH.turns'), cap: tn('loopH.cap'), truncated: tn('loopH.truncated'), empty: tn('loopH.emptyTurn'),
  }) : []), [data, tn]);
  const cnt = (cs: LoopHealthCount[] | undefined) => (cs ?? []).map(c => ({ k: c.key, v: count(c.count, lang) }));
  const share = mismatchShare(data?.verify);
  const linkFix = linkFixShare(data?.verify); // cevapta düzeltilen link payı
  const negClaim = negClaimShare(data?.verify); // v0.10.2535 — dayanaksız "yok" iddiası payı
  const scope = scopeShare(data?.scope); // v0.10.2533 — gölge kapsam reddi payı
  const argBad = argBadShare(data); // v0.10.2553 — şema uyarısı alan çağrı payı
  const scopeSeries = useMemo(() => scopeDailySeries(data?.scope, tn('loopH.scope')), [data, tn]);
  const tip = data
    ? tf('loopH.tip', lang, { n: count(data.clipped, lang), r: data.verify ? count(data.verify.ran, lang) : '—', t: data.verify ? count(data.verify.turns, lang) : '—' })
      + ` ${tf('loopH.argTip', lang, { m: data.argMode || 'off' })}`
      + (data.truncated ? ` ${tn('loopH.limit')}` : '')
    : tn('loopH.title');

  return (
    <div className="card" style={{ marginTop: 16 }} data-loop-health="">
      <div className="ov-card-h">
        <h3>{tn('loopH.title')}</h3>
        <HelpTip text={tip} testId="loop-health-tip" />
        <span style={{ marginLeft: 'auto' }}>
          <SegmentedControl size="sm" aria-label={tn('loopH.window')} value={String(days)}
            onChange={v => setDays(v === '30' ? 30 : v === '1' ? 1 : 7)}
            options={([1, 7, 30] as const).map(d => ({ value: String(d), label: tf('aiObs.gaps.days', lang, { d }) }))} />
        </span>
      </div>
      <div className="ov-card-b">
        {data === undefined && <Spinner />}
        {data === null && <div className="ov-sub" role="alert">{tn('loopH.error')}</div>}
        {data?.turns === 0 && <div className="ov-sub">{tn('loopH.none')}</div>}
        {data && data.turns > 0 && (
            <>
              <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(120px, 1fr))', gap: 8, marginBottom: 12 }}>
                <StatTile label={tn('loopH.turns')}>{count(data.turns, lang)}</StatTile>
                <StatTile label={tn('loopH.cap')} tone={capTurns(data) > 0 ? 'warn' : undefined}>{count(capTurns(data), lang)}</StatTile>
                <StatTile label={tn('loopH.truncated')} tone={catCount(data, 'stop', 'truncated') > 0 ? 'warn' : undefined}>{count(catCount(data, 'stop', 'truncated'), lang)}</StatTile>
                <StatTile label={tn('loopH.emptyTurn')} tone={catCount(data, 'stop', 'empty') > 0 ? 'warn' : undefined}>{count(catCount(data, 'stop', 'empty'), lang)}</StatTile>
                <StatTile label={tn('loopH.nocall')}>{count(data.noCallTurns, lang)}</StatTile>
                <StatTile label={tn('loopH.length')}>{count(data.lengthTurns, lang)}</StatTile>
                <StatTile label={tn('loopH.misses')}>{count(catTotal(data, 'misses'), lang)}</StatTile>
                <StatTile label={tn('loopH.fills')}>{count(catTotal(data, 'fills'), lang)}</StatTile>
                <StatTile label={tn('loopH.mismatch')} tone={share != null && share > 0 ? 'warn' : undefined}>
                  {share == null ? '—' : percent(share, lang, { from: 'ratio', digits: 1 })}
                </StatTile>
                <StatTile label={tn('loopH.links')} tone={linkFix != null && linkFix > 0 ? 'warn' : undefined}>
                  {linkFix == null ? '—' : percent(linkFix, lang, { from: 'ratio', digits: 1 })}
                </StatTile>
                <StatTile label={tn('loopH.negClaim')} tone={negClaim != null && negClaim > 0 ? 'warn' : undefined}>
                  {negClaim == null ? '—' : percent(negClaim, lang, { from: 'ratio', digits: 1 })}
                </StatTile>
                <StatTile label={tn('loopH.scope')} tone={scope != null && scope > 0 ? 'warn' : undefined}>
                  {scope == null ? '—' : percent(scope, lang, { from: 'ratio', digits: 1 })}
                </StatTile>
                <StatTile label={tn('loopH.argBad')} tone={argBad != null && argBad > 0 ? 'warn' : undefined}>
                  <span data-loop-health-argbad="">
                    {argBad == null ? '—' : `${percent(argBad, lang, { from: 'ratio', digits: 1 })} · ${count(data.sums?.arg_bad ?? 0, lang)}`}
                  </span>
                </StatTile>
              </div>
              {series[0].points.length > 1 && (
                <div style={{ marginBottom: 12 }}>
                  <MultiLineChart series={series} height={160} legendStorageKey="ai-loop-health" />
                </div>
              )}
              {scopeSeries[0].points.length > 1 && (
                <div style={{ marginBottom: 12 }} data-loop-health-scope="">
                  <MultiLineChart series={scopeSeries} unit="percent" height={120} legendStorageKey="ai-loop-health-scope" />
                </div>
              )}
              <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(220px, 1fr))', gap: 16 }}>
                <Facet title={tn('loopH.f.stop')} rows={cnt(data.cats?.stop)} />
                <Facet title={tn('loopH.f.rounds')} rows={cnt(data.rounds)} />
                <Facet title={tn('loopH.f.calls')} rows={cnt(data.calls)} />
                <Facet title={tn('loopH.f.misses')} rows={cnt(data.cats?.misses)} />
                <Facet title={tn('loopH.f.skills')} rows={cnt(data.cats?.skills)} />
                <Facet title={tn('loopH.f.fills')} rows={cnt(data.cats?.fills)} />
                <Facet title={tn('loopH.f.stuck')} rows={cnt(data.cats?.stuck)} />
                <Facet title={tn('loopH.f.argBad')} rows={cnt(argBadTopTools(data))} />
                <Facet title={tn('loopH.f.tier')} rows={cnt(data.cats?.tier)} />
                <Facet title={tn('loopH.f.flags')} rows={cnt(flagRows(data))} />
                <Facet title={tn('loopH.f.sums')} rows={SUM_KEYS.filter(k => (data.sums?.[k] ?? 0) > 0).map(k => ({ k, v: count(data.sums[k], lang) }))} />
                <Facet title={tn('loopH.f.sizes')} rows={SIZE_KEYS.filter(k => data.sizes?.[k]).map(k => {
                  const s = data.sizes[k];
                  const f = (n: number) => (isByteKey(k) ? bytes(n, lang) : fixed(n, 1, lang));
                  return { k, v: `${f(s.avg)} / ${f(s.max)}` };
                })} />
                {data.verify && (
                  <Facet title={tn('loopH.f.verify')} rows={data.verify.kinds.map(k => ({
                    k: k.kind, v: `${count(k.mismatch, lang)} / ${count(k.checked, lang)}`,
                  }))} />
                )}
              </div>
            </>
          )}
      </div>
    </div>
  );
}
