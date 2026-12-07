package chstore

import "testing"

func TestEffectiveLanguage(t *testing.T) {
	for _, c := range []struct{ lang, name, desc, want string }{
		{"java", ".NET", "", "java"}, // dil alanı varsa o kazanır
		{"", ".NET", "", "dotnet"},
		{"", ".NET Framework", "", "dotnet"},
		{"", "", ".NET 8.0.4", "dotnet"},
		{"", "OpenJDK Runtime Environment", "", "java"},
		{"", "Java(TM) SE Runtime Environment", "", "java"},
		{"", "CPython", "", "python"},
		{"", "nodejs", "", "nodejs"},
		{"", "go", "", "go"},
		{"", "", "go version go1.22.5 linux/amd64", "go"},
		{"", "erlang", "", ""},
		{"", "", "", ""},
		{" DotNet ", "", "", "dotnet"},
	} {
		if got := effectiveLanguage(c.lang, c.name, c.desc); got != c.want {
			t.Errorf("(%q,%q,%q) = %q, want %q", c.lang, c.name, c.desc, got, c.want)
		}
	}
}
