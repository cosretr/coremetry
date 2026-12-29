import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';

export function useProblemEngine() {
  const qc = useQueryClient();
  const mode = useQuery({ queryKey: ['problem-engine', 'mode'], queryFn: api.problemEngine });
  const report = useQuery({ queryKey: ['problem-engine', 'report'], queryFn: api.problemEngineReport });
  const save = useMutation({
    mutationFn: api.saveProblemEngine,
    onSuccess: c => qc.setQueryData(['problem-engine', 'mode'], c),
  });
  return { mode, report, save };
}
