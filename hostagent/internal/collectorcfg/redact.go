package collectorcfg

import (
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// redacted replaces a secret in what the agent reports.
const redacted = "[redacted]"

// userinfoRE — credentials inside a URL (scheme://user:pw@host).
var userinfoRE = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)[^/@\s"']+@`)

// tokenRE — a Coremetry agent token or a bearer value in free text.
var tokenRE = regexp.MustCompile(`cma_[A-Za-z0-9_-]+|(?i:bearer\s+)[A-Za-z0-9._~+/=-]+`)

// RedactText removes credentials from free text (error messages).
func RedactText(s string) string {
	return tokenRE.ReplaceAllString(userinfoRE.ReplaceAllString(s, "${1}"+redacted+"@"), redacted)
}

var secretKeys = []string{"password", "token", "secret", "authorization", "api_key", "apikey", "headers", "credentials", "private_key"}

// Redact returns the YAML the agent may report as its effective config.
// Today's template holds no secret, apart from credentials an operator may
// put into the gateway URL; the key list keeps later template fields covered
// too. Without a secret the bytes come back unchanged. Unparsable input is
// withheld as a whole.
func Redact(b []byte) []byte {
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return []byte("# withheld: not valid YAML\n")
	}
	if !redactNode(&doc) {
		return b
	}
	out, err := yaml.Marshal(&doc)
	if err != nil {
		return []byte("# withheld: cannot be redacted\n")
	}
	return out
}

func redactNode(n *yaml.Node) bool {
	changed := false
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			if isSecretKey(n.Content[i].Value) {
				n.Content[i+1] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: redacted}
				changed = true
				continue
			}
			changed = redactNode(n.Content[i+1]) || changed
		}
	case yaml.ScalarNode:
		if s := RedactText(n.Value); s != n.Value {
			n.Value, changed = s, true
		}
	default:
		for _, c := range n.Content {
			changed = redactNode(c) || changed
		}
	}
	return changed
}

func isSecretKey(k string) bool {
	k = strings.ToLower(k)
	for _, s := range secretKeys {
		if strings.Contains(k, s) {
			return true
		}
	}
	return false
}
