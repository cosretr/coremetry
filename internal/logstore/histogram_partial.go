package logstore

import "context"

// histogram_partial.go — Histogram'ın kısmi yanıt bilgisi. Dönüş şekli çıplak
// seri listesidir ve ES yumuşak zaman aşımı / shard hatası yalnız pod loguna
// yazılıyordu; "hiç yok" ya da kesin sayı diyecek okuyucu bunu bilmek zorunda.
// Bilgi ctx ile taşınır: arayüz, sarmalayıcılar ve öteki çağıranlar değişmez.

type histogramPartialKey struct{}

// WithHistogramPartial — dönen ctx ile yapılan Histogram kısmi yanıt alırsa
// *note nedeni taşır ("" = tam yanıt). Tek goroutine'de kullanılır.
func WithHistogramPartial(ctx context.Context, note *string) context.Context {
	return context.WithValue(ctx, histogramPartialKey{}, note)
}

// NotePartialHistogram — Histogram uygulamaları kısmi yanıtta çağırır.
func NotePartialHistogram(ctx context.Context, why string) {
	if p, _ := ctx.Value(histogramPartialKey{}).(*string); p != nil {
		*p = why
	}
}
