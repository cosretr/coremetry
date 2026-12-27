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

	// Eşit yayılım: her dilimden en çok pay kadar, toplam sayı eksiksiz.
	spread := svc + "-spread"
	ps = nil
	for i := range 40 {
		ps = append(ps, &Profile{ProfileID: fmt.Sprintf("%s-%02d", spread, i), ServiceName: spread, ProfileType: "cpu", StartTime: at.Add(-time.Duration(i) * time.Second), PprofData: []byte("x")})
	}
	if err := st.InsertProfiles(ctx, ps); err != nil {
		t.Fatal(err)
	}
	f := ProfileFilter{Service: spread, ProfileType: "cpu", From: at.Add(-40 * time.Second), To: at, Limit: 8}
	ids, total, err := st.SpreadProfileIDs(ctx, f, 4)
	if err != nil || total != 40 || len(ids) < 8 || len(ids) > 10 {
		t.Fatalf("%v: %d kimlik, toplam %d", err, len(ids), total)
	}
	if oldest := ids[len(ids)-1]; oldest < spread+"-25" {
		t.Errorf("yayılmadı, en eski seçilen %s", oldest)
	}
	n := 0
	if err := st.IterateProfilesByID(ctx, f, ids, func(ProfilePayload) error { n++; return nil }); err != nil || n != len(ids) {
		t.Errorf("%v: %d gövde, %d kimlik", err, n, len(ids))
	}
}
