// CodeFinding — "Kodu da incele" cevabının kod bölümü (operatör, 2026-12-17: "Kod
// incelemesinde kod bloğunu ve tavsiye edilen iyileştirmeyi de göstersin"). İki
// trace biçimi de (zincir, anlatım) bunu çizer: bulgu cümlesi + o satırların
// KAYNAK kodu (sunucu okuduğu pencereden ekler), ardından önerilen düzeltme +
// modelin yazdığı yeni kod. Öneri derlenmediği için altında açıkça yazar.
import type { ReactNode } from 'react';
import { CodeBlock } from '@/components/Markdown';
import type { CodeBlockText } from '@/lib/codeAnswer';
import { stripMarker } from '@/lib/codeQuote';

const HEAD = { fontWeight: 600, margin: '2px 0 0' } as const;
const SECTION = { fontSize: 'inherit', color: 'inherit' } as const;

export interface CodeFindingProps {
  code: string;
  codeBlock: CodeBlockText | null;
  fix: string;
  fixBlock: CodeBlockText | null;
  tr: (key: string) => string;
  renderText: (text: string) => ReactNode;
}

export function CodeFinding({ code, codeBlock, fix, fixBlock, tr, renderText }: CodeFindingProps) {
  if (!code && !codeBlock && !fix && !fixBlock) return null;
  return (
    <div className="cx-evidence" data-code-finding="" style={SECTION}>
      {(code || codeBlock) && (
        <>
          <div style={HEAD}>{tr('ai.tn.code')}</div>
          {code && <p className="cm-md-p" style={{ margin: '4px 0 0' }}>{renderText(code)}</p>}
          {codeBlock && <div data-code-source-block=""><CodeBlock lang={codeBlock.lang} lines={codeBlock.lines} anatomy /></div>}
        </>
      )}
      {(fix || fixBlock) && (
        <div data-code-fix="" style={{ marginTop: code || codeBlock ? 10 : 0 }}>
          <div style={HEAD}>{tr('ai.tn.fix')}</div>
          {fix && <p className="cm-md-p" style={{ margin: '4px 0 0' }}>{renderText(fix)}</p>}
          {fixBlock && (
            <>
              <CodeBlock lang={fixBlock.lang} lines={fixBlock.lines.map(l => stripMarker(l).text)} />
              <div className="field-hint">{tr('ai.tn.fixNote')}</div>
            </>
          )}
        </div>
      )}
    </div>
  );
}
