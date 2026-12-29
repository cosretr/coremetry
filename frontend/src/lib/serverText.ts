// serverText — sunucunun anahtarlı metinleri (Go internal/api/server_text.go;
// docs/i18n/server-text-design.md). TR arayüz sunucu metnini AYNEN gösterir;
// EN arayüz `std.m.<k>` kataloğundan çizer, çizemezse sunucu metni + "(TR)".
// JSX içinde <MsgText>; düz metin isteyen yerlerde (title, tf argümanı) bu dosya.
import type { StdMsg } from './types';
import { currentLang, type Lang } from './i18n';
import { prioReasonTitle, stdMsgText } from './problemStandardView';

/**
 * Metin Türkçe mi? Türkçeye özgü harf YETMEZ: "q zorunlu", "katalogda yok",
 * "'TO' bekleniyordu" onları taşımaz. Bu yüzden sunucu cümlelerinde geçen ASCII
 * sözcükler de aranır. İngilizce metinde ya da tanımlayıcı içinde (nokta, tire,
 * alt çizgi komşuluğu) sayılmaz. Tablodaki her cümleyi tanıdığı
 * serverText.lang.test.tsx'te sınanır; yeni bir kaçakta sözcüğü buraya ekle.
 */
const TR_LETTER = /[çğışöüÇĞİŞÖÜ]/;
const TR_WORD = new RegExp('(?:^|[^\\w.\\-/])(?:' + [
  'beklen\\w+', 'bilin\\w+', 'desteklenm\\w+', 'zorunlu', 'gerekli', 'parametre\\w+', 'yok', 'geldi', 'olamaz', 'olabilir',
  'gelecekte', 'sorgu\\w*', 'katalogda', 'deposu', 'terim\\w*', 'alan', 'kimlik', 'karakter', 'kesildi', 'uzak', 'eksik', 'hata\\w*',
  'girin', 'silin', 'ekleyin', 'deneyin', 'doldu', 'yeniden', 'tekrar', 'sadece', 'seri(?:si)?', 'veri(?:si)?', 'kod', 'ailesinde',
  'ya da', 'ister', 'en (?:az|fazla)',
].join('|') + ')(?![\\w\\-/])', 'i');
export function looksTurkish(text: string): boolean {
  return TR_LETTER.test(text) || TR_WORD.test(text);
}

/** Düz metin; metin yoksa undefined (çağıranın `|| yedek` zinciri aynen çalışır). */
export function serverText(text: string | undefined | null, msg: StdMsg | undefined | null, lang: Lang = currentLang()): string | undefined {
  if (!text) return undefined;
  // Dış sistemden gelen İngilizce hata (ör. Argo CD) "(TR)" işareti almaz.
  if (!msg && !looksTurkish(text)) return text;
  return prioReasonTitle(text, msg, lang);
}

/** Dizi notlar: msgs[i] ↔ texts[i]. */
export function serverTexts(texts: string[] | undefined | null, msgs: (StdMsg | null)[] | undefined | null, lang: Lang = currentLang()): string[] {
  return (texts ?? []).map((x, i) => serverText(x, msgs?.[i], lang) ?? x);
}

/**
 * CoSRE (ve MCP) uçları: hata metni İngilizce arayüzde de Türkçe kalır. Sunucu
 * hata yazıcısı ortak olduğu için ayrım yoldan yapılır; adında CoSRE geçmeyen
 * üç uç (sohbetten pano, probleme not, problem kartı) yalnız CoSRE'nindir.
 */
const COSRE_PATH = new RegExp('^/api/(?:' + [
  '(?:ai|copilot|cosre|insight|mcp|rag|sre)',
  'settings/(?:ai|mcp-servers|sre)',
  'admin/cosre(?:-v2)?',
  'dashboards/from-chat',
  'problems/[^/?]+/(?:insight|notes)',
].join('|') + ')(?=[/?]|$)');
export function isCosrePath(path: string): boolean {
  return COSRE_PATH.test(path);
}

/** İstek hatasının gövdesi (`path` = API_BASE'siz yol): CoSRE'de Türkçe, başka uçta arayüz dilinde. */
export function requestErrorBody(path: string, body: string): string {
  return localizeErrorBody(body, isCosrePath(path) ? 'tr' : currentLang());
}

/**
 * Hata gövdesi: `errorMsg` / `detailMsg` anahtarları gövdeden çıkarılır (ham
 * gövdeyi basan yüzeyler onları göstermesin); EN'de metin anahtardan yazılır.
 * Anahtar yoksa gövde bayt bayt aynı döner.
 */
export function localizeErrorBody(body: string, lang: Lang = currentLang()): string {
  if (!body.includes('Msg"')) return body;
  let o: unknown;
  try { o = JSON.parse(body); } catch { return body; }
  if (typeof o !== 'object' || o === null || Array.isArray(o)) return body;
  const r = { ...(o as Record<string, unknown>) };
  let hit = false;
  for (const f of ['error', 'detail']) {
    const msg = r[`${f}Msg`] as StdMsg | undefined;
    if (typeof r[f] !== 'string' || typeof msg?.k !== 'string') continue;
    hit = true;
    delete r[`${f}Msg`];
    if (lang !== 'tr') r[f] = stdMsgText(msg, lang) ?? r[f];
  }
  return hit ? JSON.stringify(r) : body;
}
