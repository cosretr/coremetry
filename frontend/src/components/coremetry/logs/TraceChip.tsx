// coremetry/logs/TraceChip — v0.10.1883 (Log Search Faz 3 dilim 3.4; audit §4
// "Çip + önizleme", "Çip menüsü", "Örneklenmiş tespiti"; mockup görünüm 1
// `.tchip` + hover kartı). Veri çağırandan: sayfa başına TEK
// POST /api/logs/trace-preview yanıtı — çip ve kart EK İSTEK ATMAZ.
//
// Beş durum: found (✓ / ✕ + süre) · pending ("henüz yazılmadı") · sampled
// ("örneklenmiş" — sampling Collector'da) · unrecognized (çip YOK, düz metin) ·
// error ("önizleme alınamadı" — asla "örneklenmiş" denmez). Yükleniyorken
// yalnız kimlik. Kart: üzerine gelince (ya da tık / klavye) açılır; menü
// "Bu trace'e filtrele (f)", "Trace görünümünde aç (t)", "trace_id kopyala".
// Servis SAYISI gösterilmez (MV'de yok — dilim 3.9; uydurma yok).
import { useRef, useState } from 'react';
import { Link } from 'react-router';
import { Button } from '@/components/shadcn/button';
import { Popover, PopoverAnchor, PopoverContent } from '@/components/coremetry/overlay';
import { KeyValue } from '@/components/coremetry/KeyValue';
import { StatusBadge } from '@/components/coremetry/StatusBadge';
import { CopyButton } from '@/components/CopyButton';
import { fmtClock } from '@/lib/utils';
import type { TracePreview } from '@/lib/types';
import { currentLang, t, tf, useLang, type Lang } from '@/lib/i18n';
import { count } from '@/lib/format/number';

const short = (id: string) => (id.length > 12 ? `${id.slice(0, 8)}…` : id);
export const fmtTraceDuration = (ms: number, lang: Lang = currentLang()) => {
  const loc = lang === 'tr' ? 'tr-TR' : 'en-US';
  return ms >= 1000
    ? tf('ui.g.s', lang, { a: (ms / 1000).toLocaleString(loc, { maximumFractionDigits: 2 }) })
    : `${Math.round(ms).toLocaleString(loc)} ms`;
};

/** Çip metni + tonu (SAF; TraceChip.test). */
export function traceChipView(id: string, p: TracePreview | undefined, lang: Lang = 'tr'): { text: string; tone: 'ok' | 'err' | 'muted' | 'plain'; title: string } {
  const s = short(id);
  if (!p) return { text: s, tone: 'plain', title: id };
  switch (p.state) {
    case 'found': {
      const err = (p.errorCount ?? 0) > 0;
      return { text: `${err ? '✕' : '✓'} ${s} · ${fmtTraceDuration(p.durationMs ?? 0, lang)}`, tone: err ? 'err' : 'ok',
        title: `${id} — ${err ? tf('logs.x.errSpans', lang, { n: p.errorCount ?? 0 }) : t('logs.x.noError', lang)} · ${p.spanCount ?? 0} span` };
    }
    // v0.10.1986 (operatör: "henüz yazılmadı yazmasına gerek yok" — dar kolonda kesiliyordu): yalnız ◌ + kimlik; açıklama ipucunda.
    case 'pending': return { text: `◌ ${s}`, tone: 'muted', title: `${id} — ${t('logs.x.pending', lang)}` };
    case 'sampled': return { text: `○ ${s} · ${t('logs.x.sampledChip', lang)}`, tone: 'muted', title: `${id} — ${t('logs.x.sampledChipTitle', lang)}` };
    case 'error': return { text: `${s} · ${t('logs.x.previewFail', lang)}`, tone: 'muted', title: `${id} — ${t('logs.x.previewFailTitle', lang)}` };
    default: return { text: id, tone: 'plain', title: id };
  }
}

export interface TraceChipProps {
  traceId: string;
  preview?: TracePreview;
  onFilter?(traceId: string): void;
  onOpen?(traceId: string): void;
  /**
   * v0.10.1968 (operatör: "eskiden log sayfasında trace'e basınca gidiyordu, artık çalışmıyor") —
   * verilirse çip GERÇEK bağlantıdır: tık trace sayfasına gider (yeni sekme çalışır), kart ve menü
   * üzerine gelince açılır. Verilmezse tık kartı açar/kapar (eski davranış).
   */
  href?: string;
}

const TONE: Record<string, string> = {
  ok: 'text-status-ok',
  err: 'text-status-critical',
  muted: 'text-(--text3)',
  plain: 'text-(--text2)',
};

