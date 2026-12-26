// adminch/ClickhouseHealthcheck — ClickHouse sayfasının "Sağlık kontrolü"
// bölümü (operatör isteği 2026-12-26). Önce tek cümlelik genel sonuç, sonra
// kontroller en acilden başlayarak; sağlıklı olanlar tek satırda kapalı durur.
//
// Statik liste (sıralanmaz, satır tıklanmaz, en çok 14 madde). Cümleler
// sunucudan gelir (Go clickhouse_healthcheck_verdicts.go); burada hüküm yok.
// Renk yalnız sapan durumda; sayılar ve SQL kapalı ayrıntıda, salt okunur.
//
// Yük: sayfayla bir kez, sonra yalnız düğmeyle. Kendi kendine yenilenmez.
import { Link } from 'react-router';
import { Button } from '@/components/shadcn/button';
import { SqlCode } from '@/components/coremetry/SqlCode';
import { Spinner, Empty } from '@/components/Spinner';
import { useCHHealthcheck } from '@/lib/queries';
import { cn } from '@/lib/cn';
import { isSafeAppPath } from '@/lib/safeAppPath';
import { fmtClock } from '@/lib/utils';
import type { CHHealthcheckItem, CHHealthcheckResponse, CHHealthcheckState } from '@/lib/types';

const STATE_LABEL: Record<CHHealthcheckState, string> = {
  bad: 'Sorunlu', warn: 'Dikkat', unmeasured: 'Ölçülemedi', info: 'Bilgi', ok: 'Sağlıklı',
};
const STATE_CLASS: Record<CHHealthcheckState, string> = {
  bad: 'text-(--err) font-medium', warn: 'text-(--warn) font-medium',
  unmeasured: 'text-(--text3)', info: 'text-(--text3)', ok: 'text-(--text3)',
};

function CheckLink({ item }: { item: CHHealthcheckItem }) {
  if (!item.link) return null;
  const label = item.linkLabel || 'Aç';
  // '#…' aynı sayfadaki karttır; gerisi uygulama yolu.
  if (item.link.startsWith('#')) return <a href={item.link}>{label}</a>;
  return isSafeAppPath(item.link) ? <Link to={item.link}>{label}</Link> : null;
}

function CheckRow({ item }: { item: CHHealthcheckItem }) {
  const hasDetail = (item.details?.length ?? 0) > 0 || (item.sql?.length ?? 0) > 0;
  return (
    <li data-check={item.id} data-state-hc={item.state}
      className="flex flex-col gap-1 border-t border-border py-2.5 first:border-t-0">
      <div className="flex flex-wrap items-baseline gap-x-2">
        <span className="font-semibold">{item.title}</span>
        <span className={cn('text-[length:var(--fs-sm)]', STATE_CLASS[item.state])}>{STATE_LABEL[item.state]}</span>
      </div>
      <div className="[overflow-wrap:anywhere]">{item.sentence}</div>
      {(item.todo || item.link) && (
        <div className="text-[length:var(--fs-sm)] text-(--text2) [overflow-wrap:anywhere]">
          {item.todo && <><span className="font-medium">Ne yapmalı?</span> {item.todo} </>}
          <CheckLink item={item} />
        </div>
      )}
      {hasDetail && (
        <details>
          <summary className="field-hint cursor-pointer">Teknik ayrıntı</summary>
          {(item.details?.length ?? 0) > 0 && (
            <ul className="my-1.5 ml-4 list-disc p-0 text-[length:var(--fs-sm)] text-(--text2)">
              {item.details!.map((d, i) => <li key={i} className="[overflow-wrap:anywhere]">{d}</li>)}
            </ul>
          )}
          {item.sql?.map((q, i) => <SqlCode key={i} sql={q} dense className="mt-1.5" />)}
        </details>
      )}
    </li>
  );
}

export function ClickhouseHealthcheckView({ data }: { data: CHHealthcheckResponse }) {
  const open = data.checks.filter(c => c.state !== 'ok');
  const healthy = data.checks.filter(c => c.state === 'ok');
  return (
    <>
      <p className={cn('m-0 text-[length:var(--fs-md)] font-medium', data.state === 'bad' && 'text-(--err)')}>{data.summary}</p>
      {open.length > 0 && <ul className="m-0 list-none p-0">{open.map(c => <CheckRow key={c.id} item={c} />)}</ul>}
      {healthy.length > 0 && (
        <details data-healthy="">
          <summary className="cursor-pointer text-[length:var(--fs-sm)] text-(--text2)">
            {healthy.length} kontrol sağlıklı: {healthy.map(c => c.title).join(', ')}
          </summary>
          <ul className="m-0 list-none p-0">{healthy.map(c => <CheckRow key={c.id} item={c} />)}</ul>
        </details>
      )}
    </>
  );
}

export function ClickhouseHealthcheck() {
  const { query: q, rerun } = useCHHealthcheck();
  return (
    <section aria-label="Sağlık kontrolü" className="mb-5 flex flex-col gap-2 rounded-md border border-border bg-[color:var(--bg1)] px-4 py-3">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="m-0 text-[length:var(--fs-md)] font-bold">Sağlık kontrolü</h3>
        {q.data && <span className="field-hint m-0">ölçüm {fmtClock(q.data.generatedAt)}</span>}
        <Button variant="secondary" size="sm" className="ml-auto" loading={q.isFetching} onClick={rerun}>Yeniden kontrol et</Button>
      </div>
      {q.isPending && <Spinner label="ClickHouse kontrol ediliyor" hint="Bütün sunucular okunuyor, en çok 50 sn." />}
      {q.isError && !q.data && (
        <Empty icon="!" title="Sağlık kontrolü koşamadı">{q.error instanceof Error ? q.error.message : 'Bilinmeyen hata'}</Empty>
      )}
      {q.isError && q.data && <div className="field-hint m-0">Son deneme başarısız; önceki ölçüm gösteriliyor.</div>}
      {q.data && <ClickhouseHealthcheckView data={q.data} />}
    </section>
  );
}
