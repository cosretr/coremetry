package opamp

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// intent.go — S4 "Coremetry ajanı": niyet belgesinin beyaz listesi (dilim 2a).
// Sözleşme docs/agent/opamp-server-design.md "S4 — Niyet belgesi"; ajan
// (hostagent/) aynı tabloyu ayrı uygular, iki tarafın testi aynı
// `intent-cases` bloğunu okur. Belge ya bütünüyle geçerlidir ya hiç.

// IntentContentType — niyet gövdesinin AgentConfigObject.content_type değeri.
const IntentContentType = "application/vnd.coremetry.intent+yaml"

// Sınırlar (S4 tablosu).
const (
	MaxIntentBytes        = 64 << 10
	maxIntentChannels     = 32
	maxIntentProcesses    = 500
	minCollectionInterval = 10 * time.Second
	maxCollectionInterval = time.Hour
)

// Intent — niyet belgesi. İşaretçi listeler: nil = alan yok (yerel değer ya
// da önceki katman), boş liste = açıkça boş (kanallar kapalı / hariç tutma yok).
type Intent struct {
	Agent              string            `json:"agent,omitempty"`           // on | off
	Instrumentation    string            `json:"instrumentation,omitempty"` // auto | off
	CollectionInterval string            `json:"collectionInterval,omitempty"`
	Receivers          *IntentReceivers  `json:"receivers,omitempty"`
	Exclude            *[]string         `json:"exclude,omitempty"`
	ServiceNames       map[string]string `json:"serviceNames,omitempty"`
}

// IntentReceivers — alıcı aç/kapa.
type IntentReceivers struct {
	HostMetrics         string    `json:"hostmetrics,omitempty"`
	WindowsPerfCounters string    `json:"windowsperfcounters,omitempty"`
	IIS                 string    `json:"iis,omitempty"`
	WindowsEventLog     *[]string `json:"windowseventlog,omitempty"`
}

