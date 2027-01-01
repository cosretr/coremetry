import { isUnread } from '@/lib/unreadParts';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';

// useChatEnvOptions — v0.10.2536 (chat audit §5): bağlam şeridindeki ortam
// menüsünün seçenekleri. Kaynak Topbar'daki genel ortam seçicisiyle AYNI uç ve
// AYNI sorgu anahtarı (EnvPicker: ['environments', ''] → GET /api/environments,
// sunucu sayıya göre sıralı ve sınırlı liste); önbellek paylaşılır, yeni uç yok.
// Konuşmadaki ortam listede yoksa başa eklenir (örneklenmiş listeyle doğrulama
// yok — v0.8.265 dersi). `truncated`: sunucu toplamı listeden büyük.
export interface ChatEnvOptions {
  options: string[];
  truncated: number;
  failed: boolean;
}

export function useChatEnvOptions(current: string | undefined): ChatEnvOptions {
  const q = useQuery({
    queryKey: ['environments', ''],
    queryFn: () => api.environments(''),
    staleTime: 120_000,
    refetchOnWindowFocus: false,
    retry: false,
  });
  const fetched = q.data?.environments ?? [];
  const total = q.data?.total ?? fetched.length;
  const options = current && !fetched.includes(current) ? [current, ...fetched] : fetched;
  return { options, truncated: Math.max(0, total - fetched.length), failed: isUnread(q) };
}
