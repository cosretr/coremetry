// InlineSteps — v0.10.2491 (CoSRE sohbet dilim 1): inline akışın çizimi.
// v0.10.2529 (operatör: "araç çağrılarını tek tek, satır satır göstermene gerek
// yok") — bir cevabın BÜTÜN araç turları TEK katlı satır: çalışırken
// "Araçları çalıştırıyorum… (N)" (son turun özgül anlatımı varsa o cümle),
// bitince "N araç çalıştı ›" (+ "· K hata" kırmızı). Tur başına satır yok;
// açılınca turlar sırayla: özgül anlatım cümlesi (genel cümle bilgi taşımaz,
// yazılmaz) + her araç StepCard (ad + sonuç özeti + amaç satırı; kartın kendi
// açılırı: etiketler, önizleme, sorgu, ham çıktı, hata, İlgili / İlgisiz).
// Sıra: ekran bağlamı cümlesi → araç satırı → özet satırı.
// StepList'in ("Nasıl cevapladım" eşi) bilgileri kaybolmaz: sayaçlar (çağrı +
// bütçe dışı · kayıttan · önbellekten · atlandı · tur · süre) + durma nedeni +
// rozetler (ön-yükleme / niyet / zaman tavanı).
// v0.10.2553 (operatör onayı) — görünen özet "N araç · süre"; tam sayaç satırı
// özetin ipucunda (title) ve açılır listenin altında; "Durdu: …" yalnız olağan
// dışı durmada, tavanda "sınıra yaklaşıldı".
import { useState } from 'react';
import '@/styles/cosreChat.css';
import { ChevronRight } from 'lucide-react';
import { Badge } from '@/components/shadcn/badge';
import { Button } from '@/components/shadcn/button';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/shadcn/collapsible';
import { cn } from '@/lib/cn';
import { tf } from '@/lib/i18n';
import { COSRE_LANG } from '@/components/ai/capabilityHints';
import type { CosreStepDirective } from '@/lib/types';
import { EVIDENCE_STRINGS as T } from './strings';
import { stopNotice, summaryDetail, summaryShort, type StepView, type StepsView, type StopBadge } from './stepView';
import { StepCard } from './StepCard';
import { flowLine, specificNarration, type FlowView } from './flowView';

function ToolLine({ flow, live, exchangeId, onRedirect, detail }: {
  flow: FlowView; live: boolean; exchangeId?: string;
  /** v0.10.2553 — listenin altındaki ayrıntı satırı (sayaçlar + durma nedeni). */
  detail?: string;
  onRedirect?: (step: StepView, d: CosreStepDirective) => void;
}) {
  const [open, setOpen] = useState(false);
  const line = flowLine(flow);
  // Çalışıyor: akışta çalışan adım var YA DA son tur anlatıldı ama aracı henüz gelmedi.
  const last = flow.groups[flow.groups.length - 1];
  const running = live && (line.running || (!!last && last.steps.length === 0));
  const groups = flow.groups.filter(g => g.steps.length > 0 || specificNarration(g.text));
  if (!running && line.total === 0) return null;
  return (
    <Collapsible open={open} onOpenChange={setOpen} data-open={open || undefined}
      className="cm-msg cm-msg--ai gap-1" data-cosre-flow-line="" data-running={running || undefined}>
      <CollapsibleTrigger asChild>
        <Button variant="ghost" size="xs" aria-expanded={open}
          className="h-auto gap-1 self-start px-1 font-normal text-muted-foreground tabular-nums" data-cosre-flow-toggle="">
          {running ? (
            <span data-cosre-flow-running="">
              {line.latest ?? tf('cosre.flow.runningAll', COSRE_LANG)}{line.total > 0 ? ` (${line.total})` : ''}
            </span>
          ) : (
            <span>{tf('cosre.flow.toolsRan', COSRE_LANG, { n: line.total })}</span>
          )}
          {line.errors > 0 && (
            <span className="text-status-critical" data-cosre-flow-errors="">· {tf('cosre.flow.errors', COSRE_LANG, { n: line.errors })}</span>
          )}
          <ChevronRight className={cn('size-3 transition-transform', open && 'rotate-90')} aria-hidden />
        </Button>
      </CollapsibleTrigger>
      <CollapsibleContent className="rounded-md border border-border bg-card">
        <div role="list" aria-label={tf('cosre.flow.groupAria', COSRE_LANG)}>
          {groups.map(g => {
            const say = specificNarration(g.text);
            return (
              <div key={g.id} role="presentation" data-cosre-flow-group={g.id}>
                {say && <div className="px-3 pt-2 text-xs text-muted-foreground" data-cosre-narration="">{say}</div>}
                {g.steps.map(s => <StepCard key={s.id} v={s} exchangeId={exchangeId} onRedirect={live ? undefined : onRedirect} />)}
              </div>
            );
          })}
        </div>
        {detail && <div className="border-t border-border px-3 py-1.5 text-xs text-muted-foreground tabular-nums" data-cosre-flow-detail="">{detail}</div>}
      </CollapsibleContent>
    </Collapsible>
  );
}

export function InlineSteps({ flow, view, live, exchangeId, badges = [], onRedirect }: {
  flow: FlowView; view: StepsView; live: boolean;
  exchangeId?: string;
  badges?: readonly StopBadge[];
  onRedirect?: (step: StepView, d: CosreStepDirective) => void;
}) {
  return (
    <>
      {flow.context && <div className="cm-msg-note text-muted-foreground" data-cosre-flow-context="">{flow.context}</div>}
      <ToolLine flow={flow} live={live} exchangeId={exchangeId} onRedirect={onRedirect} detail={live ? undefined : summaryDetail(view)} />
      {(view.steps.length > 0 || view.stop || badges.length > 0) && !live && (
        <div className="cm-msg cm-msg--ai flex-row flex-wrap items-center gap-1.5 text-xs text-muted-foreground tabular-nums" role="status"
          data-cosre-flow-summary="" data-cosre-stop={view.stop?.reason ?? ''} title={summaryDetail(view)}>
          <span>{T.stepsTitle} · {summaryShort(view)}</span>
          {stopNotice(view.stop) && <span data-cosre-stop-notice="">· {stopNotice(view.stop)}</span>}
          {badges.map(b => (
            <Badge key={b.label} variant="outline" title={b.title} data-cosre-stop-badge=""
              className={cn('font-normal text-muted-foreground', b.warn && 'border-status-warn-border text-status-warn')}>{b.label}</Badge>
          ))}
        </div>
      )}
    </>
  );
}
