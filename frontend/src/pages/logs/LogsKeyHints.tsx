import { t, useLang } from '@/lib/i18n';
// LogsKeyHints — v0.10.1857 (Log Search Faz 2 dilim 2.6; mockup görünüm 1
// tablo kartının alt satırı `.keys`). Klavye ipuçları tablonun ALTINDA, akışta
// (yüzen şerit değil — operatör kuralı). Saf sunum; bağlamalar Logs.tsx'te
// (useShortcuts, yalnız /logs bağlıyken). `?` yardım ekranı aynı kayıtlardan.
const HINTS: ReadonlyArray<[keys: string[], label: string]> = [
  [['/'], 'logs.x.kh.focus'],
  [['j', 'k'], 'logs.x.kh.rows'],
  [['Enter'], 'logs.x.kh.detail'],
  [['f'], 'logs.x.kh.filter'],
  [['e'], 'logs.x.kh.exclude'],
  [['t'], 'logs.x.kh.trace'],
];

export function LogsKeyHints() {
  const lang = useLang();
  return (
    <div className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-[length:var(--fs-xs)] text-(--text3)"
      aria-label={t('logs.x.shortcuts', lang)} data-testid="logs-key-hints">
      {HINTS.map(([keys, label]) => (
        <span key={label} className="inline-flex items-center gap-1">
          {keys.map(k => <kbd key={k} className="kbd">{k}</kbd>)}
          {t(label, lang)}
        </span>
      ))}
      <span>{t('logs.x.kh.note', lang)}</span>
    </div>
  );
}
