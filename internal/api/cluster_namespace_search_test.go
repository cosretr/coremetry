package api

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/cilcenk/coremetry/internal/entity"
)

func nsView(spanOnly bool, podInfo int, pods ...string) *entity.LiveView {
	v := &entity.LiveView{SpanOnly: spanOnly, KSM: &entity.LiveKSM{PodInfo: podInfo}}
	for i, ns := range pods {
		v.Pods = append(v.Pods, entity.LivePod{Namespace: ns, Name: fmt.Sprintf("p-%d", i)})
	}
	return v
}

func TestSearchNamespaces(t *testing.T) {
	all := func(string) bool { return true }
	res := searchNamespaces(nsSearchPattern(" Chat "), []nsSearchCluster{
		{name: "prod-b", view: nsView(false, 3, "chat-sre", "shop"), allow: all},
		{name: "prod-a", view: nsView(false, 5, "chat-sre", "chat-sre", "team-chat", "chat-bot", ""), allow: all},
		{name: "kapali", view: nil, allow: all},
		{name: "yalniz-span", view: nsView(true, 0, "chat-x"), allow: all},
		{name: "suzgecli", view: nsView(false, 2, "chat-gizli", "chat-acik"), allow: func(ns string) bool { return ns == "chat-acik" }},
	})
	want := []nsSearchRow{
		{"suzgecli", "chat-acik", 1}, {"prod-a", "chat-bot", 1}, {"prod-a", "chat-sre", 2}, {"prod-b", "chat-sre", 1},
		{"yalniz-span", "chat-x", 1}, {"prod-a", "team-chat", 1},
	}
	if !reflect.DeepEqual(res.Rows, want) || res.Total != len(want) {
		t.Fatalf("rows = %+v (total %d)", res.Rows, res.Total)
	}
	if !reflect.DeepEqual(res.Unread, []string{"kapali", "yalniz-span"}) {
		t.Fatalf("unread = %v", res.Unread)
	}
}

func TestSearchNamespacesCap(t *testing.T) {
	var ns []string
	for i := range nsSearchLimit + 7 {
		ns = append(ns, fmt.Sprintf("chat-%03d", i))
	}
	res := searchNamespaces("*chat*", []nsSearchCluster{{name: "prod-a", view: nsView(false, 9, ns...), allow: func(string) bool { return true }}})
	if len(res.Rows) != nsSearchLimit || res.Total != nsSearchLimit+7 {
		t.Fatalf("rows=%d total=%d", len(res.Rows), res.Total)
	}
}

func TestNsSearchKeyDistinct(t *testing.T) {
	seen := map[string]bool{}
	for _, k := range []string{nsSearchKey("d1", "*a*"), nsSearchKey("d1", "*b*"), nsSearchKey("d2", "*a*"), nsSearchKey("d1*", "a*")} {
		if seen[k] {
			t.Fatalf("çakışan anahtar %s", k)
		}
		seen[k] = true
	}
}