var (
	intentIntervalRe = regexp.MustCompile(`^[1-9][0-9]{0,3}(s|m|h)$`)
	intentChannelRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._/()-]{0,254}$`)
	intentProcessRe  = regexp.MustCompile(`^(iis|svc|proc):[^*[:cntrl:]]{1,256}\*?$`)
	intentServiceRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
)

// DefaultIntentBody — son katman kalkınca boş map yerine giden açık niyet (S4).
const DefaultIntentBody = "agent: on\ninstrumentation: auto\n"

// ParseIntent — beyaz listeye karşı tam doğrulama. Hata metni alanı adlandırır.
func ParseIntent(body []byte) (Intent, error) {
	var in Intent
	if len(body) > MaxIntentBytes {
		return in, fmt.Errorf("niyet %d bayttan büyük", MaxIntentBytes)
	}
	if !utf8.Valid(body) {
		return in, errors.New("niyet UTF-8 değil")
	}
	dec := yaml.NewDecoder(bytes.NewReader(body))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return in, errors.New("niyet boş")
		}
		return in, fmt.Errorf("YAML okunamadı: %w", err)
	}
	var second yaml.Node
	if err := dec.Decode(&second); !errors.Is(err, io.EOF) {
		return in, errors.New("tek YAML belgesi beklenir")
	}
	if len(doc.Content) != 1 {
		return in, errors.New("niyet boş")
	}
	root := doc.Content[0]
	if err := noAnchors(root); err != nil {
		return in, err
	}
	err := eachKey(root, "", func(key string, v *yaml.Node) error {
		var err error
		switch key {
		case "agent":
			in.Agent, err = enumValue(v, key, "on", "off")
		case "instrumentation":
			in.Instrumentation, err = enumValue(v, key, "auto", "off")
		case "collection_interval":
			in.CollectionInterval, err = intervalValue(v, key)
		case "receivers":
			in.Receivers, err = receiversValue(v)
		case "exclude":
			in.Exclude, err = listValue(v, key, intentProcessRe, maxIntentProcesses, false)
		case "service_names":
			in.ServiceNames, err = serviceNamesValue(v)
		default:
			err = fmt.Errorf("bilinmeyen alan %q", key)
		}
		return err
	})
	if err != nil {
		return Intent{}, err
	}
	if len(root.Content) == 0 {
		return Intent{}, errors.New("niyet en az bir alan içermeli")
	}
	return in, nil
}

func receiversValue(n *yaml.Node) (*IntentReceivers, error) {
	r := &IntentReceivers{}
	err := eachKey(n, "receivers", func(key string, v *yaml.Node) error {
		var err error
		path := "receivers." + key
		switch key {
		case "hostmetrics":
			r.HostMetrics, err = enumValue(v, path, "on", "off")
		case "windowsperfcounters":
			r.WindowsPerfCounters, err = enumValue(v, path, "on", "off")
		case "iis":
			r.IIS, err = enumValue(v, path, "on", "off")
		case "windowseventlog":
			r.WindowsEventLog, err = listValue(v, path, intentChannelRe, maxIntentChannels, true)
		default:
			err = fmt.Errorf("bilinmeyen alan %q", path)
		}
		return err
	})
	return r, err
}

func serviceNamesValue(n *yaml.Node) (map[string]string, error) {
	out := map[string]string{}
	err := eachKey(n, "service_names", func(key string, v *yaml.Node) error {
		if !intentProcessRe.MatchString(key) || strings.HasSuffix(key, "*") {
			return fmt.Errorf("service_names: geçersiz süreç anahtarı %q", key)
		}
		s, err := strValue(v, "service_names."+key)
		if err != nil {
			return err
		}
		if !intentServiceRe.MatchString(s) {
			return fmt.Errorf("service_names.%s: geçersiz service.name %q", key, s)
		}
		out[key] = s
		return nil
	})
	if err == nil && len(out) > maxIntentProcesses {
		err = fmt.Errorf("service_names: en çok %d kayıt", maxIntentProcesses)
	}
	return out, err
}

// noAnchors — çapa / takma ad yok (S4): iki uygulama aynı metni aynı okusun.
func noAnchors(n *yaml.Node) error {
	if n.Kind == yaml.AliasNode || n.Anchor != "" {
		return errors.New("YAML çapası ve takma adı kabul edilmez")
	}
	for _, c := range n.Content {
		if err := noAnchors(c); err != nil {
			return err
		}
	}
	return nil
}

func eachKey(n *yaml.Node, path string, fn func(string, *yaml.Node) error) error {
	if n.Kind != yaml.MappingNode || n.ShortTag() != "!!map" {
		if path == "" {
			path = "kök"
		}
		return fmt.Errorf("%s: map beklenir", path)
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, err := strValue(n.Content[i], path+" anahtarı")
		if err != nil {
			return err
		}
		if seen[k] {
			return fmt.Errorf("yinelenen alan %q", k)
		}
		seen[k] = true
		if err := fn(k, n.Content[i+1]); err != nil {
			return err
		}
	}
	return nil
}

func strValue(n *yaml.Node, path string) (string, error) {
	if n.Kind != yaml.ScalarNode || n.ShortTag() != "!!str" {
		return "", fmt.Errorf("%s: metin beklenir", path)
	}
	return n.Value, nil
}

func enumValue(n *yaml.Node, path string, allowed ...string) (string, error) {
	s, err := strValue(n, path)
	if err != nil {
		return "", err
	}
	for _, a := range allowed {
		if s == a {
			return s, nil
		}
	}
	return "", fmt.Errorf("%s: %s beklenir", path, strings.Join(allowed, " | "))
}

func intervalValue(n *yaml.Node, path string) (string, error) {
	s, err := strValue(n, path)
	if err != nil {
		return "", err
	}
	if intentIntervalRe.MatchString(s) {
		if d, err := time.ParseDuration(s); err == nil && d >= minCollectionInterval && d <= maxCollectionInterval {
			return s, nil
		}
	}
	return "", fmt.Errorf("%s: 10s ile 1h arası beklenir (ör. 30s)", path)
}

func listValue(n *yaml.Node, path string, re *regexp.Regexp, limit int, unique bool) (*[]string, error) {
	if n.Kind != yaml.SequenceNode || n.ShortTag() != "!!seq" {
		return nil, fmt.Errorf("%s: liste beklenir", path)
	}
	if len(n.Content) > limit {
		return nil, fmt.Errorf("%s: en çok %d öğe", path, limit)
	}
	out := make([]string, 0, len(n.Content))
	seen := map[string]bool{}
	for _, c := range n.Content {
		s, err := strValue(c, path)
		if err != nil {
			return nil, err
		}
		if !re.MatchString(s) {
			return nil, fmt.Errorf("%s: geçersiz değer %q", path, s)
		}
		if k := strings.ToLower(s); unique {
			if seen[k] {
				return nil, fmt.Errorf("%s: %q iki kez", path, s)
			}
			seen[k] = true
		}
		out = append(out, s)
	}
	return &out, nil
}

// RenderIntent — kanonik YAML (sabit alan sırası, sıralı anahtarlar: aynı
// niyet aynı baytlar, aynı hash). Sonuç ParseIntent'ten geçirilir; form
// verisi için tek doğrulama yolu budur.
func RenderIntent(in Intent) ([]byte, error) {
	root := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	str := func(s string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s} }
	put := func(m *yaml.Node, k string, v *yaml.Node) { m.Content = append(m.Content, str(k), v) }
	putStr := func(m *yaml.Node, k, v string) {
		if v != "" {
			put(m, k, str(v))
		}
	}
	putList := func(m *yaml.Node, k string, l *[]string) {
		if l == nil {
			return
		}
		seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		if len(*l) == 0 {
			seq.Style = yaml.FlowStyle
		}
		for _, s := range *l {
			seq.Content = append(seq.Content, str(s))
		}
		put(m, k, seq)
	}
	putStr(root, "agent", in.Agent)
	putStr(root, "instrumentation", in.Instrumentation)
	putStr(root, "collection_interval", in.CollectionInterval)
	if r := in.Receivers; r != nil {
		m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		putStr(m, "hostmetrics", r.HostMetrics)
		putStr(m, "windowsperfcounters", r.WindowsPerfCounters)
		putStr(m, "iis", r.IIS)
		putList(m, "windowseventlog", r.WindowsEventLog)
		if len(m.Content) > 0 {
			put(root, "receivers", m)
		}
	}
	putList(root, "exclude", in.Exclude)
	if len(in.ServiceNames) > 0 {
		keys := make([]string, 0, len(in.ServiceNames))
		for k := range in.ServiceNames {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		for _, k := range keys {
			put(m, k, str(in.ServiceNames[k]))
		}
		put(root, "service_names", m)
	}
	if len(root.Content) == 0 {
		return nil, errors.New("niyet en az bir alan içermeli")
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(root); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	if _, err := ParseIntent(buf.Bytes()); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
