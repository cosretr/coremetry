import { readErrorMessage } from '@/lib/readError';
import { apiErrorText } from '@/lib/apiErrorText';
import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useCatalogs, uiT, currentLang } from '@/lib/i18n';
import { Spinner } from '@/components/Spinner';
import { CheckboxField, TextareaField } from '@/components/coremetry/Field';
import { Button } from '@/components/shadcn/button';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { useAuthRole } from '@/components/AuthProvider';
import { api } from '@/lib/api';
import type { CosreConversationSettings } from '@/lib/types';
import { CosreLoopFirstControl } from './CosreLoopFirstControl';
import { CosreLoopPromptControl } from './CosreLoopPromptControl';
import { CosreSkillModeControl } from './CosreSkillModeControl';
import { CosreToolExamplesControl } from './CosreToolExamplesControl';
import { CosreToolTransportControl } from './CosreToolTransportControl';

// v0.10.2324 (docs/cosre/conversation-audit.md §7 karar 5) — CoSRE konuşma
// kalitesi anahtarları: Settings › CoSRE'de CosreBriefingLine'ın altında
// (operatör ekranı, yalnız Türkçe). Blob `cosre_conversation` üç alan taşır:
// `state` (A), v0.10.2327'den beri `verification` off | shadow (E1; v0.10.2339'dan
// beri enforce da — üç seçenekli denetim; v0.10.2439'tan beri varsayılan zorla) ve
// v0.10.2331'den beri `style` (B) bağlı. state ve verification varsayılanı
// açık, style varsayılanı kapalı (sunucu varsayılanı); kapatmak geri alma
// anahtarıdır. Audit sunucuda (`settings.cosre_conversation.update`).
const KEY = ['ai', 'cosre-conversation'] as const;

export const CONVERSATION_STATE_HINT =
  'Açıkken CoSRE v2 her turda önceki turun servisini, zaman penceresini ve ortamını hatırlar, '
  + '"dün", "bu sabah", "geçen hafta" gibi ifadeleri pencereye çevirir ve önerdiği sonraki adımı '
  + '"bak" / "evet" ile yürütür. Kapalıyken v2 bu özellikten önceki gibi davranır.';

export const CONVERSATION_VERIFY_HINT =
  'CoSRE v2 her cevaptaki sayıları, saatleri ve servis adlarını o turda okunan veriyle karşılaştırır. '
  + 'Gölge kip yalnız sayar; cevap değişmez, işaretlenmez (uyuşmayan tur kalite sinyali olarak kaydedilir). '
  + 'Kapalıyken hiçbir denetim koşmaz.';

// v0.10.2339 (audit §6.1 E2, karar 6–7) — üç kip; v0.10.2439'tan beri varsayılan zorla
// (operatör kararı 2026-11-21). "zorla"nın tek satırlık açıklaması.
export const CONVERSATION_ENFORCE_HINT =
  'Zorla (varsayılan): o turda okunan veride bulunmayan sayı, saat ya da adın ardına kısa “†” işareti konur, '
  + 'cevabın sonuna bu değerleri sayan tek dipnot satırı ve “Değerleri veriden yeniden kontrol et” önerisi eklenir; yerine değer uydurulmaz. '
  + 'Cümle doğrulanana dek taslakta görünmez; Derin kipte model önce bir kez yeniden yazar.';

type VerifyMode = CosreConversationSettings['verification'];
const VERIFY_OPTIONS: ReadonlyArray<{ value: VerifyMode; label: string }> = [
  { value: 'off', label: 'kapalı' },
  { value: 'shadow', label: 'gölge' },
  { value: 'enforce', label: 'zorla' },
];

type Change = { state: boolean } | { verification: VerifyMode };

// v0.10.2355 (docs/cosre/investigation-design.md S1, karar 25) — kanıt alanı:
// varsayılan kapalı. Bu sürümde yalnız kapsam kararını açar; sonraki sürümler
// (kanıt kartları, araştırma paketi) aynı seçimin arkasına gelir.
type EvidenceMode = NonNullable<CosreConversationSettings['evidence']>;
const EVIDENCE_OPTIONS: ReadonlyArray<{ value: EvidenceMode; label: string }> = [
  { value: 'off', label: 'kapalı' },
  { value: 'shadow', label: 'gölge' },
  { value: 'on', label: 'açık' },
];

export const CONVERSATION_EVIDENCE_HINT =
  'Kanıt: CoSRE v2 modelin kendi tahmin ettiği, kullanıcının kapsamında olmayan ve kullanıcının anmadığı bir servise '
  + 'gitmesini denetler. Gölge kip yalnız sayar (scope_would_refuse sinyali), cevap değişmez; açıkken o araç çağrısı '
  + 'koşmaz ve model kapsam dışı olduğunu söyler. Kullanıcının adını verdiği servis, ekrandaki servis ve konuşmanın '
  + 'servisi her zaman çalışır. Sonraki sürümlerde cevabın altındaki kanıt kartları ve hata araştırması da bu seçime bağlanır. '
  + 'Kapalıyken hiçbiri değerlendirilmez.';

