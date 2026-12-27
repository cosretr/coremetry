// Önerilen P1 giriş kuralının sayımı (GET /api/settings/exception-triage/p1-preview,
// admin). Yalnız ayar bölümü açıkken okunur, yoklama yok; staleTime sunucu
// TTL'i (60 sn) ile aynı.
import { useQuery } from '@tanstack/react-query';
import { api } from '../api';
import { keys } from './keys';
import type { ExceptionP1Preview } from '../types';

export function useExceptionP1Preview(rev: number) {
  return useQuery<ExceptionP1Preview>({
    queryKey: keys.settings.exceptionP1Preview(rev),
    queryFn: ({ signal }) => api.exceptionP1Preview(signal),
    staleTime: 60_000,
  });
}
