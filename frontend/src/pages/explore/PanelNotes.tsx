// pages/explore/PanelNotes.tsx — S2: tek tek gösterilmeyen grupların notu
// (az istekli ya da ilk N dışında kalan, formülde eşleşmeyen). Her görünümde
// tablonun hemen üstünde bir kez yazar.
import type { PanelData } from './PanelStack';

export function PanelNotes({ panels }: { panels: PanelData[] }) {
  const lines = panels.filter(p => p.state === 'ready' && p.notes?.length);
  if (lines.length === 0) return null;
  return (
    <div role="status" className="explore-notes">
      {lines.map(p => (
        <div key={p.key}>{panels.length > 1 && <b>{p.letter}: </b>}{p.notes!.join(' ')}</div>
      ))}
    </div>
  );
}
