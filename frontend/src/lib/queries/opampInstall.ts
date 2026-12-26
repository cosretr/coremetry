import { useEffect, useRef } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { AGENTS_KEY } from './opamp';
import type { OpampInstall, OpampInstallInput } from '@/lib/types';

// opampInstall — Settings → Agents → "Sunucu ekle" ve Kurulum sekmesi. index.ts'e
// BİLEREK eklenmez: yalnız tembel Agents sekmesi kullanır, ilk JS'e girmez.

const INSTALL_KEY = 'opamp-install';
const PACKAGE_SERVERS_KEY = 'opamp-package-servers';

export function useOpampInstall() {
  return useQuery({ queryKey: [INSTALL_KEY], queryFn: ({ signal }) => api.opampInstall(signal) });
}

export function usePutOpampInstall() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (b: OpampInstallInput) => api.putOpampInstall(b),
    onSuccess: r => {
      qc.setQueryData<OpampInstall>([INSTALL_KEY], prev => (prev ? { ...prev, settings: r.settings } : prev));
      void qc.invalidateQueries({ queryKey: [INSTALL_KEY] });
    },
  });
}

export function useDownloadOpampPackage() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (b: { env: string; fleet: string; days: number }) => api.downloadOpampPackage(b),
    // Yarıda kalan indirmede de paket kaydı oluşmuş olabilir: liste her durumda tazelenir.
    onSettled: () => { void qc.invalidateQueries({ queryKey: [INSTALL_KEY] }); },
  });
}

export function useRevokeOpampPackage() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => api.revokeOpampPackage(id),
    onSettled: () => { void qc.invalidateQueries({ queryKey: [INSTALL_KEY] }); },
  });
}

/** Paketle eklenen sunucular: 10 sn'de bir; gizli sekmede React Query durdurur,
 *  pencere kapanınca (unmount) biter. */
export function useOpampPackageServers(packageId: string) {
  const qc = useQueryClient();
  const q = useQuery({
    queryKey: [PACKAGE_SERVERS_KEY, packageId],
    queryFn: ({ signal }) => api.opampAgents({ token: packageId, offset: 0, limit: 50 }, signal),
    enabled: packageId !== '',
    refetchInterval: 10_000,
    refetchIntervalInBackground: false,
  });
  // Yeni sunucu gelince arkadaki ajan listesi ve paketin sunucu sayısı da tazelenir.
  const total = q.data?.total ?? 0;
  const seen = useRef(0);
  useEffect(() => {
    if (total === seen.current) return;
    seen.current = total;
    void qc.invalidateQueries({ queryKey: [AGENTS_KEY] });
    void qc.invalidateQueries({ queryKey: [INSTALL_KEY] });
  }, [total, qc]);
  return q;
}
