package agentpkg

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// İmajdaki arşivi yazan araç (Dockerfile, agent-builder) ile Find aynı biçimi
// konuşur. COREMETRY_TEST_AGENT_EXE verilirse gerçek exe ile denenir.
func TestImageArchive(t *testing.T) {
	dir := t.TempDir()
	exe, archive := filepath.Join(dir, "in.exe"), filepath.Join(dir, "coremetry-agent.zip")
	want := bytes.Repeat([]byte("MZ-ajan "), 1000)
	if p := os.Getenv("COREMETRY_TEST_AGENT_EXE"); p != "" {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		want = b
	}
	if err := os.WriteFile(exe, want, 0o600); err != nil {
		t.Fatal(err)
	}
	c := exec.Command("go", "run", "./cmd/agentzip", exe, archive)
	c.Dir = "../../../hostagent"
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	z, err := zip.OpenReader(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = z.Close() }()
	f, err := Find(&z.Reader)
	if err != nil {
		t.Fatal(err)
	}
	r, err := f.Open()
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(r)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("içerik farklı: %d bayt, beklenen %d (%v)", len(got), len(want), err)
	}
	t.Logf("exe %d bayt, arşiv girdisi %d bayt", f.UncompressedSize64, f.CompressedSize64)
}

// İmajdaki ajan, sürüm sayfasına yüklenen exe ile aynı bayraklarla derlenir.
func TestImageBuildsPublishedAgent(t *testing.T) {
	for _, p := range []string{"../../../Dockerfile", "../../../.github/workflows/release.yml"} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		s := strings.Join(strings.Fields(strings.ReplaceAll(string(b), "\\\n", " ")), " ")
		for _, want := range []string{
			`go build -trimpath -tags dotnetauto,javaauto -ldflags "-s -w -X github.com/cilcenk/coremetry/hostagent/internal/app.Version=${`,
			"scripts/fetch-dotnet-auto.sh",
			"scripts/fetch-java-auto.sh",
		} {
			if !strings.Contains(s, want) {
				t.Errorf("%s: %q yok", p, want)
			}
		}
	}
}
