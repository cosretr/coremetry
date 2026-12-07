package api

import (
	"net/url"
	"reflect"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestServicesTechParse(t *testing.T) {
	q := url.Values{"tech": {" Java,dotnet,,java ,PYTHON"}}
	if got := servicesTech(q); !reflect.DeepEqual(got, []string{"dotnet", "java", "python"}) {
		t.Fatalf("servicesTech = %v", got)
	}
	if servicesTechKey(url.Values{}) != "" {
		t.Fatal("süzgeçsiz anahtar eki boş olmalı")
	}
	if servicesTechKey(q) != ":tech=dotnet,java,python" {
		t.Fatalf("anahtar = %q", servicesTechKey(q))
	}
}

func TestTechAllowlist(t *testing.T) {
	rts := map[string]chstore.ServiceRuntime{
		"kasa-api": {Language: "java"}, "odeme-api": {Language: "dotnet"},
		"rapor-job": {Language: "python"}, "gw": {Language: "go"},
	}
	if got := techAllowlist(rts, []string{"dotnet", "java"}, nil, false); !reflect.DeepEqual(got, []string{"kasa-api", "odeme-api"}) {
		t.Fatalf("filo = %v", got)
	}
	// Takım listesiyle kesişim; rozeti olmayan servis düşer.
	got := techAllowlist(rts, []string{"java"}, []string{"kasa-api", "gw", "bilinmeyen"}, true)
	if !reflect.DeepEqual(got, []string{"kasa-api"}) {
		t.Fatalf("kesişim = %v", got)
	}
	if got := techAllowlist(rts, []string{"rust"}, nil, false); len(got) != 0 {
		t.Fatalf("eşleşmeyen dil boş liste vermeli: %v", got)
	}
}
