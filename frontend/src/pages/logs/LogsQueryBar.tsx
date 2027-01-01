// LogsQueryBar — v0.10.1498 (/logs Kibana-Discover yeniden tasarımı, dilim 1;
// operatör onaylı taslak 2026-10-24 — v0.10.1332 "Filtre barı · Search son
// filtrenin arkasında" mockup pinini BİLİNÇLİ olarak geçersiz kılar, bkz.
// docs/DECISIONS.md).
//
// 2026-12-31 (onaylı mockup docs/frontend/mockups/loglar-discover.html) — iki satır:
//   1. sorgu kutusu (LogQueryInput) · Servis · Cluster · + Süzgeç · ana düğme (Ara / ↻ / İptal)
//   2. süzgeç çipleri | Kayıtlı ▾ · Canlı · Doğal dille · Paylaş ▾ · Sıfırla
// Çubuk coremetry/ListPage yuvalarında; eylemler ListPage'in sağ kümesinde değil 2. satırda
// (ortak bileşen değişmez). Sorgu hatası (LogQueryErrorLine, role=alert) 1. satırın hemen
// altında, akışta. Canlı kuyrukta pencere yok → ana düğme hep "Ara". Sayfa gövdesi `children`.
// Saf sunum: durum Logs.tsx'te. ui/ importu ve satır içi stil yok.

import { QueryErrorInline } from '@/components/QueryError';
import type { ReactNode } from 'react';
import { ServicePicker } from '@/components/ServicePicker';
import { ListPage } from '@/components/coremetry/ListPage';
import { LogQueryInput, LogQueryErrorLine } from '@/components/coremetry/logs';
import { Button } from '@/components/shadcn/button';
import { Toggle } from '@/components/shadcn/toggle';
import { NativeSelect, NativeSelectOption } from '@/components/shadcn/native-select';
import type { LogsUrlFilter } from '@/lib/logsUrl';
import type { LogQueryError, LogsQueryLang } from '@/lib/types';
import { fmtClock } from '@/lib/utils';
import { t as tl, tf, useLang } from '@/lib/i18n';

export interface LogsQueryBarProps {
  draft: LogsUrlFilter;
  onDraft: (next: LogsUrlFilter) => void;
  /** v0.10.1855 — "Servislerim" (kapsam) seçicinin başında; satır sonunda sağlık. */
  preferredServices?: readonly string[];
  serviceMeta?: (name: string) => string | undefined;
  clusters: string[];
  /** v0.10.24xx (CLS) — küme listesi yüklenirken seçici YERİ ayrılır (devre dışı);
   *  gelince belirmesi eylem yuvasını ikinci satıra itip /logs'u kaydırıyordu. */
  clustersPending?: boolean;
  /** Küme listesi okunamadı: seçicinin yerinde tek satır + yeniden dene. */
  onRetryClusters?: () => void;
  autocompleteSince: string;
  fields: string[];
  fieldsTotal?: number;
  fieldsFailed?: boolean;
  /** Taslağı uygula (Search). */
  onApply: () => void;
  /** Pencereyi şimdiye taşı + yeniden sorgula (↻). */
  onRefresh: () => void;
  /** Taslak uygulanan süzgeçten farklı mı (isDraftDirty + çip taslağı). */
  dirty: boolean;
  /** Arama yarım saniyeyi aştı (useLongSearch): ana düğme "İptal" olur. */
  longSearch?: boolean;
  /** Uçuştaki bütün istekleri iptal et. */
  onCancel: () => void;
  /** Pencere sonu (ns) — ↻ etiketi; yoksa yalnız ↻. */
  to?: number;
  live: boolean;
  onToggleLive: () => void;
  liveGap: boolean;
  /** Süzgeç çipleri (LogsFilterRow) — 2. satırın solu. */
  filterRow: ReactNode;
  /** + Filter ▾ — süzgeç yuvasında Cluster'ın sağında. */
  addFilter: ReactNode;
  /** Saved ▾ (SavedViewsBar compact) — sağ kümenin başı. */
  saved: ReactNode;
  /** Doğal dille · Share ▾ · ⋯ — Live'ın sağında. */
  menus: ReactNode;
  /** Sayfa gövdesi: hata satırının altında aynen akar. */
  children: ReactNode;
  /** v0.10.1820 — yerel sorgu geçmişi (en yeni önde). */
  history?: string[];
  /** v0.10.1821 — dil rozeti: uygulanan aramanın ES'teki dili. */
  queryLang: LogsQueryLang;
  /** `?lang=lucene` zorla geçiş açık mı. */
  forcedLucene: boolean;
  onToggleLang: () => void;
  /** Sunucunun 400 reddi (v0.10.1818) + GÖNDERİLEN sorgu metni. */
  queryError?: LogQueryError | null;
  sentQuery?: string;
  /** İstemci denetimi (kqlLint) mesajı — Enter'da. */
  lint?: string | null;
  onLint?: (msg: string | null) => void;
}

