import { useMemo } from 'react';
import { IconButton } from '@/components/ui';
import { CopyButton } from '@/components/CopyButton';
import { SvcBadge } from '@/components/traces/shared';
import { LogTable } from '@/components/LogTable';
import { groupSpanAttrs, groupResourceAttrs, resourceGroupOpen, attrValueMono } from '@/lib/spanAttrGroups';
import { formatAttrValue } from './kioskModel';
import { spanHasError } from '@/lib/otel';
import { fmtNs, tsLong, displaySpanName } from '@/lib/utils';
import type { LogRow, SpanRow } from '@/lib/types';
import { t, useLang, tf, uiT } from '@/lib/i18n';

// KioskSpanPanel — v0.10.681 (operatör: "kiosk'ta attribute'lar çıkmıyor;
// Tempo'da span'e tıklayınca alttan çıkıyordu, o hâle getirebilir miyiz").
//
// Tempo'nun alt span detayının ikizi, KROMSUZ ve SALT-OKUNUR: başlık
// (servis :: işlem, süre, trace başına göre başlangıç, kind, durum, span/
// parent id), iki sütun — Span attributes (semconv grupları, lib/
// spanAttrGroups) ve Resource attributes (Service/Deployment/Container/
// Kubernetes…), exception olayları, ve bu span'e ait log satırları
// (trace bundle'ından zaten yüklü loglar + span event'leri, span_id ile
// süzülür — EK İSTEK YOK). SpanDetail.tsx bilerek kullanılmadı: sayfa
// linkleri, AI Explain ve 5 ayrı fetch taşıyor; kiosk bunların hiçbirini
// çizmez. Esc ile kapanır (TraceKiosk useEscLayer).
export function KioskSpanPanel({ span, traceStartNs, logs, eventRows, onClose, svcColor }: {
  span: SpanRow;
  /** Servis hapının rengi: şelaledeki çubukla aynı. */
  svcColor?: string;
  traceStartNs: number;
  logs: LogRow[];
  eventRows: LogRow[];
  onClose: () => void;
}) {
  const lang = useLang();
  const attrGroups = useMemo(() => groupSpanAttrs(span.attributes), [span.attributes]);
  const resGroups = useMemo(() => groupResourceAttrs(span.resourceAttributes), [span.resourceAttributes]);
  const spanLogs = useMemo(
    () => [...eventRows, ...logs].filter(r => r.spanId === span.spanId).sort((a, b) => a.timestamp - b.timestamp),
    [logs, eventRows, span.spanId]);
  const durNs = Math.max(0, span.endTime - span.startTime);
  const offsetNs = Math.max(0, span.startTime - traceStartNs);
  const err = spanHasError(span);
  const exceptions = (span.events ?? []).filter(e => e.name === 'exception');
  const attrCount = attrGroups.reduce((n, g) => n + g.entries.length, 0);
  const resCount = resGroups.reduce((n, g) => n + g.entries.length, 0);

  return (
    <section className="kiosk-span" aria-label={t('ui.t.spanDetails', lang)}>
      <div className="kiosk-span__head">
        <SvcBadge name={span.serviceName} color={svcColor} />
        <span className="kiosk-span__name" title={span.name}>{displaySpanName(span)}</span>
        {/* v0.10.929 (K5) — SpanDetail / TraceKiosk ile aynı kural: renk ve rozet
            yalnız sapmada (ERROR); sağlıklı span'de kelime (ok/unset) sr-only —
            görsel boş, ekran okuyucu durumu duyar. Durum metni facts satırında da var. */}
        {err
          ? <span className="badge b-err">ERROR</span>
          : <span className="sr-only">{span.statusCode || uiT('ui.m.unset')}</span>}
        <span className="trace-kiosk__brand-spacer" />
        {/* v0.10.926 — title kalır: panel TraceWaterfall renderDetail ile
            `.wf-row` içinde çizilir (tablo-dışı `content-visibility: auto`,
            sanal kipte `transform: translateY`) — ikisi de ui/Tooltip'in
            `position: fixed` kutusunu yakalar (Tooltip.tsx BİLİNEN SINIRLAR). */}
        <IconButton aria-label={t('ui.t.closeSpanDetailsEsc', lang)} title={t('tpp.closeTip', lang)}
          icon={<span aria-hidden="true">×</span>} onClick={onClose} />
      </div>
      {/* Tempo'nun span başlık satırı: Service · Duration · Start Time (trace
          başına göre +offset ve mutlak) · Kind · Status · Library. Trace state
          saklanmıyor (otel-conventions dönüştürücü §1 (eski otlp-converter): kayıp), çizilmez. */}
      <div className="kiosk-span__facts">
        <span><b>{uiT('ui.m.service3')}</b> {span.serviceName}</span>
        <span><b>{uiT('ui.m.duration2')}</b> {fmtNs(durNs)}</span>
        <span><b>{uiT('ui.m.startTime')}</b> +{fmtNs(offsetNs)} ({tsLong(span.startTime)})</span>
        <span><b>{uiT('ui.m.kind')}</b> {span.kind || 'internal'}</span>
        <span><b>{uiT('ui.m.status')}</b> {span.statusCode || uiT('ui.m.unset')}{span.statusMessage ? ` — ${span.statusMessage}` : ''}</span>
        {span.scopeName && <span><b>{uiT('ui.m.library')}</b> {span.scopeName}</span>}
        <span><b>Span ID:</b> <code className="trace-kiosk__id">{span.spanId}<CopyButton value={span.spanId} title={uiT('ui.m.copySpanId')} /></code></span>
        {span.parentSpanId && <span><b>{uiT('ui.m.parent')}</b> <code className="trace-kiosk__id">{span.parentSpanId}</code></span>}
      </div>
      <div className="kiosk-span__cols">
        <div>
          <div className="kiosk-span__col-title">{uiT('ui.m.spanAttributes')} <span className="kiosk-span__cnt">{attrCount}</span></div>
          {attrGroups.length === 0 && <div className="kiosk-span__empty">{t('ui.t.noAttributes', lang)}</div>}
          {attrGroups.map(g => <AttrGroup key={g.key} label={g.label} entries={g.entries} />)}
        </div>
        <div>
          <div className="kiosk-span__col-title">{uiT('ui.m.resourceAttributes')} <span className="kiosk-span__cnt">{resCount}</span></div>
          {resGroups.length === 0 && <div className="kiosk-span__empty">{t('ui.t.noResourceAttributes', lang)}</div>}
          {resGroups.map(g => <AttrGroup key={g.key} label={g.label} entries={g.entries} open={resourceGroupOpen(g.key)} />)}
        </div>
      </div>
      {exceptions.length > 0 && (
        <div className="ps-sec">
          <div className="ps-sec-title">Exception · {exceptions.length}</div>
          {exceptions.map((e, i) => (
            <div key={i} className="kiosk-span__exc">
              <div><b>{e.attributes?.['exception.type'] || 'exception'}</b> {e.attributes?.['exception.message'] || ''}</div>
              {e.attributes?.['exception.stacktrace'] && (
                <pre className="kiosk-span__stack">{e.attributes['exception.stacktrace']}</pre>
              )}
            </div>
          ))}
        </div>
      )}
      <div className="ps-sec">
        <div className="ps-sec-title">{tf('ui.f.spanLogs', lang, { c: spanLogs.length })}</div>
        {spanLogs.length > 0
          ? <LogTable logs={spanLogs} hideTraceColumn />
          : <div className="kiosk-span__empty">{t('ui.t.noLogRowLinked', lang)}</div>}
      </div>
    </section>
  );
}

// AttrGroup — Tempo'daki gibi katlanabilir grup (▾ Database 7): native
// <details open>, LogTable emsali; JS state yok.
function AttrGroup({ label, entries, open = true }: { label: string; entries: [string, string][]; open?: boolean }) {
  return (
    <details open={open} className="kiosk-span__group">
      <summary className="ps-sec-title">{label} <span className="kiosk-span__cnt">{entries.length}</span></summary>
      {/* v0.10.947 — statik tablo (T1): Tempo yoğunluğunda öznitelik listesi (`.kiosk-span .ps-kv`,
          etiket içeriğe sığar); KeyValue sıkı kip kazanınca SpanDetail'in `.ps-kv`siyle birlikte göçer. */}
      <table className="ps-kv ps-attrs"><tbody>
        {entries.map(([k, v]) => {
          const f = formatAttrValue(v); // v0.10.686 — Tempo: dizge tırnaklı, sayı mavi
          return <tr key={k}><td>{k}</td><td className={f.numeric ? 'kiosk-span__num' : attrValueMono(k, v) ? 'mono' : undefined}>{f.text}</td></tr>;
        })}
      </tbody></table>
    </details>
  );
}
