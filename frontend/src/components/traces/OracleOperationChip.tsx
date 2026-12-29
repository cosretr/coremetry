import { useMemo } from 'react';
import { IdentityChip } from '@/components/ui/IdentityChip'; // v0.10.1514
import { useOracleFunctionCodes } from '@/lib/queries';
import type { LogRow, SpanRow, TimeRange, TraceHeaderCodes } from '@/lib/types';
import { functionCodeTracesHref } from '@/lib/pivotHref';
import { useBusinessCodeLabel } from '@/components/coremetry/BusinessCode'; // v0.10.2514 — iş kodları sözlüğü
import {
  exactTraceOperation, pickTraceOperation, oracleOperationTitle,
  exactOperationTitle, dictionaryOperationHint,
} from '@/lib/oracleFunctionOps';
import { t, tf, useLang } from '@/lib/i18n';

// OracleOperationChip — v0.10.1003 (kuyruk: "operasyon adını trace sayfasında
// göster"). Trace özet şeridinde bu trace'in Oracle operasyon adı. Tıklayınca
// aynı fonksiyon kodunun diğer trace'leri.
//
// v0.10.1329 (operatör-bildirimli) — KESİN kaynak önce (pickTraceOperation):
// (a) bu trace'in kendi Oracle hata satırları, (b) span'in operasyon
// attribute'u, (c) ancak ikisi de yoksa fonksiyon kodu sözlüğü — ve o zaman
// etiket bunun bir tahmin olduğunu söyler ("fonksiyon kodundan, N aday").
// Eskiden yalnız (c) vardı ve bankanın genelinde en çok satırlı aday "bu
// trace'in operasyonu" gibi görünüyordu (TRX trace'inde INQ adı, "+15").
//
// `oracleRows` undefined = trace'in Oracle satırları HÂLÂ yükleniyor: çip
// bekler — önce sözlük tahmini çizip sonra kesin ada atlamak, yanlış adı bir
// an göstermek demek. İstek disiplini: sözlük (kod → ad) TEK paylaşılan istek,
// 5 dk taze, YALNIZ trace bir fonksiyon kodu taşıyor VE kesin kaynak yoksa.
//
// v0.10.2525 — fonksiyon kodları sunucudan (headerCodes.functionCodes; kod
// biçimi kuralı Go traceBizCode, trace açıklamasıyla tek tanım).
const NO_CODES: TraceHeaderCodes['functionCodes'] = [];

export function OracleOperationChip({ spans, headerCodes, pageRange, oracleRows }: {
  spans: SpanRow[];
  headerCodes: TraceHeaderCodes | undefined;
  pageRange: TimeRange;
  oracleRows: LogRow[] | undefined;
}) {
  const lang = useLang();
  const codes = headerCodes?.functionCodes ?? NO_CODES;
  const exact = useMemo(
    () => (oracleRows === undefined ? undefined : exactTraceOperation(oracleRows, spans)),
    [oracleRows, spans]);
  const q = useOracleFunctionCodes(codes.length > 0 && exact === null);
  const pick = useMemo(
    () => (oracleRows === undefined ? null : pickTraceOperation(oracleRows, spans, codes, q.data)),
    [oracleRows, spans, codes, q.data]);
  if (!pick) return null;

  // v0.10.1514 (trace başlığı A) — her aday/kaynak TEK kimlik çipi (ui/IdentityChip):
  // OPERASYON etiketi · ad (bağlantı) · ipucu · kopyala. Uzun "Operasyon (fonksiyon
  // kodundan, N aday):" etiketi amber ipucu hücresine indi ("tahmin · N aday");
  // kaynak metni (kesin/tahmin, adaylar) kökün ve bağlantının ipucunda aynen kalır.
  if (pick.source === 'dictionary') {
    return (
      <>
        {pick.candidates.map(o => {
          const title = oracleOperationTitle(o, lang);
          return (
            <IdentityChip key={o.code} label={t('ui.g.operation2', lang)} value={o.operation} title={title} data-op-source="dictionary"
              to={functionCodeTracesHref({ window: pageRange, attrKey: o.key, codes: [o.code] })}
              valueLabel={`${o.operation} — ${title}`}
              hint={dictionaryOperationHint(o, lang)} hintTone="warn" hintTitle={title}
              copyTitle={t('ui.t.copyOperationName', lang)} />
          );
        })}
      </>
    );
  }

  // Kesin kaynak: tek çip. Link hedefi değişmedi — trace'in (ilk) fonksiyon
  // kodunun diğer trace'leri; trace kod taşımıyorsa ad düz metin. "+N" = bu
  // trace'teki diğer operasyonlar (nötr ipucu hücresi; adlar kök ipucunda).
  // v0.10.1418 (operatör: "Operasyon adı kopyalanabilir olsun") — kopyala hücresi.
  const title = exactOperationTitle(pick, lang);
  const fc = codes[0];
  return (
    <IdentityChip label={t('ui.g.operation2', lang)} value={pick.main} data-op-source={pick.source}
      title={fc ? `${title}${t('ui.g.clickOtherTracesWithThis', lang)}` : title}
      to={fc ? functionCodeTracesHref({ window: pageRange, attrKey: fc.key, codes: [fc.code] }) : undefined}
      valueLabel={fc ? `${pick.main} — ${title}` : undefined}
      srNote={fc ? undefined : title}
      hint={pick.others.length > 0 ? `+${pick.others.length}` : undefined}
      hintTitle={pick.others.length > 0 ? tf('ui.g.otherOperationsInThisTrace2', lang, { a: pick.others.join(', ') }) : undefined}
      copyTitle={t('ui.t.copyOperationName', lang)} />
  );
}