// v0.10.2331 (audit §6.1 B) — üslup anahtarı: varsayılan KAPALI; operatör
// incelemeden kullanıcılar görmez. Sonraki dilimler (C, D, F1) aynı anahtarın arkasında.
// v0.10.2337 — C (örnekle üslup) da bu anahtarın arkasında. v0.10.2473 — F1 (ara cümle)
// kendi anahtarına ayrıldı (statusLine, varsayılan açık).
export const CONVERSATION_STYLE_HINT =
  'Açıkken CoSRE v2 iki şeyi birlikte açar: cevap uzunluğu soru türüne göre (durum sorusuna 1-2 cümle, hata avına 3-5 cümle) ve '
  + 'örnek diyaloglarla meslektaş üslubu (özet kutusu, tablo ve kalıp madde yerine tam cümleler; sayılar yine yalnız araçlardan). Raporlar (servis raporu, kaynak incelemesi, trace açıklaması, rota incelemesi) bugünkü gibi kalır. '
  + 'Kapalıyken cevaplar bugünkü gibidir. Değerlendirme koşusunda kullanıcılara dokunmadan açık / kapalı denenebilir.';

// v0.10.2480 (operatör-bildirimli) — trace açıklaması biçimi: anlatım |
// bölümlü (v0.10.2456 şablonu, geri dönüş). cosre_v2 kapısına bağlı değil.
// v0.10.2511 (operatör onaylı) — zincir: yeni varsayılan.
type TraceStyle = NonNullable<CosreConversationSettings['traceExplainStyle']>;
const TRACE_STYLE_OPTIONS: ReadonlyArray<{ value: TraceStyle; label: string }> = [
  { value: 'zincir', label: 'zincir' },
  { value: 'anlatim', label: 'anlatım' },
  { value: 'bolumlu', label: 'bölümlü' },
];

export const TRACE_STYLE_HINT =
  'Zincir (varsayılan): istek kimliği (operasyon, fonksiyon, kanal, hata kodu, sonuç), mavi kutuda iki paragraflık karar, '
  + 'çağrı zinciri ve belirleyici log satırları veriden çizilir; model kararı, log özetini ve sonraki adımı yazar; '
  + 'teknik ayrıntı kapalı bölümdedir. '
  + 'Anlatım: CoSRE trace açıklamasında tür etiketi, 4-5 cümlelik karar ve sonraki adımı yazar; '
  + 'akış, log ve kanıt satırlarını ekran sunucunun hesapladığı veriden gösterir (model beklenmeden). '
  + 'Bölümlü: v0.10.2456 şablonu (Özet, Kritik Yol, Hata Kaynağı, Olası Neden, Önerilen Sonraki Adım). '
  + 'Anlatım biçiminde düşünme varsayılan kapalıdır (Thinking mode per surface kartından açılabilir).';

// v0.10.2491 — sohbet akışı: inline (varsayılan) | block (bugünkü tek adım bloğu).
type FlowMode = NonNullable<CosreConversationSettings['flow']>;
const FLOW_OPTIONS: ReadonlyArray<{ value: FlowMode; label: string }> = [
  { value: 'inline', label: 'cevabın içinde' },
  { value: 'block', label: 'tek blok' },
];

// Yönetim ekranı (çevrilmez): başlık sabitte, M7 sayacına satır eklemez.
const FLOW_TITLE = 'Sohbet akışı (araç adımları)';

export const CONVERSATION_FLOW_HINT =
  'Cevabın içinde (varsayılan): CoSRE v2 her araç grubunun başına sunucunun yazdığı kısa bir cümle koyar, araçları '
  + 'katlı "N araç çalıştı" satırında gösterir (açılınca her aracın amacı ve sonucu); ilk satır ekran bağlamını söyler. '
  + 'Satırlar mesaja ve arşive girer, model çağrısı yapmaz. Tek blok: bugünkü görünüm (adımlar cevabın üstünde tek blokta, '
  + 'araç çalışırken geçici durum cümlesi).';

