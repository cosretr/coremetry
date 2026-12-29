// ClusterSplitToggle — metrik kipinde route grafiklerini cluster'a da böler
// (operatör 2026-12-29; Grafana'daki ortam + route kırılımı). Durum URL'de (?bycluster=1).
import { CheckboxField } from '@/components/coremetry/Field/Field';
import { useClusterSplit } from '@/lib/clusterSplit';
import { t, useLang } from '@/lib/i18n';

export function ClusterSplitToggle() {
  const lang = useLang();
  const [on, setOn] = useClusterSplit();
  return <CheckboxField label={t('ov.split.toggle', lang)} checked={on} onCheckedChange={setOn} />;
}
