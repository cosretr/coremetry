// backToList — yerinde açılan detaydan listeye dönüş (2026-12-31, operatör
// onaylı: tarayıcı Geri). Liste → detay artık YENİ geçmiş adımıdır; detayın
// kendi geri düğmesi ve Esc ise yeni bir "liste" adımı yazmaz, açıldığı adıma
// döner. Böylece geçmişte ne çift kayıt ne de "Geri detayı yeniden açıyor"
// tuzağı kalır.
//
// Detay listeden açılmadıysa (paylaşılan link, bildirim, yeni sekme, başka
// sayfadaki bağlantı) geri düğmesi eskisi gibi adresteki parametreyi siler.
//
// Taşıyıcı: gezinme durumu `{ listSteps: n }` = liste n adım geride. Detay
// içindeki her `setSearchParams(…, { replace: true })` durumu düşürür; o yüzden
// başlangıç adımı bellekte tutulur ve durum geçmiş kaydına geri yazılır (detay
// sökülüp geri gelince de bilinsin: pod sayfasından Geri).
import { useCallback, useEffect, useRef } from 'react';
import { useLocation, useNavigate } from 'react-router';

export interface ListOriginState { listSteps: number }

/** Listeden detaya giden bağlantının gezinme durumu. */
export const FROM_LIST: ListOriginState = { listSteps: 1 };

/** SAF: durumdaki adım sayısı; yoksa ya da bozuksa null. */
export function readListSteps(state: unknown): number | null {
  if (!state || typeof state !== 'object') return null;
  const n = (state as Partial<ListOriginState>).listSteps;
  return typeof n === 'number' && Number.isInteger(n) && n > 0 ? n : null;
}

/** react-router'ın geçmiş sırası (MemoryRouter'da yok → null). */
function historyIdx(): number | null {
  const idx = (window.history.state as { idx?: unknown } | null)?.idx;
  return typeof idx === 'number' ? idx : null;
}

/** Kaydın durumuna adım sayısını geri yazar (yeniden çizim yok). */
function keepSteps(steps: number): void {
  const st = window.history.state as { idx?: number; usr?: unknown } | null;
  if (typeof st?.idx !== 'number') return;
  const usr = st.usr && typeof st.usr === 'object' ? st.usr : {};
  window.history.replaceState({ ...st, usr: { ...usr, listSteps: steps } }, '');
}

/**
 * Detayın geri işlevi. `openId` = açık detayın kimliği (null = liste görünüyor),
 * `close` = parametreyi silen eski kapatma.
 */
export function useBackToList(openId: string | null, close: () => void): () => void {
  const location = useLocation();
  const navigate = useNavigate();
  // listIdx null → sıra bilinmiyor (MemoryRouter): `steps` olduğu gibi kullanılır.
  const origin = useRef<{ id: string; steps: number; listIdx: number | null } | null>(null);
  const leaving = useRef(false);

  useEffect(() => {
    leaving.current = false;
    if (!openId) { origin.current = null; return; }
    const idx = historyIdx();
    const steps = readListSteps(location.state);
    if (steps !== null) {
      origin.current = { id: openId, steps, listIdx: idx === null ? null : idx - steps };
      return;
    }
    const o = origin.current;
    if (!o || o.id !== openId) { origin.current = null; return; }
    if (o.listIdx === null || idx === null) return;
    if (idx <= o.listIdx) { origin.current = null; return; }
    o.steps = idx - o.listIdx;
    keepSteps(o.steps);
  }, [location, openId]);

  return useCallback(() => {
    // Geri gezinme eşzamansız: ikinci Esc bir adım daha geri gitmesin.
    if (leaving.current) return;
    const o = origin.current;
    if (!o) { close(); return; }
    leaving.current = true;
    navigate(-o.steps);
  }, [close, navigate]);
}
