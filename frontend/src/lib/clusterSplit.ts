// clusterSplit.ts — `?bycluster=1`: servis Overview'unun route grafikleri cluster'a da bölünür (varsayılan kapalı).
import { urlSpec, useUrlParams, zParam, zOneOf } from './urlSchema';

const SPEC = urlSpec({ bycluster: zParam(zOneOf([0, 1] as const), 0) });

export function useClusterSplit(): [boolean, (v: boolean) => void] {
  const [{ bycluster }, set] = useUrlParams(SPEC);
  return [bycluster === 1, (v: boolean) => set({ bycluster: v ? 1 : 0 })];
}
