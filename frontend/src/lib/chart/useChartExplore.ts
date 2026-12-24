// useChartExplore — v0.10.2689. Grafiğe tık → aynı seri Explore'da; ⋯
// menüsünde de aynı satır. Service Overview kartlarının jesti (CorePanel
// onExpandClick: sürükleme ve çift tık elenir). Adres yoksa ikisi de yok.
import { useMemo } from 'react';
import { useNavigate } from 'react-router';
import { t, useLang } from '@/lib/i18n';
import type { PanelMenuAction } from './panelMenu';

export function useChartExplore(href?: string): { onExpandClick?: () => void; menuExtra?: PanelMenuAction[] } {
  const navigate = useNavigate();
  const lang = useLang();
  return useMemo(() => {
    if (!href) return {};
    const open = () => navigate(href);
    return { onExpandClick: open, menuExtra: [{ key: 'explore', label: t('chart.openExplore', lang), onClick: open }] };
  }, [href, navigate, lang]);
}
