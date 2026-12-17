// ExplainBody — v0.10.165: CoSRE cevap kartının SABİT gövde anatomisi (tasarım
// etüdü «cevap paneli» seçenek A «Yapılandırılmış kart», iki yargıçta birinci;
// dilim 1, sıfır backend). Sıra her türde aynı:
//   Karar (v0.10.2505: cevap açık **Karar:** paragrafıyla başlıyorsa onun TAMAMI — bölümlü trace
//   açıklaması, 2-3 cümle; yoksa Kök Neden / Olası neden bölümünün ilk cümlesi; bölüm tek cümleyse
//   ÇİZİLMEZ — kopya olurdu; çizilince aynı cümle gövdeden DÜŞER; kod kartı
//   açıkken ilk kart Karar çizmez — iki rakip Karar olmasın, `verdict`) →
//   Kanıt (span/trace kimlik sayısı; v0.10.1033'ten beri span'ler waterfall'da
//   kutulu, trace'ler AIDrawer'ın altındaki listede — yalnız sayfada gerçekten
//   gösterilenler sayılır, ipucu `evidenceHint`) → kod alıntıları (oluklu
//   çitler gövdeden buraya hoist; Markdown CodeBlock anatomy: satır numarası
//   oluğu, dosya başlığı, mapper etiketi) → bölümler (Stacktrace Detayı'nın
//   stack çiti yerinde kalır, katlanır) → dipnot/geri bildirim (çağıran çizer).
// Akış SÜRERKEN ham metin aynen akar (yarım çit titremesin); anatomi yalnız
// bitmiş metne uygulanır. Güven puanı çizilmez (böyle bir alan yok — brief §5).
// v0.10.1065 — v0.10.948 incelemesinin gövde ekleri (`id`siz kanıt linkleri,
// `sources` kaynak durumu dipnotu, metindeki "Kaynak durumu" bloğunun
// ayrılması, beş başlıklı / güven satırlı cevap şekli) erişilemeyen inceleme
// hattıyla silindi; v0.10.1036'dan beri sunucu hiçbirini üretmiyordu.
import { useMemo } from 'react';
import { RenderedMarkdown, CodeBlock } from '@/components/Markdown';
import type { IdLink } from '@/components/ai/inlineIdLinks';
import { useCatalogs } from '@/lib/i18n';
import { tCosre } from './capabilityHints';
import { verdictLine, verdictSection, hasFixBlock, hoistCodeQuotes, dropVerdictSentence, dropLogStateBullet } from './explainAnatomy';
import { normalizeMathEscapes } from '@/components/mathEscapes'; // v0.10.1396
import { HlText, ChainFlow } from './HlText'; // v0.10.2374 — Karar şeridi: otomatik vurgu + çağrı zinciri
import { splitChain } from './callChain';
import { useTypewriter } from './useTypewriter'; // v0.10.1384 — tüm cevap tek seferde gelince hızlı yazma
import { traceLogEvidence } from '@/lib/explainLogEvidence'; // v0.10.1742
import type { TraceLogOutcome } from '@/lib/types';

// oracle — v0.10.921 (Kademe A): Explain'e giren Oracle hata satırı sayısı.
// logs — v0.10.1742: trace log okumasının sonucu (N satır / log yok / okunamadı).
export interface ExplainEvidence { spans: number; traces: number; oracle?: number; logs?: TraceLogOutcome }

// evidenceHint — Kanıt satırının ipucu; yalnız DOĞRU olanı söyler.
// v0.10.1033 (operatör: "Kanıt span'lere gerek yok") — span kimlikleri artık
// çekmecede listelenmiyor; görünür oldukları tek yer waterfall'daki kutu
// (v0.9.408). Trace kimlikleri exception çekmecesinin altındaki "Kanıt
// trace'leri" listesinde kalıyor. Oracle satırı hiçbir yerde listelenmez →
// tek başına ipucu yok (eski "kimlikler çekmecenin altında" orada da yanlıştı).
function evidenceHint(ev: ExplainEvidence): string {
  const spans = ev.spans > 0;
  const traces = ev.traces > 0;
  if (spans && traces) return "span'ler waterfall'da kutulu, trace'ler çekmecenin altında";
  if (spans) return "waterfall'da kutulu";
  if (traces) return 'kimlikler çekmecenin altında, satır satır';
  return '';
}

const verdictStep = (s: string) => <HlText text={s} />;

