// InboxCells — Problems (/inbox) satır hücreleri (Etki, Ne zamandır, İlgilenen ve varsayılan
// gizli Ekip / Güven / Kanıt). "Ne oldu" hücresi components/coremetry/problems/ProblemRowTitle'da.
import { Users, Shield } from 'lucide-react';
import { tsLong, tsCompact, fmtDurShort } from '@/lib/utils';
import { derivedTeamTitle } from '@/lib/problemSubject';
import { Badge } from '@/components/ui/Badge';
import type { InboxItem, InboxCluster, ProblemStandard } from '@/lib/types';
import { Link } from 'react-router';
import { t, tf, useLang, type Lang } from '@/lib/i18n'; // v0.10.2283 — hücre metinleri arayüz dilinde (TR aynı)
import {
  stdRequestImpact, stdImpactView, stdImpactSecondary, stdConfidenceTone, stdConfidenceLabel, stdGateTitle,
} from '@/lib/problemStandardView';
import { impactSummaryText } from '@/lib/impactSummaryView';
import { plainImpact, rowSince } from '@/lib/problemPlain';
import { WrapText } from '@/components/coremetry/problems/ProblemRowTitle';
import { spreadOf, spreadTitle } from '@/features/anomalies/spread';
import { inboxRowTeam } from '@/components/coremetry/problems/inboxRowActions';

// teamTitle — ekip hücresinin title'ı (v0.9.1345). Takım TÜRETİLMİŞSE (db
// konuları) title bunu söyler; hücrede ayrıca görünür bir '≈' var: yalnız
// tooltip'e saklamak, üstüne gelmeyen operatör için kesin bir atıftan
// farksız olurdu. Liste şablonu K27 (2026-12-18): hücre artık tıklanmaz
// (süzme satırın ⋯ menüsünde, "Bu takıma süz"), title süzgeç ipucu taşımaz.
function teamTitle(it: InboxItem, lang: 'en' | 'tr'): string | undefined {
  return it.teamsVia ? derivedTeamTitle(it.teamsVia, it.service, lang) : undefined;
}

// v0.10.922 (sade palet adım 1) — atanan kişi/takım üst veri: mavi değil nötr.
// TeamCell — v0.10.2121 "Ekip" kolonu (plan §4): tek ekip → ad; çok ekipli
// exception → "N ekip" (liste title'da); eşleme yok → soluk "sahipsiz". Owner
// yoksa SRE. Liste şablonu K27 (a), 2026-12-18: yalnız gösterir; tıkla-süz
// (?team=, owner VEYA SRE) satırın ⋯ menüsünde "Bu takıma süz" (InboxRowMenu).
export function TeamCell({ it }: { it: InboxItem }) {
  const lang = useLang();
  if (it.teams && it.teams.length >= 2) {
    return <span className="ib-team" title={it.teams.join(', ')}>{tf('inbox.cell.teams', lang, { n: it.teams.length })}</span>;
  }
  const team = inboxRowTeam(it);
  if (!team) return <span className="cell-faint">{t('inbox.cell.unowned', lang)}</span>;
  return (
    <span className="ib-team" title={teamTitle(it, lang)}>
      {it.ownerTeam ? <Users size={11} strokeWidth={1.75} aria-hidden="true" /> : <Shield size={11} strokeWidth={1.75} aria-hidden="true" />} {it.teamsVia ? '≈ ' : ''}{team}
    </span>
  );
}

export function AssigneePill({ v }: { v: string }) {
  const isTeam = !v.includes('@');
  return (
    <span className="badge b-gray" title={v}>
      {isTeam && <Users size={11} strokeWidth={1.75} />}<span className="dt-trunc">{v}</span>
    </span>
  );
}

// graphClusterSummary — SAF (v0.10.2473): katlanan satırın özeti. Etkilenen
// servis sayısı kümenin TAMAMINDAN (süzgeçten bağımsız); bilinmiyorsa (0)
// varlık sayısı. Problem sayısı açılan listeyle aynı: bu görünümdeki üyeler.
export function graphClusterSummary(c: InboxCluster, t: (k: string, v: Record<string, string | number>) => string): string {
  const m = c.members.length;
  return c.services && c.services > 0
    ? t('pg.cluster.summary', { s: c.services, m })
    : t('pg.cluster.summaryEnt', { n: c.entities, m });
}

