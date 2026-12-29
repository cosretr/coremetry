import type { OpampIntent, OpampOnOff } from '@/lib/types';
import { currentLang, t, tf } from '@/lib/i18n';

// opampIntent — niyet belgesinin (S4) form karşılığı: SAF çeviri. Doğrulama
// sunucudadır (opamp.ParseIntent); burada yalnız satır metni ↔ liste çevrilir.

/** '' = alan yok (ajanın yerel değeri ya da önceki katman). */
export type ListMode = '' | 'none' | 'list';

export interface IntentForm {
  agent: '' | OpampOnOff;
  instrumentation: '' | 'auto' | 'off';
  interval: string;
  hostmetrics: '' | OpampOnOff;
  windowsperfcounters: '' | OpampOnOff;
  iis: '' | OpampOnOff;
  channelMode: ListMode;
  channels: string;
  excludeMode: ListMode;
  exclude: string;
  serviceNames: string;
}

export const EMPTY_INTENT_FORM: IntentForm = {
  agent: '', instrumentation: '', interval: '', hostmetrics: '', windowsperfcounters: '', iis: '',
  channelMode: '', channels: '', excludeMode: '', exclude: '', serviceNames: '',
};

const lines = (s: string) => s.split('\n').map(l => l.trim()).filter(Boolean);
const listMode = (l?: string[]): ListMode => (l === undefined ? '' : l.length === 0 ? 'none' : 'list');

export function formFromIntent(i: OpampIntent | null | undefined): IntentForm {
  if (!i) return EMPTY_INTENT_FORM;
  const r = i.receivers ?? {};
  return {
    agent: i.agent ?? '', instrumentation: i.instrumentation ?? '', interval: i.collectionInterval ?? '',
    hostmetrics: r.hostmetrics ?? '', windowsperfcounters: r.windowsperfcounters ?? '', iis: r.iis ?? '',
    channelMode: listMode(r.windowseventlog), channels: (r.windowseventlog ?? []).join('\n'),
    excludeMode: listMode(i.exclude), exclude: (i.exclude ?? []).join('\n'),
    serviceNames: Object.entries(i.serviceNames ?? {}).map(([k, v]) => `${k} = ${v}`).join('\n'),
  };
}

/** Form → niyet; `error` yalnız satır biçimi içindir. */
export function intentFromForm(f: IntentForm): { intent: OpampIntent; error: string } {
  const intent: OpampIntent = {};
  if (f.agent) intent.agent = f.agent;
  if (f.instrumentation) intent.instrumentation = f.instrumentation;
  if (f.interval.trim()) intent.collectionInterval = f.interval.trim();
  const r: NonNullable<OpampIntent['receivers']> = {};
  if (f.hostmetrics) r.hostmetrics = f.hostmetrics;
  if (f.windowsperfcounters) r.windowsperfcounters = f.windowsperfcounters;
  if (f.iis) r.iis = f.iis;
  if (f.channelMode) r.windowseventlog = f.channelMode === 'none' ? [] : lines(f.channels);
  if (Object.keys(r).length > 0) intent.receivers = r;
  if (f.excludeMode) intent.exclude = f.excludeMode === 'none' ? [] : lines(f.exclude);
  let error = '';
  if (f.channelMode === 'list' && r.windowseventlog?.length === 0) error = t('ui.g.enterAtLeastOneEvent', currentLang());
  if (f.excludeMode === 'list' && intent.exclude?.length === 0) error = t('ui.g.enterAtLeastOneExclusion', currentLang());
  const names: Record<string, string> = {};
  for (const l of lines(f.serviceNames)) {
    const at = l.lastIndexOf('=');
    const key = l.slice(0, at).trim(); const value = l.slice(at + 1).trim();
    if (at <= 0 || !key || !value) error = tf('ui.g.aServiceNameLineMust', currentLang(), { a: l });
    else if (key in names) error = tf('ui.g.theSameProcessIsEntered', currentLang(), { a: key });
    else names[key] = value;
  }
  if (Object.keys(names).length > 0) intent.serviceNames = names;
  return { intent, error };
}

export interface DiffLine { kind: 'same' | 'add' | 'del'; text: string }

/** Satır farkı (LCS). Gövdeler ≤ 64 KiB; pratikte onlarca satır. */
export function diffLines(before: string, after: string): DiffLine[] {
  const a = before === '' ? [] : before.replace(/\n$/, '').split('\n');
  const b = after === '' ? [] : after.replace(/\n$/, '').split('\n');
  // 1500 satırı aşan gövdede tablo büyür; tamamı değişmiş göster.
  if (a.length > 1500 || b.length > 1500) {
    return [...a.map(text => ({ kind: 'del' as const, text })), ...b.map(text => ({ kind: 'add' as const, text }))];
  }
  const w = b.length + 1;
  const len = new Uint16Array((a.length + 1) * w);
  for (let i = a.length - 1; i >= 0; i--) {
    for (let j = b.length - 1; j >= 0; j--) {
      len[i * w + j] = a[i] === b[j] ? len[(i + 1) * w + j + 1] + 1 : Math.max(len[(i + 1) * w + j], len[i * w + j + 1]);
    }
  }
  const out: DiffLine[] = [];
  let i = 0; let j = 0;
  while (i < a.length || j < b.length) {
    if (i < a.length && j < b.length && a[i] === b[j]) { out.push({ kind: 'same', text: a[i] }); i++; j++; }
    else if (i < a.length && (j >= b.length || len[(i + 1) * w + j] >= len[i * w + j + 1])) out.push({ kind: 'del', text: a[i++] });
    else out.push({ kind: 'add', text: b[j++] });
  }
  return out;
}