export function ExplainBody({ text: rawText, busy, links, evidence, verdict: wantVerdict = true, revealAt }: {
  text: string;
  busy: boolean;
  links?: IdLink[];
  /** ilk cevabın kanıt kimlik sayıları (exception/trace); yoksa satır çizilmez */
  evidence?: ExplainEvidence;
  /** false → Karar satırı çizilmez (kod kartı açıkken ilk kart) */
  verdict?: boolean;
  /**
   * v0.10.1384 — cevap TEK SEFERDE geldiyse (akış yok, önbellek değil) varış
   * anı (Date.now()). Karar / Kanıt / kod alıntıları TAM metinden hemen çizilir;
   * yalnız gövde düzyazısı ≤1,2 sn'de açılır, tıklayınca biter.
   */
  revealAt?: number;
}) {
  // v0.10.1396 (operatör: "yine rightarrow konusu") — Karar şeridi düz metin
  // çizilir, RenderedMarkdown'ın normalizeMathEscapes'inden geçmiyordu:
  // "$\rightarrow$" olduğu gibi görünüyordu. Metin GİRİŞTE bir kez normalize
  // edilir; Karar, kod alıntıları ve gövde aynı metinden türer (Karar cümlesinin
  // gövdeden düşürülmesi de böylece birebir eşleşir).
  const text = useMemo(() => normalizeMathEscapes(rawText ?? '', { streaming: busy }), [rawText, busy]);
  // v0.10.2505 — bölümlü trace açıklamasının açık **Karar:** paragrafı (2-3 cümle) şeridin tamamıdır;
  // yoksa (arşiv, diğer türler) eski kural: Kök Neden / Olası Neden bölümünün ilk cümlesi.
  const section = useMemo(() => (busy || !wantVerdict ? null : verdictSection(text)), [busy, text, wantVerdict]);
  const verdict = useMemo(() => (busy || !wantVerdict ? null : section ? section.verdict : verdictLine(text)), [busy, text, wantVerdict, section]);
  // v0.10.2374 — Karar cümlesi ≥2 oklu bir çağrı zinciriyse adımlar alt alta.
  const verdictChain = useMemo(() => (verdict ? splitChain(verdict) : null), [verdict]);
  const logPart = traceLogEvidence(evidence?.logs);
  // v0.10.2505 — log yokluğu Kanıt satırında yazıyorsa gövdedeki aynı madde düşer (olgu bir kez).
  const logStateShown = !!logPart && evidence?.logs?.state !== 'rows';
  const hoisted = useMemo(() => {
    if (busy) return { quotes: [], rest: text };
    const h = hoistCodeQuotes(section ? section.rest : text);
    const rest = !section && verdict ? dropVerdictSentence(h.rest, verdict) : h.rest;
    return { quotes: h.quotes, rest: logStateShown ? dropLogStateBullet(rest) : rest };
  }, [busy, text, verdict, section, logStateShown]);
  const ev = evidence && (evidence.spans > 0 || evidence.traces > 0 || (evidence.oracle ?? 0) > 0 || logPart) ? evidence : null;
  const hint = ev ? evidenceHint(ev) : '';
  useCatalogs(); // katalog tembel yüklenince yeniden çizilir
  const tw = useTypewriter(hoisted.rest, revealAt != null && !busy ? { at: revealAt, from: 0 } : undefined);
  return (
    <>
      {verdict && (
        <div className="cx-verdict">
          <span className="cx-verdict-k">Karar</span>
          {verdictChain
            ? <>{verdictChain.label}{verdictChain.lead}<ChainFlow chain={verdictChain} render={verdictStep} /></>
            : <HlText text={verdict} />}
        </div>
      )}
      {!busy && ev && (
        <div className="cx-evidence">
          Kanıt: {[
            ev.spans > 0 ? `${ev.spans} span` : '',
            ev.traces > 0 ? `${ev.traces} trace` : '',
            (ev.oracle ?? 0) > 0 ? `${ev.oracle} Oracle satırı` : '',
            logPart,
          ].filter(Boolean).join(' · ')}
          {hint && <span className="field-hint"> · {hint}</span>}
        </div>
      )}
      {hoisted.quotes.map((q, i) => <CodeBlock key={`q${i}`} lang={q.lang} lines={q.lines} anatomy />)}
      {/* v0.10.1384 — açılırken akış kuralları (yarım satır/çit/tablo) + imleç; tıkla-bitir. */}
      <div className="ai-reveal" onClick={tw.revealing ? tw.finish : undefined}>
        <RenderedMarkdown text={tw.text} idLinks={links} anatomy rich streaming={busy || tw.revealing} />
        {tw.revealing && <span className="cm-ai-cursor" />}
      </div>
      {!busy && !tw.revealing && hasFixBlock(hoisted.rest) && <div className="field-hint" data-code-fixnote="">{tCosre('ai.tn.fixNote')}</div>}
    </>
  );
}
