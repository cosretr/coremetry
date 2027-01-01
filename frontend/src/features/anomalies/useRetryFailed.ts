import { useCallback } from 'react';
import { useQueryClient } from '@tanstack/react-query';

/** Ekrandaki başarısız okumaları yineler (anahtarı başka kancada kurulan okumalar için). */
export function useRetryFailed(): () => void {
  const qc = useQueryClient();
  return useCallback(() => { void qc.refetchQueries({ type: 'active', predicate: q => q.state.status === 'error' }); }, [qc]);
}