// GraphClusterMembers — v0.10.2341 (entity grafı S4): katlanan kümenin üyeleri.
// Yalnız sunucu katladıysa (S4 açık) gelir; kapalıyken satırda hiçbir şey
// çizilmez. Her üye kendi Problem detayına açılır (katlanan satır erişilebilir
// kalır). Kapalı <details>: satır yüksekliği değişmez.
export function GraphClusterMembers({ cluster, hrefOf }: { cluster?: InboxCluster; hrefOf: (problemId: string) => { to: string; replace?: boolean; state?: unknown } | null }) {
  const lang = useLang();
  if (!cluster || cluster.members.length < 2) return null;
  return (
    <details className="triage-sub" data-testid="pg-cluster" onClick={e => e.stopPropagation()}>
      <summary style={{ cursor: 'pointer' }} data-testid="pg-cluster-summary">{graphClusterSummary(cluster, (k, v) => tf(k, lang, v))}</summary>
      <ul style={{ margin: 0, padding: 0, listStyle: 'none' }}>
        {cluster.members.map(m => {
          const l = hrefOf(m.problemId);
          const label = `${m.name}${m.title ? ` · ${m.title}` : ''}`;
          return (
            <li key={m.problemId} data-testid="pg-cluster-member">
              {l ? <Link to={l.to} replace={l.replace} state={l.state} className="cell-link">{label}</Link> : label}
              {m.priority ? ` · ${m.priority}` : ''}
              {m.owner ? ` · ${tf('pg.owner', lang)}` : m.link ? ` · ${m.link}` : ''}
              {m.late ? ` · ${tf('pg.late', lang)}` : ''}
            </li>
          );
        })}
      </ul>
    </details>
  );
}

// ── v0.10.2395 — Etki / Güven / Kanıt hücreleri (triage mockup liste dilimi) ──
// Veri satırda (std, eventCount); hücre başına istek yok. Eksik değer soluk "—".

// ImpactCell — "Etki": ölçülmüş tek büyüklük (lib/problemPlain plainImpact); ölçülmemişse
// soluk "—". Standardın ayrıntılı etki metni ve ölçülmüş ek bilgi ipucunda.
export function ImpactCell({ it, spreadWin }: { it: InboxItem; spreadWin?: number }) {
  const lang = useLang();
  const std = it.std;
  const spread = spreadOf(it.exception); // aynı exception'ı atan öteki servisler ipucunda adıyla
  const req = std ? stdRequestImpact(std, lang) : null;
  const more = [spread ? spreadTitle(spread.n, spread.partners, spreadWin, lang) : '', ...(std
    ? [impactSummaryText(std.impactSummary, lang), req ? req.main : stdImpactView(std, lang).text, stdImpactSecondary(std, lang)]
    : [])].filter(Boolean).join('\n');
  const text = plainImpact(it, lang);
  return text
    ? <WrapText title={more || undefined} testId="ib-impact">{text}</WrapText>
    : <span className="cell-faint" title={more || t('pp.imp.unknown', lang)}>—</span>;
}

// SinceCell — "Ne zamandır": tek birim süre; başlangıç (ve bitiş) damgası ipucunda.
export function SinceCell({ it }: { it: InboxItem }) {
  const text = rowSince(it, useLang());
  if (!text) return <span className="cell-faint">—</span>;
  return <WrapText title={tsLong(it.std?.since.startedAt || it.startedAt)}>{text}</WrapText>;
}

// ConfidenceCell — "Güven": YÜKSEK yeşil / ORTA sarı / DÜŞÜK nötr (stdConfidenceTone);
// kapı dökümü title'da (detay kartıyla aynı metin).
export function ConfidenceCell({ std }: { std?: ProblemStandard }) {
  const lang = useLang();
  if (!std) return <span className="cell-faint">—</span>;
  return (
    <Badge tone={stdConfidenceTone(std.confidence.level)} title={stdGateTitle(std, lang)}>
      {stdConfidenceLabel(std.confidence.level, lang)}
    </Badge>
  );
}

// EvidenceCell — "Kanıt": Problem'e bağlı olay sayısı (eventCount, sahibin
// kendi sinyali dahil). Sayı gelmediyse (üyesi olamayan tür / sayım okunamadı)
// "kanıt yok" DENMEZ: soluk "—". Tipli kanıt sayısı uydurulmaz.
export function EvidenceCell({ it }: { it: InboxItem }) {
  const lang = useLang();
  const n = it.eventCount ?? 0;
  if (n < 1) return <span className="cell-faint">—</span>;
  return <span title={t('inbox.evidence.title', lang)}>{tf('inbox.evidence', lang, { n })}</span>;
}

// ClosedWhen — v0.10.2476 (Kapanan görünümü): zaman hücresi kapanış anını ve
// Problem'in süresini (başlangıç → kapanış) çizer; tam damga title'da.
export function ClosedWhen({ startedAt, resolvedAt, lang }: { startedAt: number; resolvedAt: number; lang: Lang }) {
  const dur = startedAt > 0 && resolvedAt > startedAt ? fmtDurShort((resolvedAt - startedAt) / 1e9) : null;
  return (
    <span title={tf('inbox.closed.at.title', lang, { t: tsLong(resolvedAt) })}>
      <span className="mono">{tsCompact(resolvedAt)}</span>
      <div className="ib-when__ago">{dur ? tf('inbox.closed.lasted', lang, { d: dur }) : t('inbox.closed.at', lang)}</div>
    </span>
  );
}