// v0.10.2493 (yakınsama audit'i C3–C8) — döngü anahtarları; kapalıyken modele giden istek
// v0.10.2493 ile bayt aynı. v0.10.2494 (operatör kararı 2026-11-29): externalToolApproval
// dışında hepsi varsayılan AÇIK, araç açıklaması v2; sunucu alanı yoksa ekran da varsayılanı
// gösterir. Yönetim ekranı (çevrilmez).
type ToolDescMode = NonNullable<CosreConversationSettings['toolDescriptions']>;
const TOOL_DESC_OPTIONS: ReadonlyArray<{ value: ToolDescMode; label: string }> = [
  { value: 'v1', label: 'v1' },
  { value: 'v2', label: 'v2' },
];
const TOOL_DESC_TITLE = 'Araç açıklamaları';
const MEASURE_NOTE = ' Açmadan önce iki modelle ölçün.';
const DEFAULT_ON_NOTE = ' Varsayılan açık; gerçek bir modelle henüz ölçülmedi.';
export const CONVERSATION_TOOL_DESC_HINT =
  'v2: her yerli aracın açıklamasına "ne zaman kullan / ne zaman kullanma" satırları eklenir (v1 = önceki açıklama). Varsayılan v2; gerçek bir modelle henüz ölçülmedi.';
type LoopSwitch = 'evidenceRules' | 'stuckHint' | 'storedResults' | 'parallelTools' | 'toolResultFence' | 'externalToolApproval' | 'errorSignalHint' | 'fastThinking' | 'followUps';
export const LOOP_SWITCHES: ReadonlyArray<{ field: LoopSwitch; label: string; hint: string }> = [
  { field: 'evidenceRules', label: 'Kanıt disiplini (CoSRE v2: istem eki)',
    hint: 'Döngü istemine kanıt kuralları eklenir: her iddia o turda okunan veriye dayanır.' + DEFAULT_ON_NOTE },
  { field: 'stuckHint', label: 'Tıkanma ipucu (CoSRE v2: araç döngüsü)',
    hint: 'Yakın kopya çağrıda ya da art arda boş sonuçta araç sonucuna, modele yön değiştirmesini söyleyen kısa bir not eklenir.' + DEFAULT_ON_NOTE },
  { field: 'storedResults', label: 'Kırpılan sonucu geri oku (read_stored_result)',
    hint: 'Kırpılan araç sonucunun tamamı turda saklanır; model devamını read_stored_result ile sayfa sayfa okuyabilir.' + DEFAULT_ON_NOTE },
  { field: 'parallelTools', label: 'Eşzamanlı salt-okur araçlar (aynı tur)',
    hint: 'Aynı turdaki salt-okur araç çağrılarından en çok dördü birlikte koşar; sonuçlar modele yine çağrı sırasıyla gider.' + DEFAULT_ON_NOTE },
  { field: 'toolResultFence', label: 'Araç sonucu güvenilmez veri çitinde', // v0.10.2494 — C7
    hint: 'Her araç sonucu etiketli veri çitine sarılır; model çit içindeki talimatı yok sayar, onunla araç çağırmaz.' + DEFAULT_ON_NOTE },
  { field: 'externalToolApproval', label: 'Dış MCP araçları onaya bağlı (salt-okur değilse)', // v0.10.2494 — C7
    hint: 'Salt-okur olmayan dış araç operatör onayı ister (readOnlyHint ya da aşağıdaki liste salt-okur sayılır). '
      + 'Açmak, araçlar listeye alınana dek izleyicilerin (viewer) dış araçları kullanmasını engelleyebilir.' + MEASURE_NOTE },
  { field: 'errorSignalHint', label: 'Önce hata mesajını oku ipucu (CoSRE v2: araç döngüsü)',
    hint: 'Bir araç sonucunda hata payı eşiği (errorSignalThreshold, varsayılan 0.10) aşan bir sinyal varken exception, trace ya da log henüz okunmadıysa modele hata oranının belirti olduğunu ve önce mesajı okumasını söyleyen kısa bir not eklenir.' + DEFAULT_ON_NOTE },
  // v0.10.2499 — basit turda kısa düşünme (operatör: "basit sorulara bile geç cevap dönüyor").
  { field: 'fastThinking', label: 'Basit soruda kısa düşünme (düşünme kapalı)',
    hint: 'Basit sınıflanan turda (Derin değil, araştırma sınıfı değil) model turları düşünme kapalı gönderilir; yalnız düşünme anahtarı olan profilde. Araştırma ve Derin turlar bugünkü gibi düşünür.' + DEFAULT_ON_NOTE },
  // v0.10.2501 — sonraki adım çipleri (operatör: "sohbet havasında alıcı bir konuşma").
  { field: 'followUps', label: 'Cevabın altında sonraki adım çipleri',
    hint: 'Döngü-önce cevabın altında en çok üç tıklanabilir takip sorusu çıkar (ör. servis sağlığından sonra: dünle kıyasla, hatalı trace\'leri göster, bağımlılıklara bak). '
      + 'Çipleri sunucu, çağrılan araçlardan ve konuşma durumundan kuralla üretir; ek model çağrısı yoktur. Tık, soruyu bir sonraki tur olarak gönderir.' + DEFAULT_ON_NOTE },
];
// v0.10.2494 — sunucu alanı göndermezse ekranın gösterdiği varsayılan (chstore.DefaultCosreConversation ile aynı).
// Tek istisna dış araç onayı (izleyici rolünü engelleyebilir; varsayılan kapalı).
const LOOP_SWITCH_DEFAULT_ON: ReadonlySet<LoopSwitch> = new Set(
  LOOP_SWITCHES.map(s => s.field).filter(f => f !== 'externalToolApproval'));

