package devops

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/stackparse"
)

// project_lookup_test.go — proje adının koleksiyon depo listesinden çözümü
// (v0.10.2538, operatör-raporlu: başka bir DevOps projesindeki servislerde
// zincir "proje adı çözülemedi" duvarında duruyordu).

func TestProjectsForRepo(t *testing.T) {
	repos := []collectionRepo{
		{Name: "team-app-bff", Project: "Team Space"},
		{Name: "Team.App.Bff", Project: "Archive"},
		{Name: "shared-lib", Project: "Platform"},
		{Name: "shared-lib", Project: "Team Space"},
		{Name: "Billing-Core", Project: "Payments"},
	}
	cases := []struct {
		name, repo string
		want       []string
		rung       string
	}{
		{"birebir ad tek projede; ayraç-farklı adaş sayılmaz", "team-app-bff", []string{"Team Space"}, RepoRungExact},
		{"yalnız harf yazımı farklı", "billing-core", []string{"Payments"}, RepoRungFold},
		{"ayraçlar soyulunca tutar", "billing_core", []string{"Payments"}, RepoRungLoose},
		{"aynı ad iki projede: ikisi de döner, sıralı", "shared-lib", []string{"Platform", "Team Space"}, RepoRungExact},
		{"yok", "unknown-service", nil, ""},
		{"boş ad", "  ", nil, ""},
	}
	for _, c := range cases {
		got, rung := projectsForRepo(c.repo, repos)
		if strings.Join(got, "|") != strings.Join(c.want, "|") || rung != c.rung {
			t.Errorf("%s: projectsForRepo(%q) = %v / %q, istenen %v / %q", c.name, c.repo, got, rung, c.want, c.rung)
		}
	}
}

func TestCollectionLookupNote(t *testing.T) {
	if got := collectionLookupNote("a-repo", nil, false, nil); got != "koleksiyonun depo listesinde 'a-repo' adlı depo yok" {
		t.Errorf("yok cümlesi: %q", got)
	}
	if got := collectionLookupNote("a-repo", nil, true, nil); !strings.Contains(got, "kesildi") {
		t.Errorf("kesik liste söylenmeli: %q", got)
	}
	got := collectionLookupNote("a-repo", []string{"A", "B", "C", "D", "E", "F"}, false, nil)
	for _, want := range []string{"birden çok projede", "A, B, C, D", "2 proje daha", "proje bileşeniyle"} {
		if !strings.Contains(got, want) {
			t.Errorf("belirsizlik cümlesi %q içermeli: %q", want, got)
		}
	}
	if got := collectionLookupNote("a-repo", nil, false, errors.New("http 403: forbidden\nayrıntı")); got != "koleksiyon depo listesi okunamadı (http 403: forbidden)" {
		t.Errorf("hata cümlesi: %q", got)
	}
}

// Depo başka bir projede ve servis adı o projeyi anlatan önek taşımıyor:
// proje koleksiyon listesinden bulunur, zincir branş ve ağaca kadar yürür.
func TestResolveDryRunProjectFromCollection(t *testing.T) {
	f := newFakeTFS(t)
	f.tree = []string{"/README.md"}
	f.collectionRepos = []collectionRepo{
		{Name: "other-service", Project: "Payments"},
		{Name: "team-app-bff", Project: "Team Space"},
	}
	cfg := f.settings()
	cfg.Project = ""
	svc := New()
	svc.Configure(cfg)

	res := svc.ResolveDryRun(context.Background(), "team-app-bff-prod", PinRead{})

	if !res.OK {
		t.Fatalf("OK=false: %+v", res.Steps)
	}
	wantSteps(t, res, DryRunStepConnection, DryRunStepPin, DryRunStepRepo,
		DryRunStepProject, DryRunStepBranch, DryRunStepTree)
	if res.Repo != "team-app-bff" || res.Project != "Team Space" {
		t.Fatalf("Repo=%q Project=%q, istenen team-app-bff / Team Space", res.Repo, res.Project)
	}
	st, _ := stepByKey(res, DryRunStepProject)
	if !strings.Contains(st.Detail, "Team Space") || !strings.Contains(st.Detail, "koleksiyon depo listesi") {
		t.Errorf("proje adımı kaynağı söylemeli: %q", st.Detail)
	}
	// Boşluklu proje adı URL'de kaçışlı gider.
	if !f.sawPathContaining("/DefaultCollection/Team Space/_apis/git/repositories/team-app-bff") {
		t.Errorf("zincir bulunan projeyle yürümedi: %v", f.seen)
	}

	// İkinci çözüm listeyi yeniden çekmez (10 dk cache).
	first := f.hits["list"]
	_ = svc.ResolveDryRun(context.Background(), "team-app-bff-prod", PinRead{})
	if first != 1 || f.hits["list"] != first {
		t.Errorf("koleksiyon listesi %d → %d kez çekildi, istenen 1 → 1", first, f.hits["list"])
	}
}

