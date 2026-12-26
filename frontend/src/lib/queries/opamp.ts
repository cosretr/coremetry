import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import type { OpampAgentQuery, OpampConfigResult } from '@/lib/types';

// opamp — dilim 1d (docs/agent/opamp-server-design.md K8): Settings → Agents.
// staleTime = sunucu serveCached TTL'i (10 sn). Çekmece okuması yalnız açıkken
// (enabled). Token listesi admin'e özel ve cache'siz; yazımlar onu düşürür.

export const AGENTS_KEY = 'opamp-agents';
const AGENT_KEY = 'opamp-agent';
const TOKENS_KEY = 'opamp-tokens';

export function useOpampAgents(p: OpampAgentQuery) {
  return useQuery({
    queryKey: [AGENTS_KEY, p.env ?? '', p.kind ?? '', p.health ?? '', p.connected ?? '', p.q ?? '', p.forgotten ?? '', p.offset, p.limit],
    queryFn: ({ signal }) => api.opampAgents(p, signal),
    placeholderData: keepPreviousData,
    staleTime: 10_000,
  });
}

export function useOpampAgent(id: string | null) {
  return useQuery({
    queryKey: [AGENT_KEY, id],
    queryFn: ({ signal }) => api.opampAgent(id ?? '', signal),
    enabled: !!id,
    staleTime: 10_000,
  });
}

export function useOpampTokens(enabled: boolean) {
  return useQuery({ queryKey: [TOKENS_KEY], queryFn: () => api.listOpampTokens(), enabled });
}

export function useCreateOpampToken() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (b: { name: string; scopeEnv: string; scopeFleet: string; expiresDays: number }) => api.createOpampToken(b),
    onSuccess: () => { void qc.invalidateQueries({ queryKey: [TOKENS_KEY] }); },
  });
}

export function useRevokeOpampToken() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => api.revokeOpampToken(id),
    onSuccess: () => { void qc.invalidateQueries({ queryKey: [TOKENS_KEY] }); },
  });
}

// Remote config (dilim 2a): katman listesi, katman ayrıntısı, yazmalar. Sunucu
// cache'siz; her yazma listeyi, katmanı ve ajan çekmecesini düşürür.
const CONFIGS_KEY = 'opamp-configs';
const CONFIG_KEY = 'opamp-config';

export function useOpampConfigs() {
  return useQuery({ queryKey: [CONFIGS_KEY], queryFn: ({ signal }) => api.opampConfigs(signal) });
}

export function useOpampConfig(id: string | null) {
  return useQuery({ queryKey: [CONFIG_KEY, id], queryFn: ({ signal }) => api.opampConfig(id ?? '', signal), enabled: !!id });
}

/** Tek yazma kancası: `run` hangi ucu çağıracağını bilir (yayın, geri al, onay …). */
export function useOpampConfigWrite() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (run: () => Promise<OpampConfigResult>) => run(),
    onSettled: () => Promise.all([CONFIGS_KEY, CONFIG_KEY, AGENT_KEY].map(k => qc.invalidateQueries({ queryKey: [k] }))),
  });
}
