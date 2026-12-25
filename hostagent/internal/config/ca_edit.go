package config

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

// AddCAFile returns the file src with ca_file set to path in the gateway and
// the opamp block where a block has none. Every other line stays. The result
// is read back and compared, as in SetTracing.
func AddCAFile(src []byte, path string) ([]byte, error) {
	want, err := Parse(src, DefaultBaseDir())
	if err != nil {
		return nil, err
	}
	out := src
	if want.Gateway.CAFile == "" {
		want.Gateway.CAFile = path
		if out, err = firstKey(out, "gateway", "ca_file", path); err != nil {
			return nil, err
		}
	}
	if want.OpAMP != nil && want.OpAMP.CAFile == "" {
		want.OpAMP.CAFile = path
		if out, err = firstKey(out, "opamp", "ca_file", path); err != nil {
			return nil, err
		}
	}
	got, err := Parse(out, DefaultBaseDir())
	if err != nil {
		return nil, fmt.Errorf("ca_file: the changed file would not be valid: %w", err)
	}
	if !reflect.DeepEqual(got, want) {
		return nil, errors.New("ca_file: other settings would change; edit it by hand")
	}
	return out, nil
}

// firstKey puts "key: value" above the first entry of a block.
func firstKey(src []byte, block, key, value string) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(src, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 1 && doc.Content[0].Kind == yaml.MappingNode {
		root := doc.Content[0]
		for i := 0; i+1 < len(root.Content); i += 2 {
			b := root.Content[i+1]
			if root.Content[i].Value != block || b.Kind != yaml.MappingNode || b.Style&yaml.FlowStyle != 0 || len(b.Content) == 0 {
				continue
			}
			first := b.Content[0]
			nl := "\n"
			if bytes.Contains(src, []byte("\r\n")) {
				nl = "\r\n"
			}
			lines := strings.SplitAfter(string(src), "\n")
			lines[first.Line-1] = strings.Repeat(" ", first.Column-1) + key + ": '" + strings.ReplaceAll(value, "'", "''") + "'" + nl + lines[first.Line-1]
			return []byte(strings.Join(lines, "")), nil
		}
	}
	return nil, fmt.Errorf("%s: %s cannot be added in this file; edit it by hand", block, key)
}