export function TraceChip({ traceId, preview, onFilter, onOpen, href }: TraceChipProps) {
  const lang = useLang();
  const [open, setOpen] = useState(false);
  const timer = useRef<number | null>(null);
  if (preview?.state === 'unrecognized') {
    return href
      ? <Link to={href} className="font-mono" title={t('logs.x.badTraceId', lang)} onClick={e => e.stopPropagation()}>{traceId}</Link>
      : <span className="font-mono text-(--text2)" title={t('logs.x.badTraceId', lang)}>{traceId}</span>;
  }
  const v = traceChipView(traceId, preview, lang);
  const hold = (next: boolean, ms: number) => {
    if (timer.current) window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setOpen(next), ms);
  };
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverAnchor asChild>
        {href ? (
          // v0.10.2467 (operatör: "Trace kolonu kırmızı ✕ … · N oldu, eskisi gibi
          // düz link olsun") — bağlantı kipinde DÜZ link: kısa kimlik, link rengi
          // (global `a`), üzerine gelince alt çizgi; hata / span / süre yalnız
          // ipucunda ve hover kartında. Durum işareti ya da hata tonu yok.
          <Link to={href} className="font-mono" title={`${v.title} — ${t('logs.x.chipClick', lang)}`} data-testid="trace-chip" data-state-kind={preview?.state ?? 'loading'}
            onMouseEnter={() => hold(true, 250)} onMouseLeave={() => hold(false, 200)}
            onClick={e => e.stopPropagation()}>
            {short(traceId)}
          </Link>
        ) : (
          <Button variant="ghost" size="xs" className={'h-5 px-1 font-mono ' + TONE[v.tone]} title={v.title}
            aria-haspopup="dialog" aria-expanded={open} data-testid="trace-chip" data-state-kind={preview?.state ?? 'loading'}
            onMouseEnter={() => hold(true, 250)} onMouseLeave={() => hold(false, 200)}
            onClick={e => { e.stopPropagation(); setOpen(o => !o); }}>
            {v.text}
          </Button>
        )}
      </PopoverAnchor>
      <PopoverContent align="start" className="grid w-80 gap-2 p-3 text-sm" aria-label={t('logs.x.tracePreview', lang)}
        onMouseEnter={() => hold(true, 0)} onMouseLeave={() => hold(false, 200)} onClick={e => e.stopPropagation()}>
        <div className="flex items-center gap-2">
          <span className="truncate font-mono font-semibold" title={traceId}>{short(traceId)}{traceId.length > 12 ? traceId.slice(-4) : ''}</span>
          {preview?.state === 'found' && (
            <StatusBadge size="sm" status={(preview.errorCount ?? 0) > 0 ? 'critical' : 'ok'}>
              {(preview.errorCount ?? 0) > 0 ? t('logs.x.hasError', lang) : t('logs.x.okNoError', lang)}
            </StatusBadge>
          )}
        </div>
        {preview?.state === 'found' ? (
          <KeyValue items={[
            { id: 'svc', k: t('logs.x.rootSvc', lang), v: preview.rootService },
            { id: 'root', k: t('logs.x.rootSpan', lang), v: preview.rootName, mono: true },
            { id: 'dur', k: t('logs.x.duration', lang), v: fmtTraceDuration(preview.durationMs ?? 0, lang) },
            { id: 'spans', k: 'Span', v: count(preview.spanCount ?? 0, lang) },
            { id: 'start', k: t('logs.x.start', lang), v: preview.startNs ? fmtClock(preview.startNs / 1e6) : undefined },
          ]} />
        ) : (
          <p className="m-0 text-[length:var(--fs-xs)] text-(--text2)">{v.title.replace(`${traceId} — `, '')}</p>
        )}
        <div className="grid gap-0.5 border-t pt-2">
          {onFilter && <Button variant="ghost" size="sm" className="justify-between" onClick={() => { setOpen(false); onFilter(traceId); }}>{t('logs.x.filterTrace', lang)} <kbd className="kbd">f</kbd></Button>}
          {href && <Button asChild variant="ghost" size="sm" className="justify-start"><Link to={href} onClick={() => setOpen(false)}>{t('logs.x.openTracePage', lang)}</Link></Button>}
          {onOpen && <Button variant="ghost" size="sm" className="justify-between" onClick={() => { setOpen(false); onOpen(traceId); }}>{t('logs.x.openTraceView', lang)} <kbd className="kbd">t</kbd></Button>}
          <span className="inline-flex items-center gap-2 px-3 text-[length:var(--fs-sm)]">{t('logs.x.copyTraceId', lang)} <CopyButton value={traceId} title={t('logs.x.copyTraceId', lang)} /></span>
        </div>
      </PopoverContent>
    </Popover>
  );
}