// v0.10.2535 (chat-improvement dilim 10) — off | on alanları; sunucu varsayılanı on (alan yok = on).
// Kısa etiket, açıklama ipucu balonunda. Yönetim ekranı (çevrilmez).
type OnOffField = 'argFill' | 'toolRetry' | 'deadlineSummary' | 'linkCheck' | 'codeOffer' | 'detailRoute' | 'loopFirstTraceFollowUp';
export const ON_OFF_SWITCHES: ReadonlyArray<{ field: OnOffField; label: string; tip: string }> = [
  { field: 'argFill', label: 'Argüman doldurma',
    tip: 'Model vermediyse ekrandaki ya da konuşmadaki pod sorgu araçlarına argüman olarak eklenir; sorudan çıkan süzgeçler isteme yalnız öneri olarak girer.' },
  { field: 'toolRetry', label: 'Araç hatasında tek tekrar',
    tip: 'Yeniden denenebilir hatayla dönen araç çağrısı aynı argümanlarla bir kez daha çalışır; ikinci tekrar reddedilir.' },
  { field: 'deadlineSummary', label: 'Süre dolunca kanıt özeti',
    tip: 'Tur süresi dolunca hata cümlesi yerine o ana dek okunan araç sonuçlarından model çağırmadan özet cevap gösterilir.' },
  { field: 'linkCheck', label: 'Link denetimi',
    tip: 'Cevaptaki uygulama içi linkler turun araç sonuçlarıyla denetlenir; doğrulanamayan link doğrulanmış eşiyle değişir ya da yalnız metni kalır.' },
  // v0.10.2540 — kod inceleme teklifi (api chat_code_offer.go).
  { field: 'codeOffer', label: 'Kod inceleme teklifi',
    tip: 'Hata ya da yavaşlık sorusunda tek servis çözülmüşse ve kod okunabiliyorsa cevabın altında «Kodu da inceleyeyim mi?» sorulur (konuşma başına bir kez). Evet, o konuşma için Kod hapıyla aynı onaydır; kod yalnız yerel modele gider.' },
  // v0.10.2582 — ayrıntı devri (api chat_detail_route.go; v0.10.2564'ten beri yalnız API'deydi).
  { field: 'detailRoute', label: 'Ayrıntı devri',
    tip: 'Soru hazır akışın karşılamadığı bir ayrıntı taşıyorsa (uyarı logları, ilk hata, 5xx, bu pod, geçen salı …) hazır akış cevaplamaz, tur araç döngüsüne iner. Yalnız CoSRE v2 turunda; model çağrısı eklemez.' },
  // v0.10.2600 — trace takibi döngü-önce (api chat_trace_followup_lf.go).
  { field: 'loopFirstTraceFollowUp', label: 'Trace takibi döngü-önce',
    tip: 'Trace açıkken sorulan takip sorusu hazır akışlara (servis / pod sağlığı) gitmez; döngü-önce turunda model trace bağlamını ve önceki açıklamayı görür, aracını kendisi seçer (explain_trace, trace logları). Kapalıyken eski takip yolu.' },
];

// v0.10.2473 — ara durum cümlesi: varsayılan AÇIK, üsluptan bağımsız.
export const CONVERSATION_STATUS_LINE_HINT =
  'Açıkken CoSRE v2 araç çalışırken cevabın yerinde kısa bir durum cümlesi gösterir ("Loglara bakıyorum…"). '
  + 'Cümle çağrılan araçtan sunucuda üretilir, model çağrısı yapmaz ve cevaba girmez. Kapalıyken yalnız adım kartı görünür.';

// v0.10.2353 (interaction-audit §6 I5) — etkileşim anahtarı: varsayılan KAPALI.
export const CONVERSATION_INTERACTION_HINT =
  'Açıkken CoSRE v2, araçla doğrulanmış bir cevabın altına onaylı aksiyon kartı ekler: problem sayfasında '
  + '(editör ve admin) "probleme not", diğer durumlarda "paylaşım bağlantısı". Kart alanları doldurulmuş gelir, '
  + 'düzenlenebilir; Onayla\'ya basmadan hiçbir şey yazılmaz. Model aksiyon öneremez, kartı yalnız sunucu kuralı ekler. '
  + 'Kapalıyken kart çıkmaz ve onay ucu kapalıdır.';

