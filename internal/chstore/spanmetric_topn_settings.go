package chstore

// spanmetric_topn_settings.go — sorgu güvenilirliği FAZ 1 kapatma anahtarı.
//
// system_settings 'span_metric_topn' JSON blob'u: {"exact": bool,
// "minCalls": int}. Yoksa varsayılan AÇIK + 20 çağrı. Kapalıyken span-metric
// okumaları bugünkü yolda (alfabetik LIMIT + alan bazlı kırpma + kuyruk
// ön-toplamı). Canlı değer süreç düzeyinde (long_wait.go kablosu): boot'ta
// hidre edilir, 30 sn'de bir yenilenir, admin PUT anında yayınlar.
//
// Neden 20: p95'in en büyük değerden ayrışması için en az 20 örnek gerekir
// (20 örnekte p95 = 19. değer); hata oranında tek hata %5'e iner. Ayar
// 0–100000; 0 eşiği kapatır.

import (
	"context"
	"encoding/json"
	"strconv"
	"sync/atomic"
)

// SpanMetricTopNSettings — iki aşamalı ilk-N ayarı.
type SpanMetricTopNSettings struct {
	Exact    bool `json:"exact"`
	MinCalls int  `json:"minCalls"`
}

const (
	spanMetricTopNKey = "span_metric_topn"
	// DefaultTopNMinCalls — oran/yüzdelik sıralamasında en az çağrı.
	DefaultTopNMinCalls = 20
	// TopNMinCallsMax — ayarın üst sınırı.
	TopNMinCallsMax = 100000
)

// DefaultSpanMetricTopNSettings — anahtar yokken geçerli değer.
func DefaultSpanMetricTopNSettings() SpanMetricTopNSettings {
	return SpanMetricTopNSettings{Exact: true, MinCalls: DefaultTopNMinCalls}
}

// NormalizeSpanMetricTopNSettings — SAF: eşiği [0, TopNMinCallsMax]'a kelepçeler.
func NormalizeSpanMetricTopNSettings(in SpanMetricTopNSettings) SpanMetricTopNSettings {
	if in.MinCalls < 0 {
		in.MinCalls = 0
	}
	if in.MinCalls > TopNMinCallsMax {
		in.MinCalls = TopNMinCallsMax
	}
	return in
}

var spanMetricTopNLive atomic.Pointer[SpanMetricTopNSettings]

// SetSpanMetricTopN — canlı değeri yayınlar (boot, yenileme tiki, admin PUT).
func SetSpanMetricTopN(cfg SpanMetricTopNSettings) {
	n := NormalizeSpanMetricTopNSettings(cfg)
	spanMetricTopNLive.Store(&n)
}

// CurrentSpanMetricTopN — canlı değer (hiç yüklenmediyse varsayılan).
func CurrentSpanMetricTopN() SpanMetricTopNSettings {
	if p := spanMetricTopNLive.Load(); p != nil {
		return *p
	}
	return DefaultSpanMetricTopNSettings()
}

// SpanMetricTopNKeyTag — SAF: önbellek anahtarı soneki. Kapalıyken boş
// (anahtar bugünkünün aynısı); açıkken eşiği taşır (v0.5.187: anahtar cevabı
// değiştiren her girdiyi hash'ler).
func SpanMetricTopNKeyTag(cfg SpanMetricTopNSettings) string {
	if !cfg.Exact {
		return ""
	}
	return ":tn1-" + strconv.Itoa(cfg.MinCalls)
}

type spanMetricTopNBlob struct {
	Exact    *bool `json:"exact"`
	MinCalls *int  `json:"minCalls"`
}

// GetSpanMetricTopNSetting — KAYITLI değer. Anahtar yok/bozuk → varsayılan;
// okuma hatası err döner (çağıran canlı değeri KORUR — kapatılmış anahtar
// geçici bir okuma hatasıyla yeniden açılmasın).
func (s *Store) GetSpanMetricTopNSetting(ctx context.Context) (SpanMetricTopNSettings, error) {
	d := DefaultSpanMetricTopNSettings()
	raw, err := s.GetSetting(ctx, spanMetricTopNKey)
	if err != nil {
		return d, err
	}
	if len(raw) == 0 {
		return d, nil
	}
	var b spanMetricTopNBlob
	if json.Unmarshal(raw, &b) != nil {
		return d, nil
	}
	if b.Exact != nil {
		d.Exact = *b.Exact
	}
	if b.MinCalls != nil {
		d.MinCalls = *b.MinCalls
	}
	return NormalizeSpanMetricTopNSettings(d), nil
}

// SaveSpanMetricTopNSetting — system_settings'e yazar. Yeni şema YOK.
func (s *Store) SaveSpanMetricTopNSetting(ctx context.Context, cfg SpanMetricTopNSettings) error {
	raw, err := json.Marshal(NormalizeSpanMetricTopNSettings(cfg))
	if err != nil {
		return err
	}
	return s.PutSetting(ctx, spanMetricTopNKey, raw)
}
