// v0.10.2529 (operatör: "İsterse tüm traceleri görebilmeli kullanıcı; sample
// traces yeterli olmuyor bazen yeni gelen tracelerle.") — hata grubunun tam
// oluşum listesi, en yeni önce, "daha eski" ile birikir.
//
// Ayrı dosya (problems.ts DEĞİL): useInfiniteQuery yalnız tembel çekmecenin
// parçasına girsin, giriş paketine değil. Yalnız çekmece açıkken (enabled).
// Kendi yoklayıcısı YOK: anahtar global yenileme saatinin çapasını taşır — ↻
// (ya da otomatik tik) yeni anahtar = ilk sayfadan taze liste; birikmiş eski
// sayfaları tek tek yeniden istemez. Kök anahtar 'problems' altında değil:
// problem olay geçersizleştirmeleri birikmiş sayfaları yeniden çekmesin.
// staleTime = sunucu TTL (15 s).
import { useInfiniteQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { useRefreshAnchor } from '@/lib/autoRefresh';
import type { ExceptionSamplePage } from '@/lib/types';

export const EXC_SAMPLE_PAGE_SIZE = 50;

type Cursor = { before: number; beforeId?: string } | null;

export function useExceptionSamplePages(fingerprint: string, traced: boolean, enabled: boolean) {
  const anchor = useRefreshAnchor();
  return useInfiniteQuery({
    queryKey: ['exc-sample-page', fingerprint, traced, anchor] as const,
    queryFn: ({ pageParam, signal }) => api.exceptionGroupSamplePage(fingerprint, {
      before: pageParam?.before, beforeId: pageParam?.beforeId, limit: EXC_SAMPLE_PAGE_SIZE, traced,
    }, signal),
    initialPageParam: null as Cursor,
    getNextPageParam: (last: ExceptionSamplePage | undefined): Cursor | undefined =>
      last?.hasMore && last.nextBefore ? { before: last.nextBefore, beforeId: last.nextBeforeId } : undefined,
    enabled: enabled && !!fingerprint,
    staleTime: 15_000,
  });
}