// Aynı adlı depo iki projede: seçim yapılmaz, cümle projeleri sayar.
func TestResolveDryRunProjectAmbiguousInCollection(t *testing.T) {
	f := newFakeTFS(t)
	f.collectionRepos = []collectionRepo{
		{Name: "team-app-bff", Project: "Team Space"},
		{Name: "team-app-bff", Project: "Archive"},
	}
	cfg := f.settings()
	cfg.Project = ""
	svc := New()
	svc.Configure(cfg)

	res := svc.ResolveDryRun(context.Background(), "team-app-bff-prod", PinRead{})

	if res.OK {
		t.Fatal("OK=true, oysa depo iki projede var")
	}
	last := lastStep(t, res)
	if last.Key != DryRunStepProject || last.OK {
		t.Fatalf("zincir proje adımında kırmızı durmalıydı: %+v", last)
	}
	for _, want := range []string{"birden çok projede", "Archive, Team Space"} {
		if !strings.Contains(last.Detail, want) {
			t.Errorf("cümle %q içermeli: %q", want, last.Detail)
		}
	}
	if f.hits["refs"] != 0 {
		t.Errorf("belirsiz projeye rağmen %d refs isteği çıktı", f.hits["refs"])
	}
}

// Canlı çekim de aynı yoldan: proje koleksiyondan bulunur ve kod gelir.
func TestFetchCodeProjectFromCollection(t *testing.T) {
	f := newFakeTFS(t)
	const path = "/src/main/java/com/example/a/A.java"
	f.tree = []string{path}
	f.files[path] = javaFile("com.example.a", "A", 40, 12)
	f.collectionRepos = []collectionRepo{{Name: "team-app-bff", Project: "Team Space"}}
	cfg := f.settings()
	cfg.Project = ""
	svc := New()
	svc.Configure(cfg)

	res := ResolveRepo("team-app-bff-prod", "", svc.ResolveConfig())
	cc := svc.FetchCode(context.Background(), res.Repo, res.Project,
		stackparse.ParseJava("\tat com.example.a.A.b(A.java:12)\n"), nil, nil)

	if cc.Empty() {
		t.Fatalf("kod gelmedi: %s", cc.Reason)
	}
	if f.hits["search"] != 0 {
		t.Errorf("proje listeden bulunduğu hâlde organizasyon araması koştu (%d)", f.hits["search"])
	}
}

// Ayarlar'da Project doluyken koleksiyon listesi HİÇ çekilmez.
func TestResolveProjectHappyPathNoListing(t *testing.T) {
	f := newFakeTFS(t)
	f.collectionRepos = []collectionRepo{{Name: "core-service", Project: "Elsewhere"}}
	svc := New()
	svc.Configure(f.settings())
	cfg := svc.CurrentSettings()

	project, source, dead := svc.resolveProject(context.Background(), svc.clientFor(false), cfg, ProjectHint{}, "core-service")
	if project != "Payments" || source != ProjectSourceSettings || dead != "" {
		t.Fatalf("project=%q source=%q dead=%q, istenen Payments / settings", project, source, dead)
	}
	if len(f.seen) != 0 {
		t.Errorf("mutlu yolda istek çıktı: %v", f.seen)
	}
}
