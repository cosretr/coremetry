// problemsRedirect — 2026-12-31 (operatör onaylı): /problems?problem=<id>
// (bildirim ve eski bağlantılar) Problems'ın kendi sayfasında açılır; "← Problems"
// ve tarayıcı Geri Hatalar listesine değil Problems listesine döner.

/** SAF: yönlenecek adres; parametresiz /problems ve hata detayı (?exc= kazanır) için null. */
export function problemsRedirect(search: string): string | null {
  const p = new URLSearchParams(search);
  return p.get('problem') && !p.get('exc') ? `/inbox${search}` : null;
}
