import { fmtPct } from '@/lib/utils';
import { upTo } from '@/lib/format/number';
import { ArrowUp, ArrowDown } from 'lucide-react';
import { t, useLang, uiT } from '@/lib/i18n'; // v0.10.2312 — rozet metni arayüz dilinde (TR aynı)

// TrendDelta — small arrow + % change next to a metric value.
// kind='lowerBetter' → red when current > prior (regression),
//                       neutral --text2 when current < prior (improvement;
//                       v0.10.929 K5 — iyileşme renksiz, Sparkline emsali).
// kind='neutral' → just direction tint, no value judgement
//                  (used for calls — more traffic isn't inherently
//                   bad, less isn't inherently good).
// Threshold: |delta| < 5% renders as a neutral "·" so noise
// doesn't paint every cell colorful.
//
// v0.9.818 — the prior===0 chip said "NEW", which was a claim the data
// cannot support. Every surface that feeds this component compares two
// TOP-N reads (endpoints LIMIT n, databases LIMIT 5000, messaging LIMIT
// 200): a row missing from the prior payload may simply have ranked
// below that window's cut. The honest sentence is "new to this LIST",
// and the title now says why.
//
// v0.8.360 — moved verbatim out of Endpoints.tsx so the detail
// drawer's header RED strip shares the exact same delta affordance
// as the table cells (one design language; an import cycle
// Endpoints ↔ DetailDrawer is avoided by hosting it here).
// v0.8.364 (Stage-2 M1) — promoted verbatim from pages/endpoints/
// to components/: the messaging overview (DependenciesTable, a
// components/-level file) adopted compare=prior, and components/
// must not import from pages/. Props unchanged; still the single
// implementation.
//
// v0.10.1025 (Databases dilim 3) — `zeroPrior`: prior===0 iken NE
// söylendiği çağırana bağlı. "listede yeni" cümlesi iki TOP-N okumasını
// kıyaslayan tablolar için doğru; /database gibi TEK varlığın detayında
// kıyaslanan bir liste YOK, orada doğru cümle "önceki pencerede 0'dı".
// Varsayılan 'new-in-list' — mevcut çağıranların çıktısı birebir aynı.
// 'was-zero' rozeti ok'la aynı renk kuralını izler: 0'dan artış
// lowerBetter'da KÖTÜLEŞME (--err), neutral'da yön tonu (--accent2).
// v0.10.2312 — metinler katalogda: td.wasZero / td.wasZeroTitle; "listede yeni"
// ep.listNew / ep.listNewTitle (lib/endpointHonesty LIST_NEW_* ile aynı TR değer).
// 2026-12-18 (Endpoints tur 2) — üçüncü kip 'new': önceki okuması satır ANAHTARLARIYLA yapılan tablo (Endpoints)
// "yeni" der (ep.listNew: önceki pencerede çağrı yok). Varsayılan 'new-in-list' iki top-N okumasını kıyaslayan
// tablolarda (Databases, Messaging) "listede yeni" olarak kalır (td.listNew): orada "yeni" kanıtsız bir iddia olurdu.
export function TrendDelta({ cur, prior, kind, zeroPrior = 'new-in-list' }: {
  cur: number; prior?: number; kind: 'lowerBetter' | 'neutral';
  zeroPrior?: 'new-in-list' | 'was-zero' | 'new';
}) {
  const lang = useLang();
  if (prior === undefined || prior === null) return null;
  if (prior === 0) {
    if (cur === 0) return null;
    if (zeroPrior === 'was-zero') {
      return (
        <span data-trend-delta="was-zero" style={{
          marginLeft: 4, fontSize: 9,
          color: kind === 'lowerBetter' ? 'var(--err)' : 'var(--accent2)',
          fontFamily: 'var(--font-mono)',
          display: 'inline-flex', alignItems: 'center', gap: 1,
          // dar karoda "önce" ile "0" ayrı satırlara düşmesin
          whiteSpace: 'nowrap',
        }}
          title={t('td.wasZeroTitle', lang)}>
          <ArrowUp size={9} strokeWidth={2.5} />
          {t('td.wasZero', lang)}
        </span>
      );
    }
    return (
      <span className="badge b-info" title={t(zeroPrior === 'new' ? 'ep.listNewTitle' : 'td.listNewTitle', lang)}
        style={{ marginLeft: 4, fontSize: 9, textTransform: 'none', letterSpacing: 0 }}>
        {t(zeroPrior === 'new' ? 'ep.listNew' : 'td.listNew', lang)}
      </span>
    );
  }
  const pct = ((cur - prior) / prior) * 100;
  const abs = Math.abs(pct);
  if (abs < 5) {
    return (
      <span style={{ marginLeft: 4, color: 'var(--text3)', fontSize: 9 }}>·</span>
    );
  }
  const up = pct > 0;
  let color = 'var(--text3)';
  if (kind === 'lowerBetter') {
    color = up ? 'var(--err)' : 'var(--text2)';
  } else if (kind === 'neutral') {
    color = up ? 'var(--accent2)' : 'var(--text3)';
  }
  return (
    <span style={{
      marginLeft: 4, fontSize: 9, color,
      fontFamily: 'var(--font-mono)',
      display: 'inline-flex', alignItems: 'center', gap: 1,
    }}
      title={uiT('ui.m.priorWindow', { a: upTo(prior, 1, lang) })}>
      {up ? <ArrowUp size={9} strokeWidth={2.5} /> : <ArrowDown size={9} strokeWidth={2.5} />}
      {fmtPct(abs, 0)}
    </span>
  );
}
