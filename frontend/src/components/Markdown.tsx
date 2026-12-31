import { useState } from 'react';
import { appLinkKind } from '@/lib/safeAppPath';
import { DisclosureButton } from '@/components/ui/DisclosureButton';
import { splitHeader, hasGutter, gutterLines, resourceLabel, isStackTrace, foldStack } from '@/lib/codeQuote';
import { idLinkPattern, type IdLink, type IdLinkPattern } from '@/components/ai/inlineIdLinks';
import { normalizeMathEscapes } from './mathEscapes';
import { promoteSectionHeads } from './sectionHeads';
import { MdTable } from '@/components/ai/MdTable'; // v0.10.1357 — sohbetle ortak GFM tablosu
import { isRowLine, parseTableAt } from '@/components/ai/mdTableParse';
import { plainCell } from '@/components/ai/mdTableCell';
import { CopyButton } from './CopyButton';
import { HlText, ChainFlow } from '@/components/ai/HlText'; // v0.10.2374
import { splitChain } from '@/components/ai/callChain';
import { splitListLabel } from '@/components/ai/listLabel';
import { t, tf, useCatalogs, useLang, type Lang } from '@/lib/i18n';
// RenderedMarkdown — a deliberately small markdown renderer extracted
// from the old Notebook page (v0.7.0, when Notebook was replaced by
// Runbooks). Handles the subset operators actually use in incident
// notes / runbook descriptions + step instructions: # / ## / ###
// headings, **bold**, *italic*, `code`, [link](url), - bullets, and
// ``` fenced blocks. Unknown markdown passes through as-is so the
// operator isn't surprised by silently-stripped content.
//
// Kept intentionally dependency-free (no marked / remark) — the input
// is short and we never render untrusted HTML.
//
// ⚠ v0.10.12 — "operator-authored" VARSAYIMI DÜŞTÜ. Bu renderer artık
// LLM çıktısını da basıyor (CopilotExplain'in "Explain root cause"
// paneli) ve model operatör değil: küçük yerel modeller LaTeX kaçışı
// üretiyor. Operatör bildirdi — akış zinciri ekranda
// `svc-a $\rightarrow$ svc-b` diye görünüyordu, yani okunması gereken
// TEK satır (hata hangi servisten hangisine yayıldı) gürültüye
// gömülmüştü. `normalizeMathEscapes` girişte bir kez uygulanıyor;
// gerekçesi ve neden prompt'la çözülmediği o dosyada.
// v0.10.1345 — yardımcı artık kod-farkında (çit/satır içi kod dokunulmaz)
// ve sohbet balonuyla PAYLAŞILIYOR; `streaming` akan cevabın sonundaki
// yarım komutu gizler (CopilotExplain akarken ExplainBody `busy` geçer).
// v0.10.1357 — GFM tablosu: `| a | b |` + `|---|---|` artık gerçek tablo
// (v0.10.1346'nın açık bıraktığı boşluk — açıklama/kod incelemesi
// tablosu düz paragraf satırları olarak görünüyordu). Çözücü + çizim
// sohbetle ORTAK (ai/mdTableParse.ts + ai/MdTable.tsx): nowrap kısa hücre,
// uzun kimlikte <wbr>, sayı kolonu, `.table-wrap` kaydırma kabı, aynı
// `.cm-md-table` sınıfları. Sıra: matematik normalizasyonu ÖNCE (tüm
// metin), sonra çözüm; kod çiti içindeki tablo çizilMEZ (çit dalı önce
// gelir, çizgileri literal tüketir). Akış: ayraç satırı TAM gelene dek
// başlık düz metin; tablonun altındaki yarım gövde satırı gizlenir (bir
// sonraki delta'da satır olarak gelir — ham çubuklar yanıp sönmez).
// v0.10.2374 (operatör: trace açıklaması "hepsi düz siyah geliyor") — `rich`:
// CoSRE cevabının düz metninde sohbet balonuyla AYNI deterministik geçiş
// (ai/autoHighlight.ts çipleri, tırnaklı mesaj, süre; ≥2 oklu satır çağrı
// akışı; madde başı "Etiket:"). Yalnız ExplainBody açar: runbook / not gibi
// operatör metni ve diğer çağıranlar birebir eskisi gibi. Kod, çit, bağlantı
// ve kimlik linki içine girmez; akışta YARIM satır akışa bölünmez.
export function RenderedMarkdown({ text, idLinks, anatomy, streaming, rich }: {
  text: string;
  rich?: boolean;
  /** v0.10.1345 — metin hâlâ akıyor (normalizeMathEscapes kural 6) */
  streaming?: boolean;
  /** v0.10.165 — kod çitlerinde oluk/dosya başlığı/stack katlama (yalnız CoSRE kartı; runbook vb. operatör metni dokunulmaz) */
  anatomy?: boolean;
  // v0.10.35 — SUNUCUNUN linklenebilir saydığı kimlikler. Verilirse
  // metinde geçtikleri yerde satır içi link olurlar. Hangi kimliğin
  // linklenebilir olduğuna sunucu karar veriyor (anahtar-kelime kapısı,
  // şablon geçerliliği, ortam); burası yalnız DEKORASYON.
  idLinks?: IdLink[];
}) {
  const idPat = idLinkPattern(idLinks);
  const blocks: React.ReactNode[] = [];
  const norm = promoteSectionHeads(normalizeMathEscapes(text, { streaming }), streaming); // v0.10.1538
  const lines = norm.split('\n');
  // Akışta `\n` ile bitmeyen son satır YARIM (chatMarkdown.parseChatBlocks ile aynı tanım).
  const partial = streaming && !norm.endsWith('\n') ? lines.length - 1 : -1;
  const full = (k: number) => k < lines.length && k !== partial;
  // Sunucu kimliği geçen hücre düz yola düşmez: kimlik linki renderInline'da.
  const ids = idPat ? [...idPat.byId.keys()] : [];
  const cellPlain = (raw: string) => (ids.some(id => raw.includes(id)) ? null : plainCell(raw));
  // <span> sarması sohbetin MdInline çizimiyle aynı iskelet (th/td içeriği birebir).
  const cellInline = (c: string) => <span>{renderInline(c, idPat, rich)}</span>;
  let i = 0;
  let bulletBuf: string[] = [];
  let bulletLive = false; // son madde akışta hâlâ yazılıyor
  // rich: zincir satırı → etiket + akış; değilse madde başı etiketi ayrılır.
  const chainOf = (s: string, live: boolean) => (rich && !live ? splitChain(s) : null);
  const richLine = (s: string, live: boolean): React.ReactNode => {
    const chain = chainOf(s, live);
    if (chain) {
      return (
        <>
          {chain.label && <span className="cm-li-label">{renderInline(chain.label, idPat, rich)}</span>}
          {chain.lead}
          <ChainFlow chain={chain} render={step => renderInline(step, idPat, rich)} />
        </>
      );
    }
    const split = rich ? splitListLabel(s) : null;
    if (!split) return renderInline(s, idPat, rich);
    return <><span className="cm-li-label">{renderInline(split.label, idPat, rich)}</span>{renderInline(split.rest, idPat, rich)}</>;
  };
  const flushBullets = () => {
    if (bulletBuf.length === 0) return;
    const live = bulletLive;
    blocks.push(
      <ul key={blocks.length} style={{ paddingLeft: 20, margin: '6px 0' }}>
        {bulletBuf.map((b, k) => <li key={k}>{richLine(b, live && k === bulletBuf.length - 1)}</li>)}
      </ul>
    );
    bulletBuf = [];
    bulletLive = false;
  };
  while (i < lines.length) {
    const line = lines[i];
    if (line.trimStart().startsWith('```')) {
      // fenced code block — v0.10.154 (operatör: "kod bloğu gösterimi çok
      // kötü"): çit GİRİNTİLİ olabilir (model kod bloğunu bir madde işaretinin
      // altına 2-4 boşlukla yazıyor) — eskiden `startsWith` girintiyi kaçırıp
      // ```java ve kapanış çitini düz metin olarak basıyordu. Girinti yok
      // sayılır, ortak girinti soyulur; blok gerçek kod paneli gibi çizilir:
      // dil etiketi, modelin `>>>` ile işaretlediği hata satırı vurgulu.
      flushBullets();
      const lang = line.trimStart().slice(3).trim();
      i++;
      const code: string[] = [];
      while (i < lines.length && !lines[i].trimStart().startsWith('```')) {
        code.push(lines[i]);
        i++;
      }
      blocks.push(<CodeBlock key={blocks.length} lang={lang} lines={dedent(code)} anatomy={anatomy} />);
      i++; continue;
    }
    const tb = parseTableAt(lines, i, full);
    if (tb) {
      flushBullets();
      blocks.push(<MdTable key={blocks.length} block={tb.table} inline={cellInline} plain={cellPlain} />);
      i = tb.next;
      // Tablonun hemen altındaki YARIM gövde satırı tutulur (akış sürüyor).
      if (i === partial && isRowLine(lines[i])) i++;
      continue;
    }
    if (line.startsWith('### ')) {
      flushBullets();
      blocks.push(<h3 key={blocks.length} style={{ margin: '8px 0 4px' }}>{renderInline(line.slice(4), null, rich)}</h3>);
    } else if (line.startsWith('## ')) {
      flushBullets();
      blocks.push(<h2 key={blocks.length} style={{ margin: '10px 0 4px' }}>{renderInline(line.slice(3), null, rich)}</h2>);
    } else if (line.startsWith('# ')) {
      flushBullets();
      blocks.push(<h1 key={blocks.length} style={{ margin: '12px 0 6px', fontSize: 18 }}>{renderInline(line.slice(2), null, rich)}</h1>);
    } else if (line.match(/^[-*] /)) {
      bulletBuf.push(line.slice(2));
      bulletLive = i === partial;
    } else if (line.trim() === '') {
      flushBullets();
      blocks.push(<div key={blocks.length} style={{ height: 6 }} />);
    } else {
      flushBullets();
      const chain = chainOf(line, i === partial);
      blocks.push(chain
        ? <div key={blocks.length} className="cm-chain-p">{richLine(line, false)}</div>
        : <p key={blocks.length} style={{ margin: '4px 0' }}>{renderInline(line, idPat, rich)}</p>);
    }
    i++;
  }
  flushBullets();
  // Kök artık fragment DEĞİL: overflow-wrap kalıtsal ve tek kalıtım
  // noktası uzun nitelikli adların balonu yana itmesini bitiriyor
  // (v0.10.79, gerekçe globals.css .cm-md-wrap).
  return <div className="cm-md-wrap">{blocks}</div>;
}

