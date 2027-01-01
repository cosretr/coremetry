package problemengine

import (
	"slices"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
)

// ResolveTarget — SAF: istemci ölçüsündeki ham hedef (server.address,
// db.namespace, topic …) çağrılan varlıklardan hangisi. Kesin eşitlik: varlık
// adı, "@" sonrası örnek adı ya da port'suz host. n uyan varlık sayısıdır;
// yalnız n == 1 iken id doludur (belirsiz hedef tahmin edilmez).
//
// Hiçbiri uymazsa dış adres ↔ servis eşlemesi denenir: çağrı kenarı servis adıyla
// yazılır (chstore/entity_calls.go), istemci ölçüsü ise "<servis>.<alan adı>" der.
// Eşlenmezse çağrılan servisin arızası ile adresin arızası iki Problem olurdu.
func ResolveTarget(targetRaw string, callees []string) (id string, n int) {
	if targetRaw == "" {
		return "", 0
	}
	seen := map[string]bool{}
	for _, c := range callees {
		if !seen[c] && targetMatches(targetRaw, c) {
			seen[c] = true
			id = c
			n++
		}
	}
	if n == 0 {
		names := chstore.NewServiceNameSet()
		for _, c := range callees {
			if name, ok := strings.CutPrefix(c, "svc:"); ok {
				names.Add(name)
			}
		}
		if name, ok := names.ResolveExtPeer(targetRaw); ok {
			return entity.ServiceID(name), 1
		}
	}
	if n != 1 {
		return "", n
	}
	return id, 1
}

// targetMatches — kural emsali evaluator depTargetMatches.
func targetMatches(target, calleeID string) bool {
	if target == calleeID {
		return true
	}
	name := calleeID
	if ref, ok := entity.ParseID(calleeID); ok {
		name = ref.Name
	}
	names := []string{name}
	if _, inst, ok := strings.Cut(name, "@"); ok {
		names = append(names, inst)
	}
	for _, c := range slices.Clone(names) {
		names = append(names, noPort(c))
	}
	return slices.Contains(names, target) || slices.Contains(names, noPort(target))
}

func noPort(s string) string {
	if h, _, ok := strings.Cut(s, ":"); ok && h != "" {
		return h
	}
	return s
}
