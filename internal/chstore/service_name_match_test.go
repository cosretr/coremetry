package chstore

import (
	"reflect"
	"testing"
)

func TestServiceNameFuzzyPattern(t *testing.T) {
	for q, want := range map[string]string{
		"abc": "*a*b*c*", "shp bff": "*s*h*p*b*f*f*",
		"ab": "", " a b ": "", "": "", "sh*p": "", "sh?p": "",
	} {
		if got := ServiceNameFuzzyPattern(q); got != want {
			t.Errorf("%q → %q, beklenen %q", q, got, want)
		}
	}
	long := make([]byte, serviceFuzzyMaxRunes+1)
	for i := range long {
		long[i] = 'a'
	}
	if got := ServiceNameFuzzyPattern(string(long)); got != "" {
		t.Errorf("çok uzun sorgu: %q", got)
	}
}

func TestServiceNameCond(t *testing.T) {
	cases := []struct{ in, cond, arg string }{
		{"overview", "positionCaseInsensitive(service_name, ?) > 0", "overview"},
		{"shop_a", "positionCaseInsensitive(service_name, ?) > 0", "shop_a"},
		{"shop*", "service_name ILIKE ?", "shop%"},
		{"s?op_a*", "service_name ILIKE ?", `s_op\_a%`},
		{"*o*v*", "service_name ILIKE ?", "%o%v%"},
	}
	for _, c := range cases {
		if cond, arg := serviceNameCond(c.in); cond != c.cond || arg != c.arg {
			t.Errorf("%q → %q / %v", c.in, cond, arg)
		}
	}
}

func TestSortServiceNamesByFuzzy(t *testing.T) {
	names := []string{"shop-overview-bff", "s-h-o-p-long-bff-x", "Shop-BFF", "ship-bff"}
	SortServiceNamesByFuzzy(names, "shpbff")
	if want := []string{"Shop-BFF", "ship-bff", "s-h-o-p-long-bff-x", "shop-overview-bff"}; !reflect.DeepEqual(names, want) {
		t.Errorf("sıra: %v", names)
	}
}
