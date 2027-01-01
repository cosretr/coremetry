package api

// chat_near_service.go — service_health'e yazılan ad katalogda yoksa en yakın
// servis okunur ("checkout api", "chekout-api"). Tek güçlü aday yoksa ad
// değişmez, adaylar modele söylenir.

import (
	"strings"

	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

const nearServiceMax = 3

// nearService — SAF: (kullanılacak ad, modele not). Ad katalogdaysa ya da
// yakını yoksa aynen döner.
func nearService(name string, catalog []string) (string, string) {
	name = strings.TrimSpace(name)
	if name == "" || len(catalog) == 0 {
		return name, ""
	}
	if c := canonicalIn(catalog, name); c != "" {
		return c, ""
	}
	// Boşluk / alt çizgi yazımı adın kendisidir.
	norm := func(s string) string {
		return strings.NewReplacer(" ", "-", "_", "-", ".", "-").Replace(strings.ToLower(s))
	}
	var same, near []string
	for _, s := range catalog {
		if norm(s) == norm(name) {
			same = append(same, s)
		}
	}
	if len(same) != 1 {
		for _, c := range mcptools.ResolveEntities(name, mcptools.EntityCatalogIndex{Services: catalog}, nearServiceMax+1) {
			if c.Kind == entity.TypeService && c.Score >= 50 {
				near = append(near, c.Name)
			}
		}
		if len(near) == 1 {
			same = near
		}
	}
	if len(same) == 1 {
		return same[0], "\"" + name + "\" adında servis yok; en yakın ad " + same[0] + " okundu. Cevapta bunu bir kez söyle."
	}
	if len(near) > 0 {
		return name, "\"" + name + "\" adında servis yok; yakın adlar: " + strings.Join(near[:min(len(near), nearServiceMax)], ", ") + ". Hangisi olduğunu sor."
	}
	return name, ""
}
