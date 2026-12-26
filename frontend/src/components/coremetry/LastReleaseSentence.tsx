// LastReleaseSentence — v0.10.2720 (D11): aralıktaki son sürümün önceki ve
// sonraki 10 dakikası, tek cümle. Kıyaslanamıyorsa (10 dk dolmadı, bir tarafta
// istek yok, okunamadı) hiç çizilmez. Renk yalnız kötüleşen değerde.
import { useMemo, type ReactNode } from 'react';
import { Link, useLocation } from 'react-router';
import { count } from '@/lib/format/number';
import { duration } from '@/lib/format/duration';
import { percent } from '@/lib/format/percent';
import { clock, tsCompact } from '@/lib/format/time';
import { t, tf, useLang } from '@/lib/i18n';
import { useHttpPromql } from '@/lib/queries/httpMetrics';
import type { RedFamilySpec } from '@/lib/redFamily';
import { RELEASE_SIDE_SEC, releaseItems, releaseSettled, releaseSide } from '@/pages/service/lastRelease';
import { kpiDelta } from '@/pages/service/overviewKpi';

export function LastReleaseSentence({ service, version, atNs, envSel, family, routeExclude, errorsKnown, enabled }: {
  service: string; version: string; atNs: number; envSel?: string; family: RedFamilySpec; routeExclude?: readonly string[];
  /** false = hata sayısı bu serviste metrikten okunamıyor; süre yine yazılır. */
  errorsKnown: boolean; enabled: boolean;
}) {
  const lang = useLang();
  const { search } = useLocation();
  const nowMs = Date.now(); // 10 dk dolunca sayfanın kendi tazelemesiyle görünür
  const on = enabled && releaseSettled(atNs, nowMs);
  const items = useMemo(() => releaseItems(service, envSel, family, routeExclude), [service, envSel, family, routeExclude]);
  const side = RELEASE_SIDE_SEC * 1e9;
  const before = releaseSide(useHttpPromql(items, { from: atNs - side, to: atNs }, on));
  const after = releaseSide(useHttpPromql(items, { from: atNs, to: atNs + side }, on));
  if (!on || !before || !after) return null;

  const sameDay = new Date(atNs / 1e6).toDateString() === new Date(nowMs).toDateString();
  const withErr = errorsKnown && before.errPct != null && after.errPct != null;
  const ms = (v: number) => duration(v, lang);
  const pct = (v: number | null) => percent(v, lang, { from: 'pct', digits: 1 });
  // Yazılan iki değer aynıysa renk de yok (yuvarlamada kaybolan fark kötüleşme sayılmaz).
  const next = (a: string, b: string, bad: boolean) => <b className={bad && a !== b ? 'cell-err' : undefined}>{b}</b>;
  const slot: Record<string, ReactNode> = {
    v: <b>{version}</b>,
    at: sameDay ? clock(atNs / 1e6).slice(0, 5) : tsCompact(atNs, nowMs),
    a1: ms(before.avgMs),
    a2: next(ms(before.avgMs), ms(after.avgMs), !!kpiDelta(after.avgMs, before.avgMs, 'pct', 'up')?.bad),
    e1: pct(before.errPct),
    e2: next(pct(before.errPct), pct(after.errPct), !!kpiDelta(after.errPct, before.errPct, 'pt', 'up')?.bad),
  };
  const to = new URLSearchParams(search);
  to.set('tab', 'details');
  // ?op= kalsaydı Metrik sekmesi Operasyonlar'a yönlenirdi (eski derin bağlantı kuralı).
  to.delete('op');
  to.delete('panel');
  return (
    <p className="mb-2 max-w-[110ch] text-sm" data-testid="last-release">
      {t(withErr ? 'ov.rel.both' : 'ov.rel.avg', lang).split(/\{(\w+)\}/).map((p, i) => <span key={i}>{i % 2 ? slot[p] : p}</span>)}
      <span className="cell-faint" title={tf('ov.rel.reqs', lang, { a: count(before.requests, lang), b: count(after.requests, lang) })}>{` ${t('ov.rel.sides', lang)} `}</span>
      <Link to={{ search: to.toString(), hash: 'deploys' }}>{t('ov.rel.link', lang)}</Link>
    </p>
  );
}