// v0.10.2338 (audit §6.1 D) — cevap dikişinin kalıp listesi: varsayılan liste
// sunucuda (evalrubric, tek kaynak); buradaki ifadeler onu GENİŞLETİR. Sunucu
// tavanları: en çok 40 ifade, her biri ≤80 bayt (chstore.NormalizeCosreBannedPhrases).
export const BANNED_PHRASES_MAX = 40;
export const BANNED_PHRASE_MAX_BYTES = 80;

export const BANNED_PHRASES_HINT =
  'Satır başına bir ifade. Üslup açıkken cevabın ilk cümlesi bu ifadelerle başlıyorsa ya da son cümlesi bunları içeriyorsa '
  + 'cümle silinir (sayı, saat ya da servis adı taşıyan cümle hiç silinmez). Varsayılan liste (selam, tabii, umarım yardımcı olmuştur …) '
  + 'her zaman uygulanır; buraya yazılanlar ona eklenir.';

/** Satırlar → kırpılmış, boşluğu tekleştirilmiş, büyük/küçük harfe bakmadan tekil liste (sunucu kuralının aynası). */
export function parseBannedPhrases(text: string): string[] {
  const out: string[] = [];
  const seen = new Set<string>();
  for (const line of text.split('\n')) {
    const p = line.trim().split(/\s+/).filter(Boolean).join(' ');
    const k = p.toLocaleLowerCase('tr');
    if (!p || seen.has(k)) continue;
    seen.add(k);
    out.push(p);
  }
  return out;
}

export function bannedPhrasesError(list: string[]): string | undefined {
  if (list.length > BANNED_PHRASES_MAX) return `En çok ${BANNED_PHRASES_MAX} ifade (${list.length} yazıldı).`;
  const enc = new TextEncoder();
  const long = list.find(p => enc.encode(p).length > BANNED_PHRASE_MAX_BYTES);
  return long ? `“${long.slice(0, 24)}…” ${BANNED_PHRASE_MAX_BYTES} bayttan uzun.` : undefined;
}

function BannedPhrasesEditor({ saved, canEdit }: { saved: string[]; canEdit: boolean }) {
  const qc = useQueryClient();
  const [draft, setDraft] = useState<string | null>(null); // null = düzenlenmedi (sunucu değeri)
  const text = draft ?? saved.join('\n');
  const list = parseBannedPhrases(text);
  const invalid = bannedPhrasesError(list);
  const m = useMutation({
    mutationFn: (p: string[]) => api.putCosreConversationBannedPhrases(p),
    onSuccess: (d: CosreConversationSettings) => { qc.setQueryData(KEY, d); setDraft(null); },
  });
  const saveErr = m.error instanceof Error && m.error.message ? `Kaydedilemedi: ${apiErrorText(m.error)}` : m.isError ? 'Kaydedilemedi' : undefined;
  return (
    <div className="flex w-full max-w-[520px] flex-col gap-1" data-testid="cosre-banned-phrases">
      <TextareaField
        label="Ek kalıp ifadeleri (üslup)"
        hint={BANNED_PHRASES_HINT}
        error={invalid ?? saveErr}
        rows={3}
        value={text}
        placeholder="Sorunuzu inceledim"
        disabled={!canEdit || m.isPending}
        onChange={e => setDraft(e.target.value)} />
      {canEdit && (
        <div className="flex items-center gap-2">
          <Button size="sm" variant="outline" disabled={draft === null || !!invalid || m.isPending} onClick={() => m.mutate(list)}>
            {uiT('ui.m.save')}
          </Button>
          <span className="field-hint">{list.length} / {BANNED_PHRASES_MAX}</span>
        </div>
      )}
    </div>
  );
}

// v0.10.2494 (C7) — salt-okur sayılan dış MCP araçları; sunucu tavanları: en çok 64 ad,
// her biri ≤128 bayt, "sunucu__araç" biçimi (chstore.NormalizeExternalReadOnlyTools).
export const EXTERNAL_RO_MAX = 64;
export const EXTERNAL_RO_MAX_BYTES = 128;
export const EXTERNAL_RO_HINT =
  'Satır başına bir dış araç adı (sunucu__araç). Dış araç onayı açıkken bu araçlar onaysız çalışır.';

/** Satırlar → kırpılmış, boşsuz, tekil liste (sunucu kuralının aynası). */
export function parseExternalReadOnlyTools(text: string): string[] {
  const out: string[] = [];
  for (const line of text.split('\n')) {
    const n = line.trim();
    if (n && !out.includes(n)) out.push(n);
  }
  return out;
}

