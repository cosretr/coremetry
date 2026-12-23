// placeFixed — v0.10.2680 (operatör-raporlu, VDI: "Columns popup'ı pencerede
// çıkmıyor, sağa sola kayıyor"). `position: fixed` yüzeyi viewport
// koordinatına koyar; `fixed`i yakalayan bir ata (transform / contain) varsa
// ölçülen fark kadar düzeltir. ui/Popover ve DataTable/HeadMenu ORTAK kullanır.
//
// Geçiş neden kapatılır: globals.css "hareketi azalt" kipinde (uzak masaüstü
// bunu açık bildirir) HER öğeye `transition-duration: 0.01ms !important`
// veriyor. left/top yazılıp aynı karede ölçülünce tarayıcı geçişin BAŞLANGICINI
// (eski yeri) döndürür; o fark "yakalayan ata" sanılıp ikinci kez uygulanır:
// ilk açılışta hedefin iki katı (pencere dışı), sonraki kaydırmada 0,0.
// Satır içi `!important`, stil dosyasındaki `!important`ı ezer.
export function placeFixed(el: HTMLElement, want: { left: number; top: number }): void {
  el.style.setProperty('transition', 'none', 'important');
  el.style.left = `${want.left}px`;
  el.style.top = `${want.top}px`;
  const got = el.getBoundingClientRect();
  const dx = got.left - want.left;
  const dy = got.top - want.top;
  if (dx || dy) {
    el.style.left = `${want.left - dx}px`;
    el.style.top = `${want.top - dy}px`;
  }
}
