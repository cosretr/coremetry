// coremetry/logs/LogQueryErrorLine — v0.10.1821 (Log Search Faz 1 dilim 1.5,
// mockup görünüm 1 "Sorgu sözdizimi (konum N): … Sonuna ) ekleyin.").
//
// Sorgu çubuğunun ALTINDA, akışta (yüzen değil) konumlu hata satırı:
//   · istemci denetimi (kqlLint) — Enter'da, istek atılmadan;
//   · sunucunun 400 {error, pos, detail, stage} gövdesi (v0.10.1818/1819):
//     stage=precheck → sorgu arka uca hiç gitmedi; backend → arka ucun reddi.
// pos verilmişse GÖNDERİLEN sorgu (süzgeç hapları dahil derlenmiş metin)
// mono satırda, altında ^ ile (pos = 0 tabanlı karakter). Teknik ayrıntı
// (detail / admin raw) kapalı <details> içinde. role="alert".
import type { LogQueryError } from '@/lib/types';
import { t, tf, useLang } from '@/lib/i18n';

export interface LogQueryErrorLineProps {
  /** İstemci denetimi mesajı (öncelikli: gönderilmemiş sorgu). */
  lint?: string | null;
  /** Sunucu reddi + o reddin ait olduğu GÖNDERİLEN sorgu metni. */
  error?: LogQueryError | null;
  query?: string;
}

export function LogQueryErrorLine({ lint, error, query }: LogQueryErrorLineProps) {
  const lang = useLang();
  if (!lint && !error) return null;
  const msg = lint || error!.error;
  const pos = !lint && error?.pos !== undefined && query !== undefined && error.pos <= query.length ? error.pos : undefined;
  const notRun = !!lint || error?.stage === 'precheck';
  const detail = !lint ? [error?.detail, error?.raw].filter(Boolean).join('\n') : '';
  return (
    <div role="alert" data-testid="log-query-error"
      className="mb-2 rounded-md border border-status-critical-border bg-status-critical-bg px-3 py-2 text-sm">
      <div>
        <b className="text-status-critical">{pos !== undefined ? tf('logs.x.syntaxPos', lang, { pos: pos + 1 }) : t('logs.x.syntax', lang)}</b>{' '}
        {msg}{notRun ? t('logs.x.notRun', lang) : ''}
      </div>
      {pos !== undefined && (
        <pre className="m-0 mt-1 overflow-x-auto font-mono text-xs leading-snug" aria-label={tf('logs.x.errPos', lang, { pos: pos + 1 })}>
          {query}{'\n'}{' '.repeat(pos)}<span className="text-status-critical">^</span>
        </pre>
      )}
      {detail && (
        <details className="mt-1 text-xs text-muted-foreground">
          <summary className="cursor-pointer">{t('logs.x.detail', lang)}</summary>
          <pre className="m-0 mt-1 font-mono break-all whitespace-pre-wrap">{detail}</pre>
        </details>
      )}
    </div>
  );
}
