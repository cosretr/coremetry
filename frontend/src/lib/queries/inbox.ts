import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { keys } from './keys';
import type { InboxCountResponse, InboxItem, SubjectLane } from '@/lib/types';

// v0.9.221 — one page of the triage queue. `total` is the pre-cap count, so
// the UI can say "200 of 912" instead of implying it showed everything.
export type InboxPage = {
  /** Okunamayan bölümler: teams | counts | anomalies (liste eksik). */
  failed?: string[];
  items: InboxItem[];
  total: number;
  limit: number;
  truncated: boolean;
  // v0.9.318 — "there were more CANDIDATES than the server looked at", which
  // is a different statement from `truncated` ("more matches than it
  // returned"). Under a search the second can be false while the first is
  // true, and that combination is exactly when an empty table must not be
  // read as an empty queue. Optional so a pre-upgrade cached body still
  // deserializes.
  scanCapped?: boolean;
  // v0.9.320 — the applied occurrence floor and what it hid. Counted AFTER
  // every other narrow, so it means "rows that passed everything else and
  // failed only the floor" — an inflated hidden count is its own lie.
  minOcc?: number;
  hiddenByMinOcc?: number;
  // v0.10.949 — varsayılan kip (param yok): taban 5 (etkin: min(5, P1 eşiği))
  // + çoklu-servis istisnası. keptBySpread = tabanın altında olup aynı anda
  // ≥2 serviste görüldüğü için GÖSTERİLEN satırlar; spreadWindowMin = "aynı
  // anda" penceresi (dk, exception_triage.stormWindowMinutes). hiddenByMinOcc
  // bu kipte "tabanın altında, tek serviste" demek.
  minOccDefault?: boolean;
  keptBySpread?: number;
  // v0.10.949 (operatör kararı 2026-09-26) — tabanın altında olup regressed
  // olduğu için GÖSTERİLEN satırlar (yayılımdan bağımsız; regressed +
  // çoklu-servis satır yalnız burada sayılır).
  keptRegressed?: number;
  spreadWindowMin?: number;
  // v0.10.949 — false: yayılım okuması soft-fail (CH hatası/backoff), taban
  // istisnasız uygulandı; şerit "çoklu-servis" dilini düşürür. undefined
  // (eski gövde) = var.
  spreadAvailable?: boolean;
  // v0.10.2122 (Problems sadeleştirme S2) — counts ile aynı kümenin en eski
  // başlangıcı (unix ns; 0/yok = bilinmiyor). Üst sayım cümlesi okur.
  oldestFirstSeen?: number;
  // v0.9.330 — facet totals computed server-side over the pre-facet, pre-cap
  // set. The chips MUST render from these: counting the returned page is what
  // made prod show "Exceptions 0" on a queue holding thousands of them.
  counts?: Record<string, number>;
  // v0.9.1342 — db şeridindeki toplam. `counts`tan AYRI: orası kind/prio
  // evreni, bu özne evreni. Şerit tek kaynaklı (yalnız problems) olduğu
  // için bu sayı TAM; servis şeridi dört kaynaklı olduğundan tek bir
  // sayıyla dürüstçe ifade edilemez ve sunucu onu HİÇ iddia etmiyor.
  dbSubjectCount?: number;
  // v0.10.1017 — dış kaynak şeridindeki toplam (Oracle / Influx özneleri); db ile aynı gerekçeyle TAM.
  externalSubjectCount?: number;
  // Seçili türlerdeki Kronik grup sayısı (open ve chronic görünümünde); chronicOn:
  // P1'e giriş kuralı uygulanıyor mu.
  chronicCount?: number;
  chronicOn?: boolean;
  subject?: SubjectLane;
  // Yalnız yeni Problem motoru devredeyken: gizlenen eski motor satırı (-1 = sayılmadı).
  engineOn?: boolean;
  engineOldHidden?: number;
};

