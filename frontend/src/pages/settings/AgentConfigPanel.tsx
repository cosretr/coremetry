import { useState } from 'react';
import { Button } from '@/components/shadcn/button';
import { KeyValue } from '@/components/coremetry/KeyValue';
import { SheetSection } from '@/components/coremetry/DetailSheet';
import { StatusBadge } from '@/components/coremetry/StatusBadge';
import { useConfirm } from '@/components/coremetry/Confirm';
import { useOpampConfigWrite } from '@/lib/queries';
import { api } from '@/lib/api';
import type { Status } from '@/lib/statusTone';
import type { OpampAgent, OpampAgentConfig, OpampConfigState, OpampOnOff } from '@/lib/types';
import { resultText, SCOPE_LABEL } from './AgentConfigs';
import { humanize } from './shared';

// AgentConfigPanel — ajan çekmecesinin remote config bölümü (dilim 2a):
// uygulanan katmanlar, istenen / uygulanan durumu ve tek host'ta "Ajanı kapat
// / aç". Collector çekmecesinde bölüm yok (konfigi GitOps'ta).

const STATE: Record<OpampConfigState, { label: string; status: Status }> = {
  none: { label: 'Katman yok', status: 'unknown' },
  pending: { label: 'Ajana ulaşmadı', status: 'warn' },
  applying: { label: 'Uyguluyor', status: 'info' },
  stalled: { label: 'Yanıt yok', status: 'warn' },
  applied: { label: 'Uygulandı', status: 'ok' },
  rolled_back: { label: 'Geri döndü', status: 'critical' },
};

// Sunucudaki applied_hash, ajanın last_remote_config_hash'idir (S5): APPLYING /
// FAILED iken alınan konfigi gösterir, çalışanı değil.
export const runningHash = (configStatus?: string, appliedHash?: string): string =>
  (configStatus === 'applied' && appliedHash) || '';

export function AgentConfigPanel({ agent, config, desiredHash, appliedHash, isAdmin }: {
  agent: OpampAgent; config: OpampAgentConfig; desiredHash?: string; appliedHash?: string; isAdmin: boolean;
}) {
  const confirm = useConfirm();
  const write = useOpampConfigWrite();
  const [msg, setMsg] = useState('');
  if (!config.managed) return null;
  const off = config.agentSwitch === 'off';
  const st = STATE[config.state] ?? STATE.none;
  const want = config.wantHash || desiredHash || '';
  const running = runningHash(agent.configStatus, appliedHash);

  const toggle = async () => {
    const to: OpampOnOff = off ? 'on' : 'off';
    if (!await confirm({
      title: off ? 'Ajan açılsın mı?' : 'Ajan kapatılsın mı?', danger: !off, confirmLabel: off ? 'Ajanı aç' : 'Ajanı kapat',
      body: off ? <><b>{agent.host}</b> yeniden veri toplamaya başlar.</>
        : <><b>{agent.host}</b> veri toplamayı durdurur. Ajan bağlı kalır, buradan yeniden açılabilir.</>,
    })) return;
    setMsg('');
    write.mutate(() => api.switchOpampAgent(agent.uid, to), { onSuccess: r => setMsg(resultText(r)) });
  };

  return (
    <SheetSection title="Uzaktan konfig">
      <KeyValue items={[
        { k: 'Durum', v: <StatusBadge status={st.status}>{st.label}</StatusBadge> },
        { k: 'Hata', v: config.error ?? '', title: config.error },
        { k: 'Ajan', v: off ? 'Kapalı' : 'Açık' },
        { k: 'Katmanlar', v: config.layers.map(l => `${SCOPE_LABEL[l.scope]}: ${l.name} r${l.revision}`).join(', '), title: config.layers.map(l => l.fileKey).join('\n') },
        { k: 'İstenen / uygulanan', v: want ? `${want.slice(0, 12)} / ${running ? running.slice(0, 12) : '—'}` : '', mono: true, title: `${want}\n${running}` },
      ]} />
      {isAdmin && (
        <div className="mt-2 flex flex-wrap items-center gap-2">
          <Button variant={off ? 'default' : 'ghost-danger'} size="sm" disabled={write.isPending || config.hostPending} onClick={() => { void toggle(); }}>
            {off ? 'Ajanı aç' : 'Ajanı kapat'}
          </Button>
          {config.hostPending && <span className="text-[length:var(--fs-sm)] text-status-warn">Bu host için onay bekleyen değişiklik var (Konfigler).</span>}
        </div>
      )}
      {write.error ? <div role="alert" className="mt-1 text-[length:var(--fs-sm)] text-status-critical">{humanize(write.error)}</div>
        : msg && <div role="status" className="mt-1 text-[length:var(--fs-sm)] text-(--text2)">{msg}</div>}
    </SheetSection>
  );
}
