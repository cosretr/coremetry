// AiToolCheck — v0.10.2504 (operatör: Ayarlar › CoSRE, profil başına "Araç
// çağrısını sına"). POST /api/settings/ai/profiles/{id}/tool-check sonucunu
// gösterir: üç sınama satırı + tek sınıflı karar ve talimat.
//
// Tablo türü: ≤10 sabit, sırasız satır (üç tur) → statik tablo (shadcn Table),
// DataTable değil. Yönetim ekranı: çevrilmez; metinler aşağıdaki sabitlerde.
// Yanıt anahtar ya da uç adresi taşımaz (sunucu temizler); burada da eklenmez.
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/shadcn/table';
import { StatusBadge } from '@/components/coremetry/StatusBadge';
import { bytes } from '@/lib/format/bytes';
import { duration } from '@/lib/format/duration';
import { count } from '@/lib/format/number';
import { NO_DATA } from '@/lib/format/lang';
import { useLang } from '@/lib/i18n';
import type { Status } from '@/lib/statusTone';
import type { AIToolCheckProbe, AIToolCheckResult, AIToolCheckVerdict } from '@/lib/types';

export const TOOL_CHECK_BUTTON = 'Araç çağrısını sına';
export const TOOL_CHECK_BUTTON_HINT = 'Bu profilin model ucuna sahte bir araçla üç deneme isteği gönderir (tek çağrı, iki çağrı, düşük bütçe) ve araç çağrısının nasıl döndüğünü gösterir.';
const TITLE = 'Araç çağrısı sınaması';
const FAILED = 'Sınama tamamlanamadı';
const SKIPPED = 'koşmadı (ilk deneme cevap alamadı)';
const COLS = ['Deneme', 'HTTP', 'Süre', 'finish_reason', 'Çağrı kaynağı', 'Argümanlar', 'Düşünme', 'Kullanım (istem / çıktı token)'] as const;
const PROBE_LABEL: Record<AIToolCheckProbe['id'], string> = {
  single: 'Tek araç çağrısı',
  parallel: 'Aynı turda iki çağrı',
  low_budget: 'Düşük max_tokens (kesilme)',
};
const SOURCE_LABEL: Record<AIToolCheckProbe['source'], string> = {
  struct: 'yapılandırılmış (tool_calls)',
  text: 'metne gömülü',
  none: 'çağrı yok',
};
const ARGS_OK = 'eksiksiz, geçerli JSON';
const ARGS_BAD = 'geçersiz ya da kesik';
const NO_RESPONSE = 'cevap yok';
const ERROR_LABEL: Record<NonNullable<AIToolCheckProbe['error']>, string> = {
  http: 'sunucu hatası',
  timeout: 'zaman aşımı',
  request: 'istek tamamlanamadı',
};
const VERDICT: Record<AIToolCheckVerdict, { label: string; status: Status }> = {
  works: { label: 'Çalışıyor', status: 'ok' },
  tools_rejected: { label: 'Sunucu araçları reddediyor', status: 'critical' },
  tools_dropped: { label: 'Araç tanımı modele ulaşmıyor', status: 'critical' },
  text_embedded: { label: 'Ayrıştırıcı kapalı (çağrı metne gömülü)', status: 'warn' },
  thinking_budget: { label: 'Düşünme bütçeyi yiyor', status: 'warn' },
  plain_text: { label: 'Model düz metinle cevaplıyor', status: 'critical' },
  bad_args: { label: 'Argümanlar geçerli JSON değil', status: 'critical' },
  error: { label: 'Uç cevap vermedi', status: 'critical' },
};

export type ToolCheckState = AIToolCheckResult | { profile: string; failed: string };

export function AiToolCheck({ label, result }: { label: string; result: ToolCheckState }) {
  const lang = useLang();
  if ('failed' in result) {
    return (
      <div className="field-hint is-err mt-2" role="status" data-tool-check={result.profile}>
        {FAILED}: {result.failed}
      </div>
    );
  }
  const v = VERDICT[result.verdict] ?? VERDICT.error;
  return (
    <section className="mt-3" data-tool-check={result.profile} data-verdict={result.verdict} aria-label={`${TITLE}: ${label}`}>
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-[length:var(--fs-sm)] font-semibold">{TITLE}</span>
        <span className="field-hint font-mono">{label}</span>
        <StatusBadge status={v.status}>{v.label}</StatusBadge>
      </div>
      <div className="field-hint mt-1" data-tool-check-instruction="">{result.instruction}</div>
      <div className="table-wrap mt-2">
        <Table>
          <TableHeader>
            <TableRow>{COLS.map(c => <TableHead key={c}>{c}</TableHead>)}</TableRow>
          </TableHeader>
          <TableBody>
            {result.probes.map(p => (
              <TableRow key={p.id} data-probe={p.id}>
                <TableCell>{PROBE_LABEL[p.id] ?? p.id}</TableCell>
                {p.skipped ? <TableCell colSpan={COLS.length - 1} className="text-(--text3)">{SKIPPED}</TableCell> : (
                  <>
                    <TableCell className="mono" title={p.detail}>
                      {p.status > 0 ? p.status : NO_RESPONSE}{p.error ? ` · ${ERROR_LABEL[p.error] ?? p.error}` : ''}
                    </TableCell>
                    <TableCell className="mono">{duration(p.ms, lang)}</TableCell>
                    <TableCell className="mono">{p.finishReason || NO_DATA}</TableCell>
                    <TableCell>{p.status === 200 ? `${SOURCE_LABEL[p.source] ?? p.source}${p.calls > 1 ? ` × ${count(p.calls, lang)}` : ''}` : NO_DATA}</TableCell>
                    <TableCell className={p.calls > 0 && !p.argsValid ? 'text-(--err)' : undefined}>{p.calls > 0 ? (p.argsValid ? ARGS_OK : ARGS_BAD) : NO_DATA}</TableCell>
                    <TableCell className="mono">{p.status === 200 ? bytes(p.reasoningLen, lang) : NO_DATA}</TableCell>
                    <TableCell className="mono">{p.status === 200 ? `${count(p.promptTokens, lang)} / ${count(p.completionTokens, lang)}` : NO_DATA}</TableCell>
                  </>
                )}
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
    </section>
  );
}