export function LogsQueryBar(p: LogsQueryBarProps) {
  'use memo'; // React Compiler pilotu (annotation modu, vite.config.ts)
  const lang = useLang();
  const { draft } = p;
  const refreshMode = !p.dirty && !p.live;
  return (
    <ListPage card={false}
      search={(
        <LogQueryInput
          className="ld-kql"
          // v0.9.291 — değer tamamlaması pencereyle sınırlı (Logs.tsx memo'su).
          since={p.autocompleteSince}
          // v0.9.955 / v0.9.970 — alan adları fields panelinin AYNI
          // /api/logs/fields durumundan (ek ES turu yok) + gerçek yol sayısı.
          fields={p.fields}
          fieldsTotal={p.fieldsTotal}
          fieldsFailed={p.fieldsFailed}
          history={p.history}
          lang={p.queryLang} forcedLucene={p.forcedLucene} onToggleLang={p.onToggleLang}
          onLint={p.onLint}
          value={draft.search}
          onChange={v => p.onDraft({ ...draft, search: v })}
          onSubmit={p.onApply}
          placeholder={tl('logs.qb.queryPh', lang)} />
      )}
      filtersActive={(draft.service ? 1 : 0) + (draft.cluster ? 1 : 0)}
      filters={(
        <>
          <ServicePicker value={draft.service} onChange={v => p.onDraft({ ...draft, service: v })}
            placeholder={tl('logs.qb.service', lang)} width={170} onEnter={p.onApply}
            preferred={p.preferredServices} optionMeta={p.serviceMeta} />
          {/* v0.5.471 — cluster selector. /api/clusters: typically 1-5 entries
              per install, so a plain select is the right shape. */}
          {(p.clusters.length > 0 || p.clustersPending) && (
            <NativeSelect size="sm" value={draft.cluster} aria-label="Cluster" disabled={p.clusters.length === 0}
              onChange={e => p.onDraft({ ...draft, cluster: e.target.value })}
              title={tl('logs.qb.clusterTitle', lang)}
              className="ld-cluster bg-field dark:bg-field">
              <NativeSelectOption value="">{tl('logs.qb.allClusters', lang)}</NativeSelectOption>
              {p.clusters.map(c => <NativeSelectOption key={c} value={c}>{c}</NativeSelectOption>)}
            </NativeSelect>
          )}
          {p.onRetryClusters && <QueryErrorInline text={tf('readErr.short', lang, { name: tl('unread.clusterList', lang) })} onRetry={p.onRetryClusters} />}
          {p.addFilter}
        </>
      )}
      primaryAction={(
        /* Tek birincil (K1/K4), aynı yerde ve aynı genişlikte üç hâl: Ara · ↻ pencere sonu ·
           İptal. ↻ etiketi sorgulanan an, fetch zamanı değil (cevap 15 sn sunucu
           önbelleğinden gelebilir, v0.10.440 B3). Taslak değiştiyse hep "Ara". */
        p.longSearch && !p.dirty ? (
          <Button className="w-30" onClick={p.onCancel} title={tl('logs.x.cancelQuery', lang)} data-testid="logs-main-cancel">{tl('logs.qb.cancel', lang)}</Button>
        ) : refreshMode ? (
          <Button className="w-30" aria-label={tl('logs.qb.refresh', lang)} onClick={p.onRefresh}
            title={p.to ? tf('logs.qb.refreshTitle', lang, { t: fmtClock(p.to / 1e6) }) : tl('logs.qb.requery', lang)}>
            ↻{p.to ? ` ${fmtClock(p.to / 1e6)}` : ''}
          </Button>
        ) : (
          <Button className="w-30" onClick={p.onApply} title={tl('logs.qb.enterTip', lang)}>{tl('logs.qb.search', lang)}</Button>
        )
      )}>
      <LogQueryErrorLine lint={p.lint} error={p.queryError} query={p.sentQuery} />
      {/* 2. satır: çipler solda, sayfa eylemleri sağda (yeri sabit). data-lp-slot: düğme boyu
          ve rengi liste sayfalarıyla aynı kuraldan (styles/sadeControls.css). */}
      <div className="ld-acts">
        <div className="ld-acts-l">{p.filterRow}</div>
        <div className="ld-acts-r" data-lp-slot="actions">
          {p.saved}
          {/* v0.10.1318 (K3) — canlı kuyruk bir KİP: tint + nabız noktası (.live-on yalnız
              yerleşim), birincil dolgu değil; açık hâl `pressed` (aria-pressed). */}
          <Toggle variant="outline" size="sm" pressed={p.live}
            className={p.live ? 'live-on px-3' : 'px-3'}
            onPressedChange={p.onToggleLive}
            title={tl('logs.qb.liveTitle', lang)}>
            {tl(p.live ? 'logs.qb.pause' : 'logs.qb.live', lang)}
          </Toggle>
          {p.live && p.liveGap && (
            <span className="badge b-warn" title={tl('logs.qb.gapTitle', lang)}>
              {tl('logs.qb.gap', lang)}
            </span>
          )}
          {p.menus}
        </div>
      </div>
      {p.children}
    </ListPage>
  );
}
