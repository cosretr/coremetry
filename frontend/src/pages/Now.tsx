// Now.tsx — /now "Şu an" (operatör 2026-12-28, taslak onaylı): şu an ne bozuk, ne
// zamandır ve o sırada ne yayınlandı. Açılış sayfası Servisler olarak kalır.
// Pencere, ekip ve açık satır URL'de; tek istek GET /api/now (sunucuda 60 sn önbellek).
import { useMemo } from 'react';
import { useSearchParams } from 'react-router';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { t, tf, useLang, useT } from '@/lib/i18n';
import { durationSec } from '@/lib/format/duration';
import { Topbar } from '@/components/Topbar';
import { Empty, Spinner } from '@/components/Spinner';
import { PageShell } from '@/components/coremetry/PageShell';
import { PageControls } from '@/components/coremetry/PageControls';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { FIELD_SURFACE } from '@/components/coremetry/Field/fieldSurface';
import { NativeSelect, NativeSelectOption } from '@/components/shadcn/native-select';
import { Button } from '@/components/shadcn/button';
import { NowView } from '@/components/coremetry/now/NowView';
import { nowTeams } from '@/components/coremetry/now/nowModel';
import { NOW_DEFAULT, NOW_WINDOWS, normalizeNowWindow, nowWindowSec } from './now/nowWindow';

export default function NowPage() {
  const tn = useT();
  const lang = useLang();
  const [sp, setSp] = useSearchParams();
  const w = normalizeNowWindow(sp.get('w'));
  const team = sp.get('team') ?? '';
  const open = sp.get('open');
  const set = (key: string, value: string | null) => setSp(prev => {
    const p = new URLSearchParams(prev);
    if (value) p.set(key, value); else p.delete(key);
    return p;
  }, { replace: true });

  const q = useQuery({
    queryKey: ['now', w],
    queryFn: ({ signal }) => api.now(w, signal),
    staleTime: 55_000, // sunucu önbelleği 60 sn
    refetchInterval: 60_000, // gizli sekmede durur
    placeholderData: keepPreviousData,
  });
  const teams = useMemo(() => nowTeams(q.data?.rows ?? []), [q.data]);

  return (
    <>
      <Topbar title={tn('nav.now')} />
      <PageShell>
        <PageControls>
          <SegmentedControl size="sm" aria-label={t('now.window', lang)} value={w}
            onChange={v => set('w', v === NOW_DEFAULT ? null : v)}
            options={NOW_WINDOWS.map(v => ({ value: v, label: tf('now.last', lang, { d: durationSec(nowWindowSec(v), lang) }) }))} />
          {(teams.length > 1 || team !== '') && (
            <NativeSelect size="sm" className={FIELD_SURFACE} aria-label={t('now.team', lang)} value={team}
              onChange={e => set('team', e.target.value || null)}>
              <NativeSelectOption value="">{t('now.teamAll', lang)}</NativeSelectOption>
              {[...new Set([...teams, team])].filter(Boolean).map(x => <NativeSelectOption key={x} value={x}>{x}</NativeSelectOption>)}
            </NativeSelect>
          )}
        </PageControls>
        {q.isPending && <Spinner />}
        {q.data && <NowView page={q.data} team={team} open={open} onOpen={k => set('open', k)} />}
        {q.isError && !q.data && (
          <Empty icon="✗" title={t('now.failed', lang)}>
            <Button variant="outline" size="sm" onClick={() => { void q.refetch(); }}>{t('now.retry', lang)}</Button>
          </Empty>
        )}
      </PageShell>
    </>
  );
}