// TraceEntryCodes — v0.10.1497 (operatör: "function code / channel code
// bilgilerini yukarıda operasyonun yanında yazabiliriz"). Kök → giriş →
// herhangi span'deki İLK fonksiyon ve kanal kodu. Fonksiyon kodu tıklanınca
// aynı kodun diğer trace'leri (operasyon çipiyle aynı hedef); ikisi de
// kopyalanabilir. v0.10.1514 — ikisi de kimlik çipi (CHANNEL artık düz metin
// değil); etiket FUNCTION / CHANNEL, span'deki anahtar yazımı (uydurma ad yok)
// çipin ipucunda: "FUNCTION_CODE: SXQ0112".
//
// v0.10.2514 — iş kodları sözlüğü: kodun adı sözlükte varsa çipin nötr ipucu
// hücresinde ("FN1024 · Sipariş Oluşturma" görünümü); kod hemen çizilir, ad
// gelince eklenir, yoksa çip bugünkü gibi.
//
// v0.10.2525 — kodlar sunucuda seçilir (headerCodes; Go trace_header_codes.go,
// traceBizCode): önyüzde ikinci kural tanımı yok, aynı sıra (kök → giriş → kalan).
export function TraceEntryCodes({ headerCodes, pageRange }: { headerCodes: TraceHeaderCodes | undefined; pageRange: TimeRange }) {
  const lang = useLang();
  const fc = headerCodes?.function;
  const cc = headerCodes?.channel;
  const fcName = useBusinessCodeLabel('function', fc?.code);
  const ccName = useBusinessCodeLabel('channel', cc?.code);
  if (!fc && !cc) return null;
  return (
    <>
      {fc && (
        <IdentityChip label="FUNCTION" value={fc.code} data-trace-codes="function" title={`${fc.key}: ${fc.code}`}
          to={functionCodeTracesHref({ window: pageRange, attrKey: fc.key, codes: [fc.code] })}
          valueTitle={t('ui.t.otherTracesWithFunction', lang)}
          hint={fcName} hintTitle={fcName ? tf('ui.g.businessCodeDictionary', lang, { a: fc.code, b: fcName }) : undefined}
          copyTitle={t('ui.g.copyFunctionCode', lang)} />
      )}
      {cc && (
        <IdentityChip label="CHANNEL" value={cc.code} data-trace-codes="channel" title={`${cc.key}: ${cc.code}`}
          hint={ccName} hintTitle={ccName ? tf('ui.g.businessCodeDictionary', lang, { a: cc.code, b: ccName }) : undefined}
          copyTitle={t('ui.g.copyChannelCode', lang)} />
      )}
    </>
  );
}
