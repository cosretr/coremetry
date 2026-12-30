import { HostName } from '@/components/coremetry/HostName';
import type { CSSProperties } from 'react';
import { MiniBar } from './MiniBar';
import type { ClusterNodeRow } from '@/lib/types';
import { t, useLang, uiT } from '@/lib/i18n';

// NodeHeatmap — node kullanım ısı-ızgarası (v0.9.32, design handoff
// "Node utilization heatmap"). Full-width, auto-fill minmax(150px).
// Her tile: role-dot (master --purple, worker --teal; role yoksa
// nötr — B4'te doldurulacak) + node adı (mono 11) + CPU/Mem
// mini-bar. clusterNodes verisini (mevcut) tüketir.
// Clusters S2 — statik stil `.cl-heat*` sınıflarında (globals.css); rol
// noktasının rengi hesaplanan değer.
const dotFill = (color: string): CSSProperties => ({ background: color });
// v0.10.2566 — cordon kenarı. Gerekçe: sınıf olarak yazılınca ilk yük CSS
// bütçesi (50 KB gz) aşılıyor; Tailwind border-dashed katmanlı olduğundan
// .cl-heat__tile'ın border kısaltmasına yeniliyor.
const CORDON_EDGE: CSSProperties = { borderStyle: 'dashed', borderColor: 'var(--status-warn-border)' };

// v0.10.2567 — cordon'lu node karosu kesikli uyarı kenarlı;
// ipucu "Cordon: bu node'a yeni pod yerleştirilmez".
export function NodeHeatmap({ nodes }: { nodes: ClusterNodeRow[] }) {
  const lang = useLang();
  if (nodes.length === 0) return null;
  return (
    <div className="cl-heat">
      {nodes.map(n => {
        const roleColor = n.role === 'master' || n.role === 'control-plane'
          ? 'var(--purple)'
          : n.role === 'worker'
            ? 'var(--teal)'
            : 'var(--text3)';
        return (
          <div key={n.node} className="cl-heat__tile"
            style={n.unschedulable ? CORDON_EDGE : undefined}
            title={n.unschedulable ? `${n.node} — ${t('clusters.node.cordonTitle', lang)}` : undefined}>
            <div className="cl-heat__head">
              <span className="cl-heat__dot" style={dotFill(roleColor)}
                title={n.role || 'node'} />
              <span className="cl-heat__name"><HostName name={n.node} /></span>
            </div>
            <div className="cl-heat__bars">
              <div className="cl-heat__bar">
                <span>CPU</span>
                <MiniBar pct={n.cpuPct ?? null} />
              </div>
              <div className="cl-heat__bar">
                <span>{uiT('ui.m.mem')}</span>
                <MiniBar pct={n.memPct ?? null} />
              </div>
            </div>
          </div>
        );
      })}
    </div>
  );
}
