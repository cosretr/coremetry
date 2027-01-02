package mcptools

// service_places.go — "hangi cluster ve namespace'lerde servislerimiz var":
// list_services, sohbet işaretiyle cluster × namespace dökümünü verir. Şemaya
// argüman eklenmez; dış MCP istemcisinde işaret yoktur.

import (
	"context"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// servicePlacesMaxWindow — okuma en çok bir günü tarar.
const servicePlacesMaxWindow = 24 * time.Hour

const unknownPlaceTR = "(bilinmiyor)"

type servicePlacesKey struct{}

func WithServicePlaces(ctx context.Context) context.Context {
	return context.WithValue(ctx, servicePlacesKey{}, true)
}

func servicePlacesOn(ctx context.Context) bool {
	on, _ := ctx.Value(servicePlacesKey{}).(bool)
	return on && ChatReadsOn(ctx)
}

func readServicePlaces(ctx context.Context, d Deps, from, to time.Time) (any, error) {
	if to.Sub(from) > servicePlacesMaxWindow {
		from = to.Add(-servicePlacesMaxWindow)
	}
	rows, truncated, err := d.Store.ServicePlaces(ctx, from, to)
	if err != nil {
		return nil, err
	}
	b := servicePlacesBody(rows, truncated)
	b["window_s"] = int(to.Sub(from).Seconds())
	return b, nil
}

// servicePlacesBody — SAF: tablo hazır gelir, model sayı toplamaz.
func servicePlacesBody(rows []chstore.ServicePlace, truncated bool) map[string]any {
	or := func(s string) string {
		if s == "" {
			return unknownPlaceTR
		}
		return s
	}
	places, clusters := make([]map[string]any, 0, len(rows)), map[string]bool{}
	for _, r := range rows {
		if r.Cluster != "" {
			clusters[r.Cluster] = true
		}
		places = append(places, map[string]any{"cluster": or(r.Cluster), "namespace": or(r.Namespace), "services": r.Services, "examples": r.Names})
	}
	note := "services: o namespace'te bu pencerede trace gönderen farklı servis sayısı; examples yalnız örnek adlardır, tam liste değildir. Bir servis birden çok satırda sayılabilir, satırları toplama. " +
		unknownPlaceTR + ": telemetride o bilgi yok. Ortam süzgeci uygulanmadı."
	if truncated {
		note += " Liste kesik: en çok servisi olan satırlar."
	}
	if len(rows) == 0 {
		note = "Bu pencerede yer bilgisi taşıyan servis kaydı yok; cluster ya da servis yok demek değildir."
	}
	return map[string]any{"places": places, "place_count": len(places), "cluster_count": len(clusters), "truncated": truncated, "note": note}
}
