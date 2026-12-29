package devops

import (
	"reflect"
	"testing"
)

// 2026-12-29, operatör: servis "<proje>-<depo>-prod", sunucudaki depo önsüz.
func TestProjectsByNamePrefix(t *testing.T) {
	repos := []collectionRepo{{Name: "orders-api", Project: "SHOP"}, {Name: "Billing.Core", Project: "SHOP"}, {Name: "orders-api", Project: "OTHER"}}
	for repo, want := range map[string][]string{
		"shop-orders-api":     {"SHOP"},
		"shop-orders-api-dev": {"SHOP"},
		"shop-billing-core":   {"SHOP"},
		"shopping-orders-api": nil, // önek projenin adı değil
		"pay-orders-api":      nil,
		"shop-unknown":        nil,
		"shop-":               nil,
		"shop":                nil,
	} {
		if got := projectsByNamePrefix(repo, repos); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, istenen %v", repo, got, want)
		}
	}
}
