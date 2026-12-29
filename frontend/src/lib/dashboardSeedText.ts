// dashboardSeedText — hazır panoların (Go internal/chstore/dashboard_presets.go)
// Türkçe metinleri İngilizce arayüzde İngilizce çizilir. Yalnız GÖRÜNÜM:
// kayıtlı pano değişmez, düzenleme kipi ve kaydetme kayıtlı metni kullanır.
// Koşul: pano + panel kimliği tabloda VE metin tohumla birebir aynı; kullanıcı
// metni düzenlediyse kendi metni kalır. Eşlik: dashboard_seed_text_test.go.
import seed from './dashboardSeedText.json';
import type { Dashboard, MarkdownPanelConfig, Panel } from './types';
import type { Lang } from './i18n';

const TABLE: Record<string, Record<string, { tr: string; en: string }>> = seed;

function seedText(boardId: string, field: string, text: string, lang: Lang): string {
  if (lang === 'tr') return text;
  const e = TABLE[boardId]?.[field];
  return e && e.tr === text ? e.en : text;
}

export function seedDescription(d: Pick<Dashboard, 'id' | 'description'>, lang: Lang): string {
  return seedText(d.id, 'description', d.description, lang);
}

/** Çizilecek paneller; çevrilecek bir şey yoksa AYNI dizi (referans korunur). */
export function seedPanels(boardId: string, panels: Panel[], lang: Lang): Panel[] {
  if (lang === 'tr' || !TABLE[boardId]) return panels;
  return panels.map(p => {
    if (p.type === 'markdown') {
      const cfg = p.config as MarkdownPanelConfig;
      const text = seedText(boardId, p.id, cfg?.text, lang);
      return text === cfg?.text ? p : { ...p, config: { ...cfg, text } };
    }
    const title = seedText(boardId, p.id, p.title, lang);
    return title === p.title ? p : { ...p, title };
  });
}