// dedent — çitli bloğun ortak sol girintisini soyar (boş satırlar sayılmaz).
// SAF; mdCodeFence.test.tsx piner.
export function dedent(lines: string[]): string[] {
  let min = Infinity;
  for (const l of lines) {
    if (l.trim() === '') continue;
    const n = l.length - l.trimStart().length;
    if (n < min) min = n;
  }
  if (!isFinite(min) || min === 0) return lines;
  return lines.map(l => (l.trim() === '' ? '' : l.slice(min)));
}

// codeLineMark — modelin kaynak-kod alıntısında hata satırını `>>> 32|`
// ile işaretlemesi (v0.9.1254 prompt sözleşmesi). SAF: satır işaretliyse
// işareti soyulmuş metni ve vurgu bayrağını döner.
export function codeLineMark(l: string): { text: string; hl: boolean } {
  const m = l.match(/^(\s*)>>>\s?(.*)$/);
  return m ? { text: m[1] + m[2], hl: true } : { text: l, hl: false };
}

// CodeBlock — ChatBubble'ın kod paneliyle AYNI sınıf ailesi (cm-md-code:
// dil şeridi + kopyala + pre); temel görünüm iki renderer'da aynı.
//
// v0.10.165 (etüt «cevap paneli» A, dilim 1): `anatomy` ile AÇILAN üç
// istemci-tarafı çözümleme (varsayılan kapalı — runbook/shift/logs gibi
// operatörün KENDİ yazdığı metinde stack katlamak içerik gizlemek olurdu;
// ChatBubble'ın özel CodeBlock'u da bunları çizmez, sohbet ↔ kart farkı
// bilinçli) —
//   - OLUK: sunucunun `246|` önekleri (code.go) gerçek satır numarası
//     sütununa; yalnız TÜM satırlar önekliyse (küçük model bozarsa düz kalır,
//     numara UYDURULMAZ). `>>>` → .hl (v0.10.154 ile aynı).
//   - DOSYA BAŞLIĞI: ilk satır `// yol:a-b` gövdeden şeride; .xml/.sql →
//     «kaynak penceresi» etiketi (uzantı sezgisi; DTO alanı dilim 2).
//   - STACK KATLAMA: ≥6 kareli çit ilk N kareyi gösterir (N en derin
//     uygulama karesini kapsar), kalanı DisclosureButton ile açılır.
//   - `ui`: blok model cevabı değil, sayfanın kendi parçasıysa (Kod yeri)
//     sayfanın dili ve işaretli satırın ekran okuyucu adı.
export function CodeBlock({ lang, lines, anatomy, ui }: { lang: string; lines: string[]; anatomy?: boolean; ui?: { lang: Lang; markLabel: string } }) {
  const [open, setOpen] = useState(false);
  const split = anatomy ? splitHeader(lines) : { ref: null, headerText: null, body: lines };
  const { ref, headerText, body } = split;
  const gutter = anatomy ? hasGutter(body) : false;
  const stack = anatomy && !gutter && isStackTrace(body);
  const fold = stack ? foldStack(body) : null;
  const shown = fold && !open ? fold.head : body;
  const rows = gutter ? gutterLines(shown) : shown.map(l => { const m = codeLineMark(l); return { no: null as number | null, text: m.text, hl: m.hl }; });
  // Kopya = yapıştırılabilir kod: numara öneki YOK (fare seçimiyle aynı
  // sonuç; .cm-md-code-no user-select:none), dosya başlığı yorum olarak
  // başta kalır ki referans kaybolmasın (inceleme #7).
  // CoSRE cevabı (anatomy) arayüz dilinden bağımsız Türkçedir; TR kataloğu
  // geç gelirse useCatalogs yeniden çizer.
  const pageLang = useLang();
  useCatalogs();
  const uiLang = ui?.lang ?? (anatomy ? 'tr' : pageLang);
  const plain = ((ref ? [`// ${ref.path}:${ref.from}-${ref.to}`] : headerText ? [`// ${headerText}`] : []) as string[])
    .concat(gutter ? gutterLines(body).map(g => g.text) : body.map(l => codeLineMark(l).text)).join('\n');
  const res = resourceLabel(ref?.path, uiLang);
  return (
    <div className="cm-md-code">
      <div className="cm-md-code-h">
        <span className="cm-md-code-lang">{lang || (stack ? 'stacktrace' : t('chatB.code.lang', uiLang))}</span>
        {ref && (
          <span className="cm-md-code-file" title={`${tf('ui.g.lines', uiLang, { p: ref.path, a: ref.from, b: ref.to })}${res ? ` · ${res}` : ''}`}>
            {ref.path}:{ref.from}-{ref.to}{res ? <span className="cm-md-code-res"> · {res}</span> : null}
          </span>
        )}
        {!ref && headerText && <span className="cm-md-code-file" title={headerText}>{headerText}</span>}
        <CopyButton value={plain} title={t('chatB.code.copyTitle', uiLang)} />
      </div>
      <pre><code>
        {rows.map((m, k) => (
          <span key={k} className={m.hl ? 'cm-md-code-line hl' : 'cm-md-code-line'}>
            {gutter && <span className="cm-md-code-no" aria-hidden="true">{m.no ?? ''}</span>}
            {m.hl && <span className="sr-only">{ui?.markLabel ?? t('ui.t.errorLine', uiLang)} </span>}
            {m.text}{'\n'}
          </span>
        ))}
      </code></pre>
      {fold && fold.rest.length > 0 && (
        <div className="cm-md-code-fold">
          <DisclosureButton anatomy="row" expanded={open} onClick={() => setOpen(v => !v)}>
            {open ? t('entityD.less', uiLang) : tf('ui.g.moreFrames', uiLang, { a: fold.rest.length })}
          </DisclosureButton>
        </div>
      )}
    </div>
  );
}