// Unified triage inbox (v0.5.211) — Problems + Exception groups +
// Anomaly events merged server-side with the P1/P2/P3 priority
// blend. Priority/kind chips filter client-side on the page; only
// the server-side filters participate in the key.
export function useInbox(filter: {
  status?: 'open' | 'chronic' | 'closed' | 'ignored' | 'all'; service?: string; // v0.10.2476 — 'closed' anahtarda (filter nesnesi)
  old?: '1'; // yeni motor devredeyken eski motorun satırlarını da getir
  q?: string; // v0.9.251 — free-text search (service + title + source)
  ownerTeam?: string; sreTeam?: string;
  // v0.9.1246 — tek eksenli takım süzgeci (owner VEYA SRE). ownerTeam/
  // sreTeam ikilisi KESİŞİM, bu BİRLEŞİM: sohbetin "takımımın
  // exception'ları" cevabı da birleşim üzerinden sayıyor, link o yüzden
  // bu paramı yazıyor. Anahtarın parçası (filter nesnesi anahtarın
  // kendisi) — filtreli ve filtresiz sayfa aynı girdiyi paylaşamaz.
  team?: string;
  env?: string; // v0.8.387 — global picker, service-scoped (matches /problems)
  limit?: number;
  sort?: string; dir?: 'asc' | 'desc'; // v0.9.319 — server-side ranking
  minOcc?: number; // v0.9.320 — occurrence floor (0 = show all); v0.10.949 — undefined = sunucu varsayılanı (istisnalı)
  // v0.9.330 — kind/priority are SERVER filters now: they decide which rows
  // come back, so they must bite before the cap.
  kind?: string; prio?: string;
  // v0.9.525 — first-seen penceresi ('2h' | '24h' | '7d'); boş = hepsi.
  since?: string;
  // v0.9.1342 — özne şeridi. Sunucu filtresi (SQL'de, LIMIT'ten önce),
  // yani anahtarın parçası olmak ZORUNDA — filter nesnesi anahtarın
  // kendisi olduğu için burada olması yeterli.
  subject?: SubjectLane;
}, opts: { enabled?: boolean } = {}) {
  return useQuery<InboxPage>({
    // v0.10.1249 — enabled: CoSRE karşılaması yalnız ekrandayken sorar.
    enabled: opts.enabled ?? true,
    queryKey: ['inbox', 'list', filter],
    // v0.9.221 — the endpoint returns { items, total, truncated } now; a null
    // body normalises to an empty, non-truncated page so callers never branch
    // on undefined.
    queryFn: async () => (await api.inbox(filter))
      ?? { items: [], total: 0, limit: 0, truncated: false },
    // v0.9.220 — the list had NO polling while the sidebar badge above it
    // refreshed every 30s, so a new problem bumped the badge to 48 while the
    // rows underneath stayed at 47 until a manual reload: the one surface
    // that is supposed to be the operator's live queue was the stalest thing
    // on screen. 30s/25s matches the badge and /problems exactly, so the two
    // can't drift apart again. React Query pauses refetchInterval on hidden
    // tabs, satisfying the document.hidden house rule.
    refetchInterval: 30_000,
    staleTime: 25_000,
    // Keep the previous page on screen while a filter change refetches —
    // a triage list that blinks to a skeleton on every chip click reads as
    // slower than it is (the v0.8.478/479 keep-data pattern).
    placeholderData: keepPreviousData,
  });
}

// v0.8.288 (Option B Slice 1b) — the sidebar triage badge total across all
// three inbox sources. Cheap COUNT endpoint; 30s poll (React Query pauses it
// on a hidden tab), 25s stale to match. `select` narrows to the number so the
// badge consumer stays a plain count.
// v0.9.219 — env joins the key AND the request. useInbox() already took env;
// this one didn't, so with an env picked the sidebar badge counted every
// environment while the page behind it showed one.
// v0.9.442 — rozet Dynatrace şekline döner: manşet sayı yalnız
// problems+anomalies+incidents; exception grupları AYRI sayıdır ve
// Exceptions menü girişinde sönük rozet olarak görünür. Prod'da 3.1K
// canlı exception grubu manşeti 3607'ye şişiriyordu — sayı triage
// sinyali olmaktan çıkmıştı. Sunucu kırılımı zaten döndürüyor; toplam
// v0.10.1086 — manşet artık sunucunun `count`unu AYNEN gösterir: Problems
// listesinin varsayılan görünümünün satır sayısı (yalnız P1, incident
// katlaması dahil; sunucu aynı derlemeden okur). problems + anomalies +
// incidents toplamı tüm öncelikleri ve katlanan satırları sayıyordu — rozet
// sayfadan büyük okunuyordu. Burada toplama / düzeltme YOK.
const inboxCountQuery = (env?: string) => ({
  queryKey: keys.inbox.count(env),
  queryFn: async (): Promise<InboxCountResponse> =>
    (await api.inboxCount(env)) ?? { count: 0, exceptions: 0, httpErrors: 0 },
  refetchInterval: 30_000,
  staleTime: 25_000,
});

export function useInboxCount(env?: string) {
  return useQuery<InboxCountResponse, Error, { triage: number; exceptions: number }>({
    ...inboxCountQuery(env),
    select: (r) => ({
      triage: r.count ?? 0,
      // Sönük rozet /problems girişini süsler; o sayfa HER grubu listeler
      // (http-errors dahil) — rozet de aile toplamı olmalı ki rozet ile
      // arkasındaki sayfa asla ayrışmasın (v0.9.219 drift sınıfı).
      exceptions: (r.exceptions ?? 0) + (r.httpErrors ?? 0),
    }),
  });
}

/** CoSRE düğmesinin rozeti: listede P1 yazan, üstlenilmemiş açık Problem'ler
 *  (2027-01-01; önce şiddeti "critical" olanlar sayılıyordu). Menü rozetiyle
 *  aynı okuma ve anahtar. `enabled: false` → yoklama yok. */
export function useOpenP1Count(opts?: { enabled?: boolean }) {
  return useQuery<InboxCountResponse, Error, number>({
    ...inboxCountQuery(), select: r => r.p1Problems ?? 0, enabled: opts?.enabled ?? true,
  });
}
