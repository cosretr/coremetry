package config

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
)

// tracingHeader stands above a block the agent adds.
const tracingHeader = "# IIS application pools whose applications send traces (coremetry-agent pools select)\n"

// SetTracing returns the file src with its tracing block set to want. Every
// other line stays as it is, and so do the comments inside the block, except
// those on entries that go. The result is read back and compared: when
// anything else came out different, it is an error and src is to be kept.
func SetTracing(src []byte, want Tracing) ([]byte, error) {
	before, err := Parse(src, DefaultBaseDir())
	if err != nil {
		return nil, err
	}
	out, err := spliceTracing(src, want)
	if err != nil {
		return nil, fmt.Errorf("tracing block: %w", err)
	}
	after, err := Parse(out, DefaultBaseDir())
	if err != nil {
		return nil, fmt.Errorf("tracing block: the changed file would not be valid: %w", err)
	}
	if !sameTracing(after.Tracing, &want) {
		return nil, errors.New("tracing block: it cannot be changed in this file; edit it by hand")
	}
	before.Tracing, after.Tracing = nil, nil
	if !reflect.DeepEqual(before, after) {
		return nil, errors.New("tracing block: other settings would change; edit it by hand")
	}
	return out, nil
}

func sameTracing(a, b *Tracing) bool {
	if a == nil || b == nil {
		return a == b
	}
	keys := func(names []string) []string {
		out := make([]string, len(names))
		for i, n := range names {
			out[i] = iispool.Key(n)
		}
		slices.Sort(out)
		return out
	}
	names := func(m map[string]string) map[string]string {
		out := map[string]string{}
		for k, v := range m {
			out[iispool.Key(k)] = v
		}
		return out
	}
	return a.Pools.All == b.Pools.All && slices.Equal(keys(a.Pools.Names), keys(b.Pools.Names)) &&
		maps.Equal(names(a.ServiceNames), names(b.ServiceNames))
}

func spliceTracing(src []byte, want Tracing) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(src, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("the file is not a list of settings")
	}
	nl := "\n"
	if bytes.Contains(src, []byte("\r\n")) {
		nl = "\r\n"
	}
	lines := strings.SplitAfter(string(src), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	from, to := -1, len(lines) // lines of the block
	root := doc.Content[0]
	for i := 0; i+1 < len(root.Content); i += 2 {
		if k := root.Content[i]; k.Value == "tracing" {
			from = k.Line - 1
			if i+2 < len(root.Content) {
				to = root.Content[i+2].Line - 1
			}
		}
	}
	if from < 0 {
		block, err := tracingText(nil, want)
		if err != nil {
			return nil, err
		}
		out := string(src)
		if out != "" && !strings.HasSuffix(out, "\n") {
			out += nl
		}
		return []byte(out + strings.ReplaceAll("\n"+tracingHeader+block, "\n", nl)), nil
	}
	// Blank lines and comments at the margin below the block belong to what
	// follows; so does the end mark of the document.
	for to > from+1 {
		l := strings.TrimRight(lines[to-1], "\r\n")
		if strings.TrimSpace(l) != "" && l[0] != '#' && l != "..." {
			break
		}
		to--
	}
	old := strings.ReplaceAll(strings.Join(lines[from:to], ""), "\r\n", "\n")
	var block yaml.Node
	if err := yaml.Unmarshal([]byte(old), &block); err != nil {
		return nil, err
	}
	text, err := tracingText(&block, want)
	if err != nil {
		return nil, err
	}
	return []byte(strings.Join(lines[:from], "") + strings.ReplaceAll(text, "\n", nl) + strings.Join(lines[to:], "")), nil
}

// tracingText writes the block; old, the parsed one there is now, gives its
// comments and its style.
func tracingText(old *yaml.Node, want Tracing) (string, error) {
	root := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{textNode("tracing"), {Kind: yaml.MappingNode}}}
	if old != nil && len(old.Content) == 1 && old.Content[0].Kind == yaml.MappingNode && len(old.Content[0].Content) == 2 {
		root = old.Content[0]
	}
	body := root.Content[1]
	if body.Kind != yaml.MappingNode {
		body = &yaml.Node{Kind: yaml.MappingNode, LineComment: body.LineComment}
		root.Content[1] = body
	}
	if len(body.Content) == 0 {
		body.Style = 0 // {} would keep everything on one line
	}

	pools := child(body, "iis_pools")
	was := *pools
	if want.Pools.All {
		*pools = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: allPools, LineComment: was.LineComment}
	} else {
		list := yaml.Node{Kind: yaml.SequenceNode, Style: was.Style & yaml.FlowStyle, LineComment: was.LineComment}
		listed := map[string]bool{}
		if was.Kind == yaml.SequenceNode {
			for _, n := range was.Content {
				if slices.ContainsFunc(want.Pools.Names, func(p string) bool { return iispool.Key(p) == iispool.Key(n.Value) }) {
					list.Content, listed[iispool.Key(n.Value)] = append(list.Content, n), true
				}
			}
		}
		for _, p := range want.Pools.Names {
			if !listed[iispool.Key(p)] {
				list.Content = append(list.Content, textNode(p))
			}
		}
		if len(list.Content) == 0 {
			list.Style = yaml.FlowStyle
		} else if len(was.Content) == 0 {
			list.Style = 0
		}
		*pools = list
	}

	if len(want.ServiceNames) == 0 {
		drop(body, "service_names")
	} else {
		names := child(body, "service_names")
		if names.Kind != yaml.MappingNode {
			*names = yaml.Node{Kind: yaml.MappingNode}
		}
		left := map[string]string{} // by key
		for p := range want.ServiceNames {
			left[iispool.Key(p)] = p
		}
		var keep []*yaml.Node
		for i := 0; i+1 < len(names.Content); i += 2 {
			k, v := names.Content[i], names.Content[i+1]
			p, ok := left[iispool.Key(k.Value)]
			if !ok {
				continue
			}
			if n := want.ServiceNames[p]; v.Value != n {
				c := v.LineComment
				v = textNode(n)
				v.LineComment = c
			}
			keep = append(keep, k, v)
			delete(left, iispool.Key(k.Value))
		}
		for _, k := range slices.Sorted(maps.Keys(left)) {
			keep = append(keep, textNode(left[k]), textNode(want.ServiceNames[left[k]]))
		}
		names.Content = keep
	}

	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(root); err != nil {
		return "", err
	}
	return b.String(), nil
}

// textNode is s as text, quoted where YAML would read something else.
func textNode(s string) *yaml.Node {
	n := &yaml.Node{}
	n.SetString(s)
	n.Tag = "!!str"
	return n
}

// child is the value of key, made when it is not there.
func child(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	v := &yaml.Node{}
	m.Content = append(m.Content, textNode(key), v)
	return v
}

func drop(m *yaml.Node, key string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = slices.Delete(m.Content, i, i+2)
			return
		}
	}
}
