//go:build chsmoke

package chstore

// Span paneli profil araması gerçek ClickHouse'ta: toplu yazım, pod süzgeci,
// yalnız cpu toplanması.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestCHSmokeSpanProfiles(t *testing.T) {
	st := smokeStore(t)
	ctx := context.Background()
	svc := fmt.Sprintf("prof-%d", time.Now().UnixNano())
	at := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	var ps []*Profile
	for _, r := range [][3]string{{"a-cpu", "Pod-A.ornek.local", "cpu"}, {"a-alloc", "Pod-A.ornek.local", "alloc"}, {"b-cpu", "pod-b", "cpu"}, {"adsiz-cpu", "", "cpu"}} {
		ps = append(ps, &Profile{ProfileID: r[0], ServiceName: svc, HostName: r[1], ProfileType: r[2], StartTime: at, DurationNs: 10e9,
			PprofData: []byte("x"), SampleCount: 1, LabelsKeys: []string{"env"}, LabelsValues: []string{"test"}})
	}
	if err := st.InsertProfiles(ctx, ps); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		hosts     []string
		list, cpu string
	}{
		{nil, "a-alloc a-cpu adsiz-cpu b-cpu", "a-cpu adsiz-cpu b-cpu"},
		{[]string{"pod-a"}, "a-alloc a-cpu adsiz-cpu", "a-cpu adsiz-cpu"},
		{[]string{"baska", "pod-b"}, "adsiz-cpu b-cpu", "adsiz-cpu b-cpu"},
	} {
		rows, err := st.FindProfilesForSpan(ctx, svc, at.Add(time.Second), at.Add(2*time.Second), c.hosts)
		if err != nil {
			t.Fatal(err)
		}
		var list, cpu []string
		for _, r := range rows {
			list = append(list, r.ProfileID)
		}
		if err := st.IterateProfilesForSpan(ctx, svc, at.Add(time.Second), at.Add(2*time.Second), c.hosts, func(p ProfilePayload) error {
			cpu = append(cpu, p.ProfileID)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		sort.Strings(list)
		sort.Strings(cpu)
		if got := strings.Join(list, " "); got != c.list {
			t.Errorf("%v liste: %s, beklenen %s", c.hosts, got, c.list)
		}
		if got := strings.Join(cpu, " "); got != c.cpu {
			t.Errorf("%v toplanan: %s, beklenen %s", c.hosts, got, c.cpu)
		}
	}
}
