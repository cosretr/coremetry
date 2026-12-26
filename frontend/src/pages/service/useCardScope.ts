import { useSearchParams } from 'react-router';
import { useUrlEnv } from '@/lib/useUrlEnv';

/** Servis sayfası kartlarının kapsamı: Topbar ortamı (?env=, kalıcı seçim) + ?cluster=. */
export function useCardScope(): { env: string; cluster: string } {
  const [env] = useUrlEnv();
  const [sp] = useSearchParams();
  return { env, cluster: (sp.get('cluster') ?? '').trim() };
}
