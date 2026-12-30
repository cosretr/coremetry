//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// Özet okuması gerçek ClickHouse'ta: n, medyan ve MAD Go'daki tanımla aynıdır
// (çift sayıda örnekte ortadaki ikinin ortalaması), 300 sn'ye normalize edilir;
// tazelik kalıbı yalnız kendi parçalarını, MinSamples kısa seriyi düşürür.
// MLBaseline'ın SkipPrefix'i de aynı satırlarla denenir.
func TestCHSmokeReadsMLStats(t *testing.T) {
	st := smokeStore(t)
	ctx := context.Background()
	svc := fmt.Sprintf("smoke-mlstats-%d", time.Now().UnixNano())
	day := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -1)
	at := day.Add(10 * time.Hour)
	const lat, errs, short, other = "dep|db|a|p95", "dep|db|a|err_ratio", "dep|db|b|p95", "count"
	var rows []MLSeriesRow
	add := func(part string, vals ...float64) {
		for i, v := range vals {
			rows = append(rows, MLSeriesRow{Signal: MLSignalTrace, Service: svc, Part: part, Bucket: at.Add(time.Duration(i) * 10 * time.Minute), BucketSec: 600, Count: v})
		}
	}
	add(lat, 20, 2, 8, 4) // 300 sn'ye: 10 1 4 2 → medyan 3, sapmalar 7 2 1 1 → MAD 1,5
	add(errs, 0, 0, 2, 4) // Since üçüncü kova: 1 2 → medyan 1,5, MAD 0,5
	add(short, 6)
	add(other, 2, 4)
	if err := st.InsertMLSeries(ctx, rows); err != nil {
		t.Fatal(err)
	}
	base := MLBaselineRequest{Signal: MLSignalTrace, Dates: []string{day.Format("2006-01-02")}, HourFrom: 9, HourTo: 11, TargetSec: 300, TZ: "UTC"}
	got, err := st.MLStats(ctx, MLStatsRequest{MLBaselineRequest: base, PartPrefix: "dep|", MinSamples: 2,
		Match: []MLFreshMatch{{Prefix: "dep|db|", Suffix: "|err_ratio", Since: at.Add(20 * time.Minute)}}})
	if err != nil {
		t.Fatal(err)
	}
	for part, want := range map[string]MLSeriesStat{lat: {4, 3, 1.5}, errs: {2, 1.5, 0.5}, short: {}, other: {}} {
		if g := got[MLSeriesKey(svc, part)]; g != want {
			t.Errorf("%s: %+v, beklenen %+v", part, g, want)
		}
	}

	base.SkipPrefix = "dep|"
	raw, err := st.MLBaseline(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw[MLSeriesKey(svc, other)]) != 2 || len(raw[MLSeriesKey(svc, lat)]) != 0 {
		t.Errorf("SkipPrefix: %v", raw)
	}
}
