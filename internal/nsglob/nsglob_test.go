package nsglob

import (
	"regexp"
	"testing"
)

func TestMatchAndRegexAgree(t *testing.T) {
	names := []string{"chatbot", "chat-sre", "team-chat", "shop", "chat", "a.b", "axb", "aXa"}
	cases := map[string][]string{
		"*chat*": {"chatbot", "chat-sre", "team-chat", "chat"},
		"chat*":  {"chatbot", "chat-sre", "chat"},
		"*chat":  {"team-chat", "chat"},
		"CHAT*":  {"chatbot", "chat-sre", "chat"},
		"chat":   {"chat"},
		"c*-s*e": {"chat-sre"},
		"a.b*":   {"a.b"},
		"chat*t": {"chatbot"},
		"chat*x": {},
	}
	for pat, want := range cases {
		in := map[string]bool{}
		for _, w := range want {
			in[w] = true
		}
		re := regexp.MustCompile("^(?:" + Regex(pat) + ")$")
		for _, n := range names {
			if got := Match(pat, n); got != in[n] {
				t.Errorf("Match(%q, %q) = %v", pat, n, got)
			}
			if got := re.MatchString(n); got != in[n] {
				t.Errorf("Regex(%q) %q = %v", pat, n, got)
			}
		}
	}
	if !Match("", "x") {
		t.Error("boş süzgeç her şeyi seçer")
	}
}

func TestValid(t *testing.T) {
	for s, want := range map[string]bool{"": true, "a": true, "*": false, "*a*": false, "*ab*": true, "**": false} {
		if Valid(s) != want {
			t.Errorf("Valid(%q) = %v", s, !want)
		}
	}
}
