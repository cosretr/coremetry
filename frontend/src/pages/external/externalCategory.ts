import { t, type Lang } from '@/lib/i18n';

// Sunucunun kategori adları (internal/chstore/external_catalogue.go externalKind).
const CATEGORY_KEYS: Record<string, string> = {
  payments: 'outb.cat.payments',
  messaging: 'outb.cat.messaging',
  email: 'outb.cat.email',
  auth: 'outb.cat.auth',
  cdn: 'outb.cat.cdn',
  observability: 'outb.cat.observability',
  cloud: 'outb.cat.cloud',
  ai: 'outb.cat.ai',
  search: 'outb.cat.search',
  push: 'outb.cat.push',
  sms: 'outb.cat.sms',
};

/** Kategori rozetinin arayüz dilindeki adı; tanınmayan kategori olduğu gibi yazılır. */
export function externalCategoryLabel(category: string, lang: Lang): string {
  const key = CATEGORY_KEYS[category];
  return key ? t(key, lang) : category;
}
