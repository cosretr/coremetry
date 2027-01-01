import { TilePct } from '@/components/coremetry/UsageCells';
import { HostName } from '@/components/coremetry/HostName';
import { MiddleEllipsis } from '@/components/coremetry/DataTable';
import { useMemo, type CSSProperties, type ReactNode } from 'react';
import { Link } from 'react-router';
import { MiniBar } from './MiniBar';
import type { ClusterNodeRow } from '@/lib/types';
import { t, useLang, uiT } from '@/lib/i18n';
import { percent } from '@/lib/format/percent';
import { nodeTileFlags, orderNodeTiles, shortNodeNames } from './nodeTiles';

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

// Karonun tamamı bağlantı: yazılar bağlantı rengi almaz, üstüne gelince altı çizilmez.
const TILE_LINK: CSSProperties = { color: 'inherit', textDecoration: 'none' };
const CORDON_LINK: CSSProperties = { ...TILE_LINK, ...CORDON_EDGE };

// v0.10.2567 — cordon'lu node karosu kesikli uyarı kenarlı;
// ipucu "Cordon: bu node'a yeni pod yerleştirilmez".
// Karolar en dolu node'dan başlar, yüzdeyi yazar ve node sayfasını açar
// (hrefOf adres veriyorsa); tam ad ipucunda.
export function NodeHeatmap({ nodes, hrefOf }: {
  nodes: ClusterNodeRow[];
  hrefOf?: (cluster: string, node: string) => string | null | undefined;
}) {
  const lang = useLang();
  const tiles = useMemo(() => orderNodeTiles(nodes), [nodes]);
  const short = useMemo(() => shortNodeNames(nodes), [nodes]);
  const bar = (label: ReactNode, pct: number | undefined) => (
    <div className="cl-heat__bar">
      <span>{label}</span>
      <MiniBar pct={pct ?? null} />
      <TilePct text={percent(pct ?? null, lang, { from: 'pct', digits: 0 })} />
    </div>
  );
  if (nodes.length === 0) return null;
  return (
    <div className="cl-heat">
      {tiles.map(n => {
        const roleColor = n.role === 'master' || n.role === 'control-plane'
          ? 'var(--purple)'
          : n.role === 'worker'
            ? 'var(--teal)'
            : 'var(--text3)';
        const href = hrefOf?.(n.cluster, n.node);
        const title = [n.node, ...nodeTileFlags(n).map(k => t(k, lang))].join(' — ');
        const name = short?.get(n.node);
        const body = (
          <>
            <div className="cl-heat__head">
              <span className="cl-heat__dot" style={dotFill(roleColor)}
                title={n.role || 'node'} />
              <span className="cl-heat__name">{name ? <MiddleEllipsis text={name} title={title} /> : <HostName name={n.node} />}</span>
            </div>
            <div className="cl-heat__bars">
              {/* i18n-exempt: CPU kısaltması */}
              {bar('CPU', n.cpuPct)}
              {bar(uiT('ui.m.mem'), n.memPct)}
            </div>
          </>
        );
        const edge = n.unschedulable ? CORDON_EDGE : undefined;
        return href
          ? <Link key={`${n.cluster}|${n.node}`} to={href} className="cl-heat__tile" style={n.unschedulable ? CORDON_LINK : TILE_LINK} title={title}>{body}</Link>
          : <div key={`${n.cluster}|${n.node}`} className="cl-heat__tile" style={edge} title={title}>{body}</div>;
      })}
    </div>
  );
}
