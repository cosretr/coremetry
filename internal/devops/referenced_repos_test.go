package devops

import (
	"reflect"
	"testing"
)

func TestRefRepoName(t *testing.T) {
	cases := map[string]string{
		"com.bank:bank-common":                 "bank-common",
		"com.bank:bank-common:1.7.2":           "bank-common",
		"example.org/platform/payments-lib":    "payments-lib",
		"example.org/platform/payments-lib/v3": "payments-lib",
		"@acme/ui-kit":                         "ui-kit",
		"left-pad":                             "left-pad",
		"":                                     "",
		"@scope":                               "",
		"g:":                                   "",
		"com.bank:bad name":                    "",
	}
	for in, want := range cases {
		if got := RefRepoName(in); got != want {
			t.Errorf("RefRepoName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMatchReferencedRepos(t *testing.T) {
	repos := []RepoRef{
		{"ledger-service", "demo"}, {"bank-common", "demo"}, {"Bank-Utils", "demo"},
		{"shared-x", "demo"}, {"shared-x", "other"}, {"only-other", "other"},
	}
	cands := []RefCandidate{
		{"bank-common", "com.bank:bank-common"},
		{"bank-utils", "com.bank:bank-utils"},         // harf farkı: kabul
		{"bankcommon", "com.bank:bankcommon"},         // ayraç farkı: bulanık DEĞİL → yok
		{"ledger-service", "com.bank:ledger-service"}, // temel depo: düşer
		{"shared-x", "com.bank:shared-x"},
		{"only-other", "com.bank:only-other"},
		{"bank-common", "dup"},
	}
	got := MatchReferencedRepos(cands, repos, "demo", "ledger-service")
	want := []ReferencedRepo{
		{Repo: "bank-common", Project: "demo", Coord: "com.bank:bank-common"},
		{Repo: "Bank-Utils", Project: "demo", Coord: "com.bank:bank-utils"},
		{Repo: "shared-x", Project: "demo", Coord: "com.bank:shared-x"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("project demo:\n got %+v\nwant %+v", got, want)
	}
	// Proje bilinmiyorsa: iki projede aynı ad → seçilmez; tek projedeki açılır.
	got = MatchReferencedRepos([]RefCandidate{{"shared-x", "a"}, {"only-other", "b"}}, repos, "", "")
	if len(got) != 1 || got[0].Repo != "only-other" || got[0].Project != "other" {
		t.Fatalf("no project: %+v", got)
	}
}

func TestRefCandidatesFromOverview(t *testing.T) {
	ov := RepoOverview{DepFiles: []DepFile{{Deps: []Dep{{Name: "com.bank:bank-common"}, {Name: "org.x:bank-common"}, {Name: "net.devh:grpc-server"}}}}}
	got := RefCandidatesFromOverview(ov)
	if len(got) != 2 || got[0].Name != "bank-common" || got[0].Coord != "com.bank:bank-common" || got[1].Name != "grpc-server" {
		t.Fatalf("%+v", got)
	}
}