export function externalReadOnlyToolsError(list: string[]): string | undefined {
  if (list.length > EXTERNAL_RO_MAX) return `En çok ${EXTERNAL_RO_MAX} araç (${list.length} yazıldı).`;
  const enc = new TextEncoder();
  const long = list.find(n => enc.encode(n).length > EXTERNAL_RO_MAX_BYTES);
  if (long) return `“${long.slice(0, 24)}…” ${EXTERNAL_RO_MAX_BYTES} bayttan uzun.`;
  const bad = list.find(n => /\s/.test(n) || n.indexOf('__') <= 0 || n.indexOf('__') + 2 >= n.length);
  return bad ? `“${bad.slice(0, 24)}” sunucu__araç biçiminde değil.` : undefined;
}

function ExternalReadOnlyEditor({ saved, canEdit }: { saved: string[]; canEdit: boolean }) {
  const qc = useQueryClient();
  const [draft, setDraft] = useState<string | null>(null); // null = düzenlenmedi (sunucu değeri)
  const text = draft ?? saved.join('\n');
  const list = parseExternalReadOnlyTools(text);
  const invalid = externalReadOnlyToolsError(list);
  const m = useMutation({
    mutationFn: (l: string[]) => api.putCosreConversationExternalReadOnlyTools(l),
    onSuccess: (d: CosreConversationSettings) => { qc.setQueryData(KEY, d); setDraft(null); },
  });
  const saveErr = m.error instanceof Error && m.error.message ? `Kaydedilemedi: ${apiErrorText(m.error)}` : m.isError ? 'Kaydedilemedi' : undefined;
  return (
    <div className="flex w-full max-w-[520px] flex-col gap-1" data-testid="cosre-external-readonly">
      <TextareaField
        label="Salt-okur dış araçlar"
        hint={EXTERNAL_RO_HINT}
        error={invalid ?? saveErr}
        rows={3}
        value={text}
        placeholder="tracker__search"
        disabled={!canEdit || m.isPending}
        onChange={e => setDraft(e.target.value)} />
      {canEdit && (
        <div className="flex items-center gap-2">
          <Button size="sm" variant="outline" disabled={draft === null || !!invalid || m.isPending} onClick={() => m.mutate(list)}>
            {uiT('ui.m.save')}
          </Button>
          <span className="field-hint">{list.length} / {EXTERNAL_RO_MAX}</span>
        </div>
      )}
    </div>
  );
}

