// coremetry/dashboard/GrafanaImportDialog — v0.10.2002 (Dashboards Faz 3
// dilim 3.9; audit §5.5, mockup görünüm 4 "Grafana JSON · önce rapor").
//
// Kuru çalıştırma: dosya seçilir → lib/grafanaImport saf dönüştürücüsü
// çalışır → rapor gösterilir (alınan paneller notlarıyla, atlanan her panel
// ve değişken NEDENİYLE). "İçe aktar" denmeden sunucuya hiçbir şey gitmez;
// onayda var olan POST /api/dashboards (audit dashboard.create) kullanılır.
import { useRef, useState } from 'react';
import { Button } from '@/components/shadcn/button';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/coremetry/overlay/Dialog';
import { api } from '@/lib/api';
import { importGrafanaDashboard, type GrafanaImportResult } from '@/lib/grafanaImport';
import { toast } from '@/lib/toast';
import { t, useLang, tf } from '@/lib/i18n';

export function GrafanaImportDialog({ open, onOpenChange, onImported }: {
  open: boolean;
  onOpenChange(open: boolean): void;
  onImported(id: string): void;
}) {
  const lang = useLang();
  const fileRef = useRef<HTMLInputElement>(null);
  const [result, setResult] = useState<GrafanaImportResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const reset = () => { setResult(null); setError(null); };
  const onFile = async (f: File) => {
    reset();
    try {
      setResult(importGrafanaDashboard(await f.text()));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      if (fileRef.current) fileRef.current.value = '';
    }
  };
  const commit = async () => {
    if (!result) return;
    setBusy(true);
    try {
      const d = await api.createDashboard(result.dashboard);
      toast.success(tf('ui.g.wasImportedFromGrafana', lang, { a: d.name }));
      onOpenChange(false);
      reset();
      onImported(d.id);
    } catch (e) {
      toast.error(tf('ui.g.importFailed', lang, { e: e instanceof Error ? e.message : String(e) }));
    } finally {
      setBusy(false);
    }
  };
  const r = result?.report;
  return (
    <Dialog open={open} onOpenChange={o => { onOpenChange(o); if (!o) reset(); }}>
      <DialogContent className="max-h-[85vh] overflow-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t('ui.t.importGrafanaDashboard', lang)}</DialogTitle>
          <DialogDescription>
            {t('ui.t.reportFirstGraphStat', lang)}
          </DialogDescription>
        </DialogHeader>
        <input ref={fileRef} type="file" accept="application/json,.json" className="hidden" aria-hidden="true" tabIndex={-1}
          onChange={e => { const f = e.target.files?.[0]; if (f) void onFile(f); }} />
        <div className="flex items-center gap-2">
          <Button type="button" variant="outline" onClick={() => fileRef.current?.click()}>{t('ui.t.chooseGrafanaJsonFile', lang)}</Button>
          {result && <span className="truncate text-sm font-medium">{result.dashboard.name}</span>}
        </div>
        {error && <p role="alert" className="text-sm text-status-critical">{tf('ui.f.unreadable', lang, { e: error })}</p>}
        {r && (
          <div className="flex flex-col gap-3 text-sm" aria-label={t('ui.t.dryRunReport', lang)}>
            <p>
              {tf('ui.f.gfCounts', lang, { a: r.panels.length, b: r.skipped.length, c: r.variables.length, d: r.skippedVariables.length })}
            </p>
            {r.skipped.length > 0 && (
              <section>
                <h3 className="font-semibold">{t('ui.g.skippedPanels', lang)}</h3>
                <ul className="list-disc pl-5">
                  {r.skipped.map((s, i) => <li key={i}><b>{s.title}</b>: {s.reason}</li>)}
                </ul>
              </section>
            )}
            {r.skippedVariables.length > 0 && (
              <section>
                <h3 className="font-semibold">{t('ui.t.skippedVariables', lang)}</h3>
                <ul className="list-disc pl-5">
                  {r.skippedVariables.map((s, i) => <li key={i}><span className="font-mono">{s.name}</span>: {s.reason}</li>)}
                </ul>
              </section>
            )}
            <section>
              <h3 className="font-semibold">{t('ui.t.importedPanels', lang)}</h3>
              <ul className="list-disc pl-5">
                {r.panels.map((p, i) => (
                  <li key={i}>
                    <b>{p.title}</b> <span className="text-muted-foreground">→ {p.as}</span>
                    {p.notes.length > 0 && <span className="text-muted-foreground"> · {p.notes.join(' · ')}</span>}
                  </li>
                ))}
              </ul>
            </section>
            {r.notes.length > 0 && <p className="text-muted-foreground">{r.notes.join(' · ')}</p>}
          </div>
        )}
        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>{t('ui.t.cancel', lang)}</Button>
          <Button type="button" disabled={!result || r?.panels.length === 0} loading={busy} onClick={() => void commit()}>
            {t('ui.t.import', lang)}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
