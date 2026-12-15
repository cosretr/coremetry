import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import type { OpampAgentQuery } from '@/lib/types';

// opamp — dilim 1d (docs/agent/opamp-server-design.md K8): Settings → Agents.
// staleTime = sunucu serveCached TTL'i (10 sn). Çekmece okuması yalnız açıkken
// (enabled). Token listesi admin'e özel ve cache'siz; yazımlar onu düşürür.

const AGENTS_KEY = 'opamp-agents';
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