export function CosreConversationLine() {
  useCatalogs(); // v0.10.2421 — sabit Türkçe CoSRE metni TR kataloğu gelince yeniden çizilsin
  const qc = useQueryClient();
  const role = useAuthRole(); // sağlayıcısız ağaç (Settings zaten admin kapılı) → düzenlenebilir
  const canEdit = role === undefined || role === 'admin';
  const q = useQuery({ queryKey: KEY, queryFn: () => api.cosreConversationSettings(), staleTime: 30_000 });
  const m = useMutation({
    mutationFn: (c: Change) => ('state' in c
      ? api.putCosreConversationState(c.state)
      : api.putCosreConversationVerification(c.verification)),
    onSuccess: (d: CosreConversationSettings) => qc.setQueryData(KEY, d),
  });
  const em = useMutation({ // v0.10.2355 — kanıt alanı
    mutationFn: (e: EvidenceMode) => api.putCosreConversationEvidence(e),
    onSuccess: (d: CosreConversationSettings) => qc.setQueryData(KEY, d),
  });
  const sm = useMutation({ // v0.10.2331 — üslup
    mutationFn: (style: boolean) => api.putCosreConversationStyle(style),
    onSuccess: (d: CosreConversationSettings) => qc.setQueryData(KEY, d),
  });
  const tm = useMutation({ // v0.10.2480 — trace açıklaması biçimi
    mutationFn: (v: TraceStyle) => api.putCosreConversationTraceStyle(v),
    onSuccess: (d: CosreConversationSettings) => qc.setQueryData(KEY, d),
  });
  const fm = useMutation({ // v0.10.2491 — sohbet akışı
    mutationFn: (v: FlowMode) => api.putCosreConversationFlow(v),
    onSuccess: (d: CosreConversationSettings) => qc.setQueryData(KEY, d),
  });
  const lm = useMutation({ // v0.10.2473 — ara durum cümlesi
    mutationFn: (on: boolean) => api.putCosreConversationStatusLine(on),
    onSuccess: (d: CosreConversationSettings) => qc.setQueryData(KEY, d),
  });
  const im = useMutation({ // v0.10.2353 — I5 onaylı aksiyon kartı
    mutationFn: (on: boolean) => api.putCosreConversationInteraction(on ? 'on' : 'off'),
    onSuccess: (d: CosreConversationSettings) => qc.setQueryData(KEY, d),
  });
  const dm = useMutation({ // v0.10.2493 — C3 araç açıklamaları
    mutationFn: (v: ToolDescMode) => api.putCosreConversationToolDescriptions(v),
    onSuccess: (d: CosreConversationSettings) => qc.setQueryData(KEY, d),
  });
  const wm = useMutation({ // v0.10.2493 — C4/C5/C6/C8 döngü anahtarları
    mutationFn: (c: { field: LoopSwitch; on: boolean }) => api.putCosreConversationSwitch(c.field, c.on),
    onSuccess: (d: CosreConversationSettings) => qc.setQueryData(KEY, d),
  });
  const om = useMutation({ // v0.10.2535 — off | on alanları
    mutationFn: (c: { field: OnOffField; on: boolean }) => api.putCosreConversationOnOff(c.field, c.on ? 'on' : 'off'),
    onSuccess: (d: CosreConversationSettings) => qc.setQueryData(KEY, d),
  });
  if (q.isPending) return <div className="mb-2"><Spinner label="Konuşma durumu ayarı okunuyor…" /></div>;
  if (q.isError) {
    return (
      <div className="mb-2" data-testid="cosre-conversation-line">
        <span className="field-hint" title={readErrorMessage(q.error, currentLang(), true, true)}>Konuşma durumu: ayar okunamadı</span>
      </div>
    );
  }
  const pending = m.isPending ? m.variables : undefined;
  const on = pending && 'state' in pending ? pending.state : q.data.state;
  const verify: VerifyMode = pending && 'verification' in pending ? pending.verification : q.data.verification;
  const styleOn = sm.isPending ? sm.variables === true : q.data.style;
  const statusLineOn = lm.isPending ? lm.variables === true : q.data.statusLine !== false;
  const interactionOn = im.isPending ? im.variables === true : q.data.interaction === 'on';
  const evidence: EvidenceMode = em.isPending && em.variables ? em.variables : (q.data.evidence ?? 'off');
  const traceStyle: TraceStyle = tm.isPending && tm.variables ? tm.variables : (q.data.traceExplainStyle ?? 'zincir');
  const flow: FlowMode = fm.isPending && fm.variables ? fm.variables : (q.data.flow ?? 'inline');
  const toolDesc: ToolDescMode = dm.isPending && dm.variables ? dm.variables : (q.data.toolDescriptions ?? 'v2');
  const switchOn = (f: LoopSwitch) => (wm.isPending && wm.variables?.field === f ? wm.variables.on : (q.data[f] ?? LOOP_SWITCH_DEFAULT_ON.has(f)) === true);
  const onOff = (f: OnOffField) => (om.isPending && om.variables?.field === f ? om.variables.on : (q.data[f] ?? 'on') === 'on');
  const saveErr = m.error ?? sm.error ?? im.error ?? em.error ?? lm.error ?? tm.error ?? fm.error ?? dm.error ?? wm.error ?? om.error;
  return (
    <div className="mb-2 flex flex-col gap-2" data-testid="cosre-conversation-line">
      <div className="flex flex-wrap items-center gap-3">
        <CheckboxField
          label="Konuşma durumu (CoSRE v2 devam soruları)"
          hint={CONVERSATION_STATE_HINT}
          checked={on}
          disabled={!canEdit || m.isPending}
          onCheckedChange={v => m.mutate({ state: v })} />
        <div className="flex flex-col gap-1" data-testid="cosre-verify-mode" title={CONVERSATION_VERIFY_HINT}>
          <span className="text-[length:var(--fs-sm)] leading-tight text-(--text2)">Cevap doğrulayıcısı</span>
          <SegmentedControl
            aria-label="Cevap doğrulayıcısı"
            size="sm"
            activation="manual"
            value={verify}
            options={VERIFY_OPTIONS.map(o => ({ ...o, disabled: !canEdit || m.isPending }))}
            onChange={v => { if (v !== verify) m.mutate({ verification: v }); }} />
          <span className="field-hint">{CONVERSATION_ENFORCE_HINT}</span>
        </div>
        <CheckboxField
          label="Üslup (CoSRE v2: ölçü, örnekle üslup)"
          hint={CONVERSATION_STYLE_HINT}
          checked={styleOn}
          disabled={!canEdit || sm.isPending}
          onCheckedChange={v => sm.mutate(v)} />
        <CheckboxField
          label="Etkileşim (CoSRE v2: onaylı aksiyon kartı)"
          hint={CONVERSATION_INTERACTION_HINT}
          checked={interactionOn}
          disabled={!canEdit || im.isPending}
          onCheckedChange={v => im.mutate(v)} />
        <CheckboxField
          label="Ara durum cümlesi (CoSRE v2: araç çalışırken)"
          hint={CONVERSATION_STATUS_LINE_HINT}
          checked={statusLineOn}
          disabled={!canEdit || lm.isPending}
          onCheckedChange={v => lm.mutate(v)} />
        <div className="flex flex-col gap-1" data-testid="cosre-evidence-mode" title={CONVERSATION_EVIDENCE_HINT}>
          <span className="text-[length:var(--fs-sm)] leading-tight text-(--text2)">Kanıt (kapsam kararı)</span>
          <SegmentedControl
            aria-label="Kanıt"
            size="sm"
            activation="manual"
            value={evidence}
            options={EVIDENCE_OPTIONS.map(o => ({ ...o, disabled: !canEdit || em.isPending }))}
            onChange={v => { if (v !== evidence) em.mutate(v); }} />
          <span className="field-hint">{CONVERSATION_EVIDENCE_HINT}</span>
        </div>
        <div className="flex flex-col gap-1" data-testid="cosre-trace-style" title={TRACE_STYLE_HINT}>
          <span className="text-[length:var(--fs-sm)] leading-tight text-(--text2)">Trace açıklaması</span>
          <SegmentedControl
            aria-label="Trace açıklaması"
            size="sm"
            activation="manual"
            value={traceStyle}
            options={TRACE_STYLE_OPTIONS.map(o => ({ ...o, disabled: !canEdit || tm.isPending }))}
            onChange={v => { if (v !== traceStyle) tm.mutate(v); }} />
          <span className="field-hint">{TRACE_STYLE_HINT}</span>
        </div>
        <div className="flex flex-col gap-1" data-testid="cosre-flow-mode" title={CONVERSATION_FLOW_HINT}>
          <span className="text-[length:var(--fs-sm)] leading-tight text-(--text2)">{FLOW_TITLE}</span>
          <SegmentedControl
            aria-label={FLOW_TITLE}
            size="sm"
            activation="manual"
            value={flow}
            options={FLOW_OPTIONS.map(o => ({ ...o, disabled: !canEdit || fm.isPending }))}
            onChange={v => { if (v !== flow) fm.mutate(v); }} />
          <span className="field-hint">{CONVERSATION_FLOW_HINT}</span>
        </div>
        <div className="flex flex-col gap-1" data-testid="cosre-tool-descriptions" title={CONVERSATION_TOOL_DESC_HINT}>
          <span className="text-[length:var(--fs-sm)] leading-tight text-(--text2)">{TOOL_DESC_TITLE}</span>
          <SegmentedControl
            aria-label={TOOL_DESC_TITLE}
            size="sm"
            activation="manual"
            value={toolDesc}
            options={TOOL_DESC_OPTIONS.map(o => ({ ...o, disabled: !canEdit || dm.isPending }))}
            onChange={v => { if (v !== toolDesc) dm.mutate(v); }} />
          <span className="field-hint">{CONVERSATION_TOOL_DESC_HINT}</span>
        </div>
        <CosreToolTransportControl canEdit={canEdit} />
        <CosreLoopFirstControl canEdit={canEdit} />
        <CosreLoopPromptControl canEdit={canEdit} />
        <CosreSkillModeControl canEdit={canEdit} />
        <CosreToolExamplesControl canEdit={canEdit} />
        {LOOP_SWITCHES.map(s => (
          <CheckboxField
            key={s.field}
            label={s.label}
            hint={s.hint}
            checked={switchOn(s.field)}
            disabled={!canEdit || wm.isPending}
            onCheckedChange={v => wm.mutate({ field: s.field, on: v })} />
        ))}
        {ON_OFF_SWITCHES.map(s => (
          <div key={s.field} className="flex items-center gap-1" data-testid={`cosre-onoff-${s.field}`}>
            <CheckboxField
              label={s.label}
              checked={onOff(s.field)}
              disabled={!canEdit || om.isPending}
              onCheckedChange={v => om.mutate({ field: s.field, on: v })} />
            <HelpTip text={s.tip} />
          </div>
        ))}
        {!canEdit && <span className="field-hint">Yalnız admin değiştirebilir.</span>}
        {(m.isPending || sm.isPending || im.isPending || em.isPending || lm.isPending || tm.isPending || fm.isPending || dm.isPending || wm.isPending || om.isPending) && <Spinner label="Kaydediliyor…" />}
        {(m.isError || sm.isError || im.isError || em.isError || lm.isError || tm.isError || fm.isError || dm.isError || wm.isError || om.isError) && (
          <span role="alert" className="text-[length:var(--fs-sm)] text-(--err)">
            Kaydedilemedi{saveErr instanceof Error && saveErr.message ? `: ${apiErrorText(saveErr)}` : ''}
          </span>
        )}
      </div>
      <BannedPhrasesEditor saved={q.data.bannedPhrases ?? []} canEdit={canEdit} />
      <ExternalReadOnlyEditor saved={q.data.externalReadOnlyTools ?? []} canEdit={canEdit} />
    </div>
  );
}