// stripMarkdown — işaretleri ATAR, düz metin döndürür (v0.9.696).
//
// Operatör-bildirimi: "Burada neden açıklama da hata tipi falan bold
// yazmıyor" — exception detayında modelin `* **Hata Tipi:** …` çıktısı
// yıldızlarıyla görünüyordu.
//
// v0.9.641 aynı sınıfı CopilotExplain için düzeltmişti ama AI metni BEŞ
// yerde basılıyor ve o kapı yalnız BİRİNİ kapsıyordu.
//
// NEDEN İKİ ARAÇ GEREKİYOR: yüzeylerin yarısı KIRPILMIŞ tek satırlık
// kart önizlemesi (WebkitLineClamp) ve `title=` ipucu. RenderedMarkdown
// oralarda YANLIŞ: <p>/<ul> blokları üretiyor, satır kırpması bozuluyor;
// `title` ise bir HTML özniteliği, içine React düğümü koyulamıyor —
// oraya markdown'ı ancak DÜZLEŞTİREREK sokabilirsin. Yani "her yerde
// RenderedMarkdown kullan" kuralı kartlarda düzeni bozardı.
//
// Bilinmeyen işaretler OLDUĞU GİBİ kalıyor — RenderedMarkdown'ın
// "sessizce içerik yutma" ilkesiyle aynı.
export function stripMarkdown(s: string): string {
  // v0.10.1345 — kart önizlemesi de model metni: `$\rightarrow$` → `→`.
  return normalizeMathEscapes(s)
    // ``` çitleri: yalnız çit satırı gider, kod durur.
    .replace(/^\s*```.*$/gm, '')
    // Başlıklar ve madde imleri satır BAŞINDA.
    .replace(/^\s{0,3}#{1,6}\s+/gm, '')
    .replace(/^\s{0,3}[-*]\s+/gm, '')
    // [etiket](url) → etiket. URL düz metinde gürültü.
    .replace(/\[([^\]]+)\]\(([^)]+)\)/g, '$1')
    // **kalın** / *eğik* / `kod` → içerik. Kapanışsız işaret DURUR:
    // eşleşme çifti şart, yoksa satırın kalanını yutardı.
    .replace(/\*\*([^*]+)\*\*/g, '$1')
    .replace(/\*([^*]+)\*/g, '$1')
    .replace(/`([^`]+)`/g, '$1')
    // Kırpılmış tek satırda satır sonu görsel boşluk demek.
    .replace(/\s*\n+\s*/g, ' ')
    .trim();
}

// Inline markdown — bold, italic, inline code, links. Walks the
// string once, emitting React fragments. The regex is anchored to
// each delimiter so unmatched ones (** without closing **) pass
// through unchanged rather than swallowing the rest of the line.
// v0.10.2374 — `rich`: desenlere uymayan DÜZ koşular ve kalın/italik içi
// HlText'ten geçer (çip, tırnaklı mesaj, süre); `kod`, bağlantı ve kimlik
// linki dokunulmaz. rich yokken çıktı birebir eskisi.
function renderInline(s: string, idPat?: IdLinkPattern | null, rich?: boolean): React.ReactNode[] {
  const out: React.ReactNode[] = [];
  let rest = s;
  let key = 0;
  let buf = '';
  const flush = () => {
    if (buf) out.push(<HlText key={key++} text={buf} />);
    buf = '';
  };
  const hl = (t: string): React.ReactNode => (rich ? <HlText text={t} /> : t);
  // Order matters: link regex before bold/italic so [**bold**](url)
  // doesn't get consumed by the bold pass first.
  const patterns: { re: RegExp; render: (m: RegExpMatchArray) => React.ReactNode }[] = [
    // v0.10.35 — KİMLİK SATIR İÇİ LİNKİ, markdown desenlerinden ÖNCE:
    // kimlikler nokta/tire içerebiliyor ve italik/bold geçişleri onları
    // ortadan bölerdi. href sunucudan geliyor (aynı köprü, çipin
    // kullandığının aynısı) — burada yeni link mantığı YOK.
    ...(idPat ? [{
      re: idPat.re,
      render: (m: RegExpMatchArray): React.ReactNode => {
        const l = idPat.byId.get(m[1]);
        if (!l) return <span key={key++}>{m[1]}</span>;
        return (
          <a key={key++} href={l.href} target="_blank" rel="noopener noreferrer"
             title={l.label}
             style={{ color: 'var(--accent2)', fontFamily: 'var(--font-mono)' }}>
            {m[1]}
          </a>
        );
      },
    }] : []),
    { re: /^\[([^\]]+)\]\(([^)]+)\)/,
      render: m => {
        // Scheme allowlist — this markdown is operator-authored and rendered to
        // OTHER users (viewers read editor-authored runbooks), so a
        // `javascript:` href would be a stored-XSS vector. Allow only
        // http(s)/mailto/relative/anchor; otherwise drop to plain text.
        // v0.10.1315 — iç yol/dış URL kararı appLinkKind'de (tek kapı): eski
        // `^\/` öneki "/\evil.com" ve "//evil.com"u da geçiriyordu.
        const href = m[2].trim();
        const safe = appLinkKind(href) !== null || /^(mailto:|#)/i.test(href);
        return safe
          ? <a key={key++} href={href} target="_blank" rel="noopener noreferrer"
               style={{ color: 'var(--accent2)' }}>{m[1]}</a>
          : <span key={key++}>{m[1]}</span>;
      } },
    { re: /^\*\*([^*]+)\*\*/,
      render: m => <b key={key++}>{hl(m[1])}</b> },
    { re: /^\*([^*]+)\*/,
      render: m => <i key={key++}>{hl(m[1])}</i> },
    { re: /^`([^`]+)`/,
      render: m => <code key={key++} style={{
        background: 'var(--bg)', padding: '0 4px', borderRadius: 3,
      }}>{m[1]}</code> },
  ];
  while (rest.length > 0) {
    let matched = false;
    for (const p of patterns) {
      const m = rest.match(p.re);
      if (m) {
        flush();
        out.push(p.render(m));
        rest = rest.slice(m[0].length);
        matched = true;
        break;
      }
    }
    if (!matched) {
      if (rich) buf += rest[0]; else out.push(rest[0]);
      rest = rest.slice(1);
    }
  }
  flush();
  return out;
}
