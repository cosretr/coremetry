// splitKeys — bir span sorgusunun birlikte bölünebildiği boyut sayısı
// (docs/frontend/explore-ab-plan.md S1). Sunucu 3'ten çok anahtarı 400 ile
// reddeder (internal/api/span_metric.go maxSplitKeys).
export const MAX_SPLIT_KEYS = 3;

// wideSplitParam — SINIRDAN ÖNCE kaydedilmiş geniş sorgu (Explore görünümü ya
// da pano paneli) için `wideSplit=1`: eskisi gibi koşar, sessizce ilk 3'e
// inmez. 3 ve altında undefined → istek bayt bayt aynı. Yeni sorguda 4. anahtar
// seçicide eklenemez (SplitByPicker).
export function wideSplitParam(groupBy: string | undefined): 1 | undefined {
  const n = (groupBy ?? '').split(',').filter(k => k.trim()).length;
  return n > MAX_SPLIT_KEYS ? 1 : undefined;
}
