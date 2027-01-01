import { useEffect, useState, type ReactNode } from 'react';
import { Link } from 'react-router';
import { ReadFailed } from '@/components/coremetry/problems/ProblemTopCard';
import { Spinner, Empty } from './Spinner';
import { IconFlame } from './icons';
import { api } from '@/lib/api';
import { fmtFixed, fmtDurShort, fmtMs, fmtPct } from '@/lib/utils';
import type { RootCause, RootCauseBubbleUp, BubbleUpValue, RolloutEvidence, ChangedService } from '@/lib/types';
import { rolloutEvidenceHref, shortRevision, statusLabel as rolloutStatusLabel, statusTone as rolloutStatusTone } from '@/lib/rolloutRow';
import { Badge } from '@/components/ui/Badge';
import { DataTableState } from '@/components/ui/DataTable';
// v0.10.929 (K5) — durum tonu tek sözlükten; hafif yaprak (ProblemDetail değil — döngü/ağır zincir yok).
import { TriageStatusBadge } from '@/features/anomalies/statusTone';
import { tsLong } from '@/lib/utils';
import { traceHref } from '@/lib/traceHref';
import { coMovingCause, localizedNote } from '@/lib/rootCauseCandidates';
import { withBubbleUp, headlineNeedsBubble } from '@/lib/rootCauseProgressive';
import { uiRich } from '@/lib/i18nRich';
import { useT, useLang, t as tk, tf, type Lang, uiT } from '@/lib/i18n'; // v0.10.2285 — Türkçe kalan metinler arayüz dilinde (TR aynı)
import { DisclosureButton } from '@/components/ui/DisclosureButton';
// v0.10.1495 — kıyas bölümü problem türünden; bağlantısız co-mover'lar ayrı grup.
import { bubbleModeOf, bubbleCopyKeys, splitCorrelations } from '@/lib/rootCauseBubbleMode';
import type { RootCauseBubbleMode } from '@/lib/types';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { fmtInt } from '@/lib/format/number';

