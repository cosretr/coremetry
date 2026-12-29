package vmetrics

import (
	"strings"
	"testing"
	"time"
)

func TestIISPoolQuery(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	for _, c := range []struct {
		hosts, pools []string
		must, not    []string
	}{
		{[]string{"web-01"}, nil, []string{"iis_application_pool_state", "by (host_name, iis_application_pool)", `host_name="web-01"`, "[900s]"}, []string{"Demo"}},
		{nil, []string{"Demo Web"}, []string{`iis_application_pool="Demo Web"`}, []string{`host_name=`}},
	} {
		e, err := buildLatest(LatestQuery{Filter: iisPoolFilter(now, 15*time.Minute, c.hosts, c.pools)}, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range c.must {
			if !strings.Contains(e, m) {
				t.Errorf("%q yok: %s", m, e)
			}
		}
		for _, m := range c.not {
			if strings.Contains(e, m) {
				t.Errorf("%q var: %s", m, e)
			}
		}
	}
	for state, up := range map[int]bool{1: false, 2: true, 3: true, 4: false, 5: false, 6: false, 7: false} {
		if IISPoolUp(state) != up {
			t.Errorf("durum %d", state)
		}
	}
}