// RootCausePanel — the single "what changed / likely cause" surface for a
// Problem (v0.7.52, backend bundle shipped v0.7.51). Fetches
// /api/problems/{id}/rootcause ONCE on open (no polling — the data is anchored
// to a fixed window and reads expensively), then renders whichever signals are
// present, in triage priority order:
//   1. Likely-cause headline (synthesized from the strongest signal)
//   2. Smoking-gun dimension (bubble-up — error problems only)
//   3. Blast radius (who's downstream / cascading)
//   4. What changed (correlated services — the former standalone
//      CorrelationsPanel, folded in so it's one round-trip not two)
//   5. Exemplar trace (one representative bad trace)
// Every sub-signal is best-effort server-side, so a partial bundle still
// renders — the panel only shows the Empty state when nothing correlated.
// v0.9.860 (UX denetimi K1) — `window`: bu paneldeki servis linkleri OLAY
// bağlamında yaşıyor (problemin penceresi). Pencere üstten gelir; panelin
// kendi verisi zaman taşımıyor.
export function RootCausePanel({ problemId, service, window: win, onLoaded }: {
  problemId: string; service: string; window?: { fromNs: number; toNs: number };
  // v0.10.243 — ProblemDetail zaman çizgisi rollout işaretlerini buradan
  // alır (aynı /rootcause yanıtı; ikinci istek yok).
  onLoaded?: (rc: RootCause | null) => void;
}) {
  // v0.10.1119 — AŞAMALI ÇİZİM (operatör: soğuk açılış 30–45 sn). Tam demet
  // en yavaş alt-okumayı (BubbleUp: ham spans) bekliyordu; artık çekirdek
  // (/rootcause/core — MV + nokta okumaları) ve bubbleUp (/rootcause/bubbleup)
  // AYNI ANDA istenir, çekirdek gelir gelmez çizilir. İkisi birleşince ekran
  // tam demetin çizdiğiyle aynıdır (lib/rootCauseProgressive.ts).
  const [rc, setRc] = useState<RootCause | null | undefined>(undefined);
  // undefined = bubbleUp hâlâ hesaplanıyor; null = yok ya da okunamadı
  // (tam demette düşen alt-okuma da alanı boş bırakırdı — aynı çizim).
  const [bu, setBu] = useState<RootCauseBubbleUp | null | undefined>(undefined);
  // İstek DÜŞTÜ (500 / zaman aşımı / ağ) — "ayrışma yok"tan ayrı söylenir.
  // Manşet bu durumda bubbleUp'sız tam demetin manşetine döner (bu = null).
  const [buFailed, setBuFailed] = useState(false);
  const [tries, setTry] = useState(0); // "Tekrar dene": iki okumayı baştan yapar
  const t = useT();
  const lang = useLang();
  const [coMoversOpen, setCoMoversOpen] = useState(false);
  useEffect(() => {
    setRc(undefined);
    setBu(undefined);
    setBuFailed(false);
    let cancelled = false;
    api.problemRootCauseCore(problemId)
      .then(r => { if (cancelled) return; setRc(r ?? null); onLoaded?.(r ?? null); })
      .catch(() => { if (cancelled) return; setRc(null); onLoaded?.(null); });
    api.problemRootCauseBubbleUp(problemId)
      .then(r => { if (!cancelled) setBu(r ?? null); })
      .catch(() => { if (!cancelled) { setBu(null); setBuFailed(true); } });
    return () => { cancelled = true; };
    // onLoaded kimliği her render değişebilir; yalnız problemId (ve Tekrar dene) tetikler.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [problemId, tries]);

  if (rc === undefined) return <Spinner label={uiT('ui.m.loadingRootCauseSignals')} />;
  if (rc === null) {
    return <ReadFailed text={uiT('ui.m.rootCauseAnalysisFailedToLoad')} onRetry={() => setTry(n => n + 1)} />;
  }

  // v0.10.1495 — kıyasın türü sunucudan (problem türü). none (runtime / db /
  // monitor): bölüm yok, manşet kıyası beklemez.
  const mode = bubbleModeOf(rc, bu);
  const bubbleOn = mode !== 'none';
  const copy = bubbleOn ? bubbleCopyKeys(mode) : null;
  const bubblePending = bubbleOn && bu === undefined;
  const full = withBubbleUp(rc, bubbleOn ? bu : null);
  const bubble = bubbleOn ? topBubble(full) : null;
  const blast = full.blastRadius && full.blastRadius.totalCallers > 0 ? full.blastRadius : null;
  // v0.9.836 — `?? []`: correlations da null gelebiliyordu (rootcause.go
  // goroutine'i nil dönüşle `[]` zarfını eziyordu). Aynı çökme sınıfı,
  // farklı metot ('filter').
  const corr = (full.correlations ?? []).filter(c => c.service !== service);
  // v0.10.1495 — topoloji kenarlı olanlar tabloda; yalnız zamanla birlikte
  // hareket edenler ayrı, kapalı grup (asla karışık değil).
  const { linked: corrLinked, unlinked: corrUnlinked } = splitCorrelations(corr);
  const rollouts: RolloutEvidence[] = full.hypothesis?.deep?.rollouts ?? [];
  // Manşet bubbleUp'a bağlıysa (deploy / sıcak rollout yok) o gelene dek
  // "inceleniyor" der — önce "localized" deyip sonra fikir değiştirmez.
  const headlinePending = bubblePending && headlineNeedsBubble(full, rollouts);
  const headline = likelyCause(full, service, bubble, rollouts, mode, lang);
  // buFailed: bubbleUp bilinmiyor — "ilişkili sinyal yok" boş hâli iddia edilmez.
  const nothing = !bubblePending && !(bubbleOn && buFailed) && !full.recentDeploy && !bubble && !blast && corr.length === 0 && !full.exemplar && rollouts.length === 0;

  if (nothing) {
    return (
      <Empty icon={<IconFlame size={28} />} title={uiT('ui.m.noCorrelatingSignals')}>
        {uiRich('ui.m.fireLocalized', { a: <b>{service}</b> })}
      </Empty>
    );
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
      {/* 1. Likely-cause headline — the one-line synthesis. */}
      {headlinePending ? (
        <div style={{
          padding: '10px 12px', borderRadius: 6,
          background: 'var(--bg2)', border: '1px solid var(--border)',
        }}>
          <div style={{
            fontSize: 10.5, fontWeight: 700, letterSpacing: 0.4,
            textTransform: 'uppercase', color: 'var(--text3)', marginBottom: 3,
          }}>{uiT('ui.m.likelyCause')}</div>
          <Spinner label={uiT('ui.m.comparingSpanAttributesInTheWindow')}
                   hint={uiT('ui.m.theOtherSignalsBelowAreAlready')} />
        </div>
      ) : (
      <div style={{
        padding: '10px 12px', borderRadius: 6,
        background: headline.bg, border: `1px solid ${headline.border}`,
        fontSize: 12.5, color: 'var(--text)', lineHeight: 1.5,
      }}>
        <div style={{
          fontSize: 10.5, fontWeight: 700, letterSpacing: 0.4,
          textTransform: 'uppercase', color: headline.accent, marginBottom: 3,
        }}>{uiT('ui.m.likelyCause')}</div>
        {headline.text}
      </div>
      )}

      {/* 2. Smoking-gun dimension (bubble-up). v0.10.1119 — ayrı istekle
          gelir; beklerken bölüm yerinde bir yükleniyor satırı durur. */}
      {bubblePending && copy && (
        <Section title={t(copy.title)} subtitle={uiT('ui.m.scanningSpansInTheAnalysisWindow')}>
          <Spinner label={uiT('ui.m.comparingAttributeValues')} />
        </Section>
      )}
      {bubbleOn && buFailed && copy && (
        <Section title={t(copy.title)}>
          <div style={{ fontSize: 12, color: 'var(--text3)' }} data-bubble-unavailable>
            {t('rootCause.bubbleUnavailable')}
          </div>
        </Section>
      )}
      {bubble && copy && (
        <Section title={t(copy.title)}
                 subtitle={`${t(copy.sub)} (${rootWindow(bu ?? rc)})`}>
          <div style={{ fontSize: 12, marginBottom: 6 }}>
            <code>{bubble.key}</code>
          </div>
          {bubble.values.slice(0, 5).map((v, i) => (
            <div key={i} style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 4 }}>
              <span style={{ flex: '0 0 38%', fontSize: 12, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}
                    title={v.value}>{v.value || '(empty)'}</span>
              <div style={{ flex: 1, height: 14, background: 'var(--bg3)', borderRadius: 3, position: 'relative' }}>
                <div style={{
                  position: 'absolute', inset: 0, width: `${Math.max(2, v.selectionPct * 100)}%`,
                  background: scoreColor(v.score), borderRadius: 3,
                }} />
              </div>
              <span className="mono" style={{ flex: '0 0 96px', textAlign: 'right', fontSize: 11, color: 'var(--text2)' }}>
                {pct(v.selectionPct)} <span style={{ color: 'var(--text3)' }}>/ {pct(v.baselinePct)}</span>
              </span>
            </div>
          ))}
          <div style={{ fontSize: 10.5, color: 'var(--text3)', marginTop: 4 }}>
            {t(copy.legend)}
          </div>
        </Section>
      )}

      {/* 3. Blast radius. */}
      {blast && (
        <Section title={uiT('ui.m.blastRadius')}
                 subtitle={blast.problemsFailed ? tf('unread.cascade', lang, { n: blast.totalCallers }) : uiT('ui.m.callerAlreadyCascading', { a: blast.totalCallers, b: blast.totalCallers === 1 ? '' : 's', c: blast.cascadingCallers })}>
          {/* v0.10.1495 (operatör: "0.0% hatalı 25 çağıran — ilişki söylenmeli") —
              bağın türü ve hata sütununun anlamı tablonun üstünde. */}
          <div style={{ fontSize: 11, color: 'var(--text3)', marginBottom: 4 }} data-blast-relation>
            {t('rootCause.blast.relation')}
          </div>
          <div className="table-wrap">
            {/* v0.10.945 — statik tablo (T1): en çok 6 çağıran, sabit öncelik sırası (hata → RPS); sıralanmaz. */}
            <table>
              <thead><tr>
                <th>{uiT('ui.m.caller')}</th>
                <th className="num" style={{ width: 70 }}>RPS</th>
                <th className="num" style={{ width: 80 }}>{uiT('ui.m.errors')}</th>
                <th style={{ width: 90 }}>{uiT('ui.m.state')}</th>
              </tr></thead>
              <tbody>
                {/* v0.10.967 (tablo standardı dilim 5, P-2) — statik tablonun durum satırı; colSpan = thead'deki 4 <th>.
                    Panelin yükleniyor / hata dönüşleri yukarıda kalır (yanıt bölümleri belirliyor). */}
                {(blast.callers ?? []).length === 0 ? (
                  <DataTableState colSpan={4} kind="empty" message={tf('rcp.blast.noCallers', lang, { svc: service })} />
                ) : [...(blast.callers ?? [])]
                  .sort((a, b) => b.errorRate - a.errorRate || b.rps - a.rps)
                  .slice(0, 6)
                  .map(c => (
                    <tr key={c.service}>
                      <td>
                        <EntityLink to={{ kind: 'service', name: c.service, opts: { range: win } }} style={{ fontWeight: 600 }}>
                          {c.service}
                        </EntityLink>
                      </td>
                      <td className="num">{fmtFixed(c.rps, 1)}</td>
                      <td className={`num ${c.errorRate > 0 ? 'cell-err' : 'cell-muted'}`}>
                        {/* v0.8.317 — BlastRadiusCaller.errorRate is a PERCENT
                            (chstore/blast_radius.go: errors*100/calls); pct()
                            multiplies a 0..1 fraction by 100, so a 3%-error
                            caller read "300%" on the triage drawer. */}
                        {fmtPct(c.errorRate, 1)}
                      </td>
                      <td>
                        {/* v0.10.929 (K5) — açık problem normal durum: STATUS_TONE open → nötr.
                            Sözlük hafif yaprak modülden (features/anomalies/statusTone) — elle kopya kural yok. */}
                        {c.hasOpenProblem
                          ? <TriageStatusBadge s="open" label={uiT('ui.m.open2')} />
                          : <span style={{ fontSize: 11, color: 'var(--text3)' }}>—</span>}
                      </td>
                    </tr>
                  ))}
              </tbody>
            </table>
          </div>
        </Section>
      )}

      {/* 4. What changed — correlated services (folded-in CorrelationsPanel). */}
      {corrLinked.length > 0 && (
        <Section title={uiT('ui.m.whatElseChanged')}
                 subtitle={uiT('ui.m.servicesThatMovedAroundTheFire')}>
          <div className="table-wrap">
            {/* v0.10.945 — statik tablo (T1): en çok 8 servis, sıralanmaz. v0.10.1063 — sıra
                sunucudan: olası neden (kenarlı + kötüleşen) önce, iyileşenler sonda; grup içi bileşik puan. */}
            <table>
              <thead><tr>
                <th className="num" style={{ width: 36 }}>#</th>
                <th>{uiT('ui.m.service')}</th>
                <th>{uiT('ui.m.whatChanged')}</th>
                <th className="num" style={{ width: 64 }}>{uiT('ui.m.score')}</th>
              </tr></thead>
              <tbody>
                {corrLinked.slice(0, 8).map((c, i) => (
                  <tr key={c.service}>
                    <td className="num cell-faint">{i + 1}</td>
                    <td>
                      <EntityLink to={{ kind: 'service', name: c.service, opts: { range: win } }} style={{ fontWeight: 600 }}>
                        {c.service}
                      </EntityLink>
                      {c.relation && <span className="cell-faint" style={{ marginLeft: 6, fontSize: 11 }}>{c.relation}</span>}
                      {changeBadge(c, lang)}
                    </td>
                    <td style={{ lineHeight: 1.5 }}>
                      {c.reasons.map((r, k) => <div key={k}>{r}</div>)}
                    </td>
                    <td className={`num cell-strong ${c.score > 50 ? 'cell-err' : c.score > 20 ? 'cell-warn' : 'cell-muted'}`}>{fmtFixed(c.score, 0)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Section>
      )}

      {/* 4b. v0.10.1495 (operatör: "bağlantı doğrulanamadı" denip aynı servisler
          etkilenen gibi listeleniyordu) — topoloji kenarı OLMAYAN, yalnız aynı
          pencerede hareket eden servisler: ayrı, KAPALI grup, sayımlı. Kök neden
          adayı değil; topoloji okunamadıysa bu da söylenir. */}
      {corrUnlinked.length > 0 && (
        <div data-co-movers>
          <DisclosureButton anatomy="row" expanded={coMoversOpen} onClick={() => setCoMoversOpen(o => !o)}>
            <span style={{ fontSize: 11, fontWeight: 700, letterSpacing: 0.4, textTransform: 'uppercase', color: 'var(--text2)' }}>
              {t('rootCause.coMovers.title')} ({corrUnlinked.length})
            </span>
          </DisclosureButton>
          <div style={{ fontSize: 10.5, color: 'var(--text3)', margin: '2px 0 6px' }}>
            {rc.topologyKnown === true ? t('rootCause.coMovers.note') : t('rootCause.coMovers.topoUnknown')}
          </div>
          {coMoversOpen && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
              {corrUnlinked.slice(0, 12).map(c => (
                <div key={c.service} style={{ display: 'flex', gap: 8, fontSize: 12, alignItems: 'baseline' }}>
                  <EntityLink to={{ kind: 'service', name: c.service, opts: { range: win } }} className="mono">{c.service}</EntityLink>
                  {changeBadge(c, lang)}
                  <span style={{ color: 'var(--text3)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}
                        title={c.reasons.join(' · ')}>{c.reasons[0] ?? ''}</span>
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      {/* 5. Exemplar trace. */}
      {rc.exemplar && (
        <Section title={uiT('ui.m.exemplarTrace')} subtitle={uiT('ui.m.oneRepresentativeBadTraceFromThe')}>
          <Link to={traceHref(rc.exemplar.traceId)}
                style={{
                  display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap',
                  padding: '8px 12px', borderRadius: 6, textDecoration: 'none',
                  background: 'var(--bg2)', border: '1px solid var(--border)',
                }}>
            {rc.exemplar.statusCode === 'error'
              ? <span className="badge b-err">ERROR</span>
              : <span className="sr-only">OK</span>}
            <span style={{ fontWeight: 600, color: 'var(--text)' }}>{rc.exemplar.name}</span>
            <span className="mono" style={{ fontSize: 12, color: 'var(--text2)' }}>
              {fmtMs(rc.exemplar.durationNs / 1e6)}
            </span>
            <span className="mono" style={{ fontSize: 11, color: 'var(--text3)', marginLeft: 'auto' }}>
              {rc.exemplar.traceId.slice(0, 16)}… ↗
            </span>
          </Link>
        </Section>
      )}

      {/* 5b. İlgili dağıtımlar (v0.10.243, Problem↔Rollout D3) — worker'ın
          puanladığı rollout kayıtları (≤3). RecentDeploy (deploy OLAYI) ile
          ayrı kaynak: burası Kubernetes rollout kaydı (span/KSM kanıtı).
          Puan bandı: 0–30 dk yüksek, 30–120 dk düşük; pod eşlemesi ayrıca
          işaretli. Satır = /rollouts çekmece linki. */}
      {rollouts.length > 0 && (
        <Section title={tk('rcp.rollouts', lang)}
                 subtitle={tk('rcp.rollouts.sub', lang)}>
          <div className="table-wrap">
            {/* v0.10.945 — statik tablo (T1): worker en çok 3 rollout puanlar; sıralanmaz. */}
            <table>
              <thead><tr>
                <th>{tk('rcp.rollouts.workload', lang)}</th>
                <th>{tk('rcp.rollouts.change', lang)}</th>
                <th style={{ width: 110 }}>{tk('rcp.rollouts.when', lang)}</th>
                <th style={{ width: 90 }}>{tk('rcp.rollouts.status', lang)}</th>
                <th className="num" style={{ width: 64 }}>{tk('rcp.rollouts.score', lang)}</th>
              </tr></thead>
              <tbody>
                {rollouts.map(ev => (
                  <tr key={`${ev.clusterId}/${ev.namespace}/${ev.workload}@${ev.revision}`}>
                    <td title={ev.reason}>
                      <Link to={rolloutEvidenceHref(ev)} style={{ fontWeight: 600 }}>
                        {ev.namespace}/{ev.workload}
                      </Link>
                      {ev.matchedBy === 'pod' && (
                        <span className="badge b-warn" style={{ marginLeft: 6 }} title={tk('rcp.rollouts.pod', lang)}>POD</span>
                      )}
                    </td>
                    <td className="mono">
                      {ev.prevImageTag && ev.imageTag && ev.prevImageTag !== ev.imageTag
                        ? <>{ev.prevImageTag} → {ev.imageTag}</>
                        : (ev.imageTag || shortRevision(ev.revision, ev.workload))}
                    </td>
                    <td className="mono cell-muted" title={tsLong(ev.startedAtNs)}>
                      {ev.ageMin <= 0 ? tk('rcp.rollouts.sameMin', lang) : tf('rcp.rollouts.ago', lang, { m: ev.ageMin })}
                    </td>
                    <td>
                      {/* v0.10.929 (K5) — ton rolloutRow statusTone()'dan TÜRER (Rollouts sayfası /
                          RolloutDrawer ile aynı; kayamaz): in_progress → info (sürüyor, sapma
                          değil), completed → success (GEÇİŞ), stalled → warning ve rolled_back →
                          danger (sapma kalır), superseded/bilinmeyen → nötr. */}
                      <Badge tone={rolloutStatusTone(ev.status)}>
                        {rolloutStatusLabel(ev.status) /* v0.10.1421 — rozet sözlüğü (İngilizce) */}
                      </Badge>
                    </td>
                    <td className={`num cell-strong ${ev.band === 'high' ? 'cell-err' : 'cell-warn'}`}>
                      {fmtFixed(ev.score, 2)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Section>
      )}

      {/* 6. Neye bakıldı (v0.9.1066, Faz 3.1 / K7) — derin soruşturmanın
          denetim izi. Bugüne dek yalnız LLM prompt'una ve MCP'ye gidiyordu;
          operatör "hangi sinyale bakıldı, ne bulundu"yu göremiyordu.
          found=false bir kanıt DEĞİL, "bakıldı ve bulunamadı"dır — asimetri
          görsel olarak korunur (soluk satır), aday listesine sızmaz. */}
      {/* v0.10.452 (log arama denetimi C3) — servis kapsamlı kalıcı Drain
          şablonları; sayım ÖMÜR BOYU (pencere sayımı değil) — alt başlık söyler. */}
      {(rc.hypothesis?.deep?.templates?.length ?? 0) > 0 && (
        <Section title={tk('rcp.tpl', lang)}
                 subtitle={tk('rcp.tpl.sub', lang)}>
          <div className="table-wrap">
            {/* v0.10.945 — statik tablo (T1): sunucu en çok 5 şablon döner (deepEvidenceLimit), sayıma göre sıralı. */}
            <table>
              <thead><tr><th>{tk('rcp.tpl.template', lang)}</th><th className="num" style={{ width: 90 }}>{tk('rcp.tpl.total', lang)}</th><th style={{ width: 110 }}>{tk('rcp.tpl.lastSeen', lang)}</th></tr></thead>
              <tbody>
                {rc.hypothesis!.deep!.templates!.map(tp => (
                  <tr key={tp.id}>
                    <td className="mono" title={tp.sample}>{tp.template}</td>
                    <td className="num">{fmtInt(tp.totalCount)}</td>
                    <td className="mono cell-muted" title={tsLong(tp.lastSeen)}>{tsLong(tp.lastSeen)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Section>
      )}
      {(rc.hypothesis?.deep?.checked?.length ?? 0) > 0 && (
        <Section title={tk('rcp.checked', lang)}
                 subtitle={tk('rcp.checked.sub', lang)}>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
            {rc.hypothesis!.deep!.checked!.map((c, i) => (
              <div key={i} style={{
                display: 'flex', alignItems: 'baseline', gap: 8, fontSize: 12,
                color: c.found ? 'var(--text)' : 'var(--text3)',
              }}>
                <span style={{ flex: '0 0 14px', color: c.found ? 'var(--text2)' : 'var(--text3)' }}>
                  {c.found ? '✓' : '—'}
                </span>
                <span style={{ flex: '0 0 120px', fontWeight: 600 }}>{c.family}</span>
                <span style={{ flex: 1, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}
                      title={c.detail}>
                  {c.found ? c.detail : tk('rcp.checked.none', lang)}
                </span>
              </div>
            ))}
          </div>
        </Section>
      )}
    </div>
  );
}

// Section — uniform sub-header + body wrapper for each root-cause signal.
function Section({ title, subtitle, children }: { title: string; subtitle?: string; children: ReactNode }) {
  return (
    <div>
      <div style={{ display: 'flex', alignItems: 'baseline', gap: 8, marginBottom: 6 }}>
        <span style={{ fontSize: 11, fontWeight: 700, letterSpacing: 0.4, textTransform: 'uppercase', color: 'var(--text2)' }}>
          {title}
        </span>
        {subtitle && <span style={{ fontSize: 10.5, color: 'var(--text3)' }}>{subtitle}</span>}
      </div>
      {children}
    </div>
  );
}

// likelyCause synthesizes the single strongest signal into a one-liner +
// tone. Priority: deploy regression > concentrated error dimension >
// co-moving service > localized.
function likelyCause(
  rc: RootCause, service: string,
  bubble: { key: string; values: BubbleUpValue[] } | null,
  rollouts: RolloutEvidence[] = [],
  mode: RootCauseBubbleMode = 'errors',
  lang: Lang = 'tr',
): { text: ReactNode; accent: string; bg: string; border: string } {
  const deploy = { accent: 'var(--warn)', bg: 'color-mix(in srgb, var(--warn) 10%, transparent)', border: 'color-mix(in srgb, var(--warn) 40%, transparent)' };
  const dim = { accent: 'var(--err)', bg: 'color-mix(in srgb, var(--err) 8%, transparent)', border: 'color-mix(in srgb, var(--err) 35%, transparent)' };
  const corr = { accent: 'var(--accent2)', bg: 'color-mix(in srgb, var(--accent) 8%, transparent)', border: 'color-mix(in srgb, var(--accent) 35%, transparent)' };
  const local = { accent: 'var(--text3)', bg: 'var(--bg2)', border: 'var(--border)' };

  if (rc.recentDeploy) {
    return {
      ...deploy,
      // v0.10.2564 — sürüm = imaj tag'i; tag bilinmiyorsa sürüm yazılmaz.
      text: uiRich('ui.m.causeDeploy', {
        a: <><b>deploy</b>{rc.recentDeploy.version ? <> — <code>{rc.recentDeploy.version}</code></> : null}</>,
        b: <b>{fmtDurShort(rc.recentDeploy.ageSeconds)}</b>,
      }),
    };
  }
  // v0.10.243 — deploy OLAYI yoksa ama yüksek bantlı rollout kaydı varsa
  // manşet odur (0–30 dk). Düşük bant (30–120 dk) manşet olmaz; tabloda kalır.
  const hot = rollouts.find(r => r.band === 'high');
  if (hot) {
    return {
      ...deploy,
      text: <>{uiRich(hot.ageMin <= 0 ? 'ui.m.causeRolloutSame' : 'ui.m.causeRollout', {
        a: <><b>rollout</b> — <code>{hot.namespace}/{hot.workload}</code>{hot.imageTag ? <> → <code>{hot.imageTag}</code></> : null}</>,
        b: <b>{hot.ageMin}</b>,
      })}
        {hot.status === 'stalled' ? ' ' + uiT('ui.m.andIsStalled') : hot.status === 'rolled_back' ? ' ' + uiT('ui.m.andWasRolledBack') : ''}</>,
    };
  }
  const top = bubble?.values[0];
  if (mode !== 'none' && bubble && top && top.score >= 0.2) {
    // v0.10.1495 — hata dili yalnız hata problemlerinde; diğerlerinde kıyas
    // önceki eş-boy pencereye karşı.
    return {
      ...dim,
      text: uiRich(mode === 'errors' ? 'ui.m.causeErrorsIn' : 'ui.m.causeStandsOut', {
        a: <code>{bubble.key}={top.value || uiT('ui.m.empty')}</code>,
        b: <b>{pct(top.selectionPct)}</b>,
        c: pct(top.baselinePct),
      }),
    };
  }
  const co = coMovingCause(rc, service);
  if (co) {
    const rel = co.relation === 'upstream' ? 'upstream' : co.relation === 'downstream' ? 'downstream' : 'upstream / downstream';
    // v0.10.1063 — trafiği kesilen bağımlılık "co-moving" değil, SÖNEN komşu.
    return {
      ...corr,
      text: uiRich(co.direction === 'lost' ? 'ui.m.causeLost' : 'ui.m.causeMoving', {
        a: <b>{co.service}</b>,
        b: fmtFixed(co.score, 0),
        c: rel,
      }),
    };
  }
  // v0.10.1063 — başka servisler kıpırdadıysa ama hiçbiri neden değilse
  // bunu SÖYLE (topoloji okunamadıysa "doğrulanamadı" — localizedNote).
  return {
    ...local,
    text: <>{uiRich('ui.m.causeLocal', { a: <b>{service}</b> })}{localizedNote(rc, service, undefined, lang)}.</>,
  };
}

// changeBadge — v0.10.1063. "What else changed" satırında yön/bağ etiketi.
function changeBadge(c: ChangedService, lang: Lang): ReactNode {
  if (c.direction === 'better') return <Badge tone="success" style={{ marginLeft: 6 }} title={tk('rcp.chg.better.title', lang)}>{tk('rcp.chg.better', lang)}</Badge>;
  if (c.direction === 'lost') return <Badge tone="warning" style={{ marginLeft: 6 }} title={tk('rcp.chg.lost.title', lang)}>{tk('rcp.chg.lost', lang)}</Badge>;
  if (c.direction === 'quieter') return <Badge tone="neutral" style={{ marginLeft: 6 }} title={tk('rcp.chg.quieter.title', lang)}>{tk('rcp.chg.quieter', lang)}</Badge>;
  return null;
}

// topBubble flattens the bubble-up result to the single most over-represented
// attribute (the one whose top value has the highest score), returning its
// values sorted desc for the bar list. null when bubble-up is absent or flat.
//
// v0.9.836 — NULL TOLERANSI. Sunucu `"attributes": null` gönderebiliyordu
// (bubbleup.go erken dönüşleri) ve `.length` orada çöküyordu: ErrorBoundary,
// sayfanın tamamı. Backend artık boş dizi gönderiyor AMA bu tolerans
// kalıyor — prod'da eski binary ve 60 sn cache'li ESKİ yanıtlar dolaşımda.
// Test edilebilir olsun diye export edildi (RootCausePanel.test.ts).
export function topBubble(rc: RootCause): { key: string; values: BubbleUpValue[] } | null {
  const attrs = rc.bubbleUp?.attributes ?? [];
  if (attrs.length === 0) return null;
  let best: { key: string; values: BubbleUpValue[] } | null = null;
  for (const attr of attrs) {
    const values = [...(attr.values ?? [])].sort((a, b) => b.score - a.score);
    const topScore = values[0]?.score ?? 0;
    if (topScore > 0 && (!best || topScore > (best.values[0]?.score ?? 0))) {
      best = { key: attr.key, values };
    }
  }
  return best;
}

// rootWindow — human window length for sub-headers ("over 18m").
function rootWindow(rc: { fromNs: number; toNs: number }): string {
  return `over ${fmtDurShort((rc.toNs - rc.fromNs) / 1e9)}`;
}

// scoreColor — over-representation heat: deep red for a strong smoking gun,
// fading to muted as the score approaches the baseline.
function scoreColor(score: number): string {
  if (score >= 0.4) return 'var(--err)';
  if (score >= 0.15) return 'var(--warn)';
  return 'var(--accent2)';
}

// fmtAgo — compact "6m" / "2h" / "3d" age. Local copy (the AnomaliesPage one
// isn't exported); trivial enough not to warrant a shared-util churn.

// pct — 0..1 fraction → whole-number percent string.
function pct(f: number): string {
  return fmtPct(f * 100, 0);
}
