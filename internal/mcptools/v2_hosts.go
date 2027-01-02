package mcptools

// v2_hosts.go — list_hosts: Host'lar sayfasının listesi, sohbetin okuduğu hâl.
//
// "Windows sunucuların diski dolmuş mu" sorusunda sunucu ya da disk okuyan araç
// yoktu; model sekiz tur metrik adı arıyordu. Okuma ve önbellek yuvası sayfanın
// kendisidir (api/chat_hosts.go); burada yalnız süzgeç, sıra ve cümleler var.
// Yalnız v2 sohbet kataloğunda; dış MCP'de yok.

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/cilcenk/coremetry/internal/healthverdict"
	"github.com/cilcenk/coremetry/internal/mcp"
)

// ListHostsName — v2-yalnız aracın adı.
const ListHostsName = "list_hosts"

const (
	hostsDefaultRangeS = 3600
	hostsMaxRangeS     = 7 * 86400
	hostsDefaultRows   = 10
	hostsMaxRows       = 30
	hostsServicesShown = 3
	hostsPageURL       = "/hosts"
)

// HostFact — bir sunucunun sayfadaki değerleri; nil = ölçülmüyor (0 değil).
type HostFact struct {
	Host     string   `json:"host"`
	OS       string   `json:"os,omitempty"`
	Services []string `json:"services,omitempty"`
	CPUPct   *float64 `json:"cpu_pct,omitempty"`
	MemPct   *float64 `json:"memory_pct,omitempty"`
	// DiskPct / Disk — en dolu disk.
	DiskPct *float64 `json:"disk_pct,omitempty"`
	Disk    string   `json:"disk,omitempty"`
	// Attention — sayfanın "Dikkat" satırları (dolu disk, duran havuz / servis).
	Attention []string `json:"attention,omitempty"`
	Silent    bool     `json:"no_recent_data,omitempty"`
	Pod       bool     `json:"-"`
}

// HostsRead — sayfanın listesi ve okunamayan bölümleri.
type HostsRead struct {
	Hosts  []HostFact
	Unread []string
	// UnreadMetrics — okuması eksik kalan ölçüler (disk, memory, cpu) ve os:
	// değeri olmayan sunucu için "göndermiyor" denemez.
	UnreadMetrics []string
	DiskWarnPct   float64
}

type listHostsArgs struct {
	OS     string `json:"os,omitempty"`
	Metric string `json:"metric,omitempty"`
	Name   string `json:"name_contains,omitempty"`
	RangeS int    `json:"range_s,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

var hostMetricTR = map[string]string{"disk": "disk doluluğu", "memory": "bellek", "cpu": "CPU"}

func (h HostFact) metric(m string) *float64 {
	switch m {
	case "disk":
		return h.DiskPct
	case "memory":
		return h.MemPct
	case "cpu":
		return h.CPUPct
	}
	return nil
}

// isWindows — bildirilen işletim sistemi; addan çıkarılmaz.
func (h HostFact) isWindows() bool { return strings.Contains(strings.ToLower(h.OS), "windows") }

func (a listHostsArgs) keeps(h HostFact) bool {
	switch {
	case h.Pod, a.Name != "" && !strings.Contains(strings.ToLower(h.Host), strings.ToLower(strings.TrimSpace(a.Name))):
		return false
	case a.OS == "windows":
		return h.isWindows()
	case a.OS == "linux":
		return h.OS != "" && !h.isWindows()
	}
	return true
}

// hostsPayload — SAF: süzgeç + sıra + hüküm cümlesi. Hüküm sunucunundur:
// kaç sunucunun ölçüldüğü, kaçının ölçülmediği ve eşiği kaçının aştığı.
func hostsPayload(r HostsRead, a listHostsArgs, windowS, limit int) map[string]any {
	var rows []HostFact
	for _, h := range r.Hosts {
		if a.keeps(h) {
			rows = append(rows, h)
		}
	}
	kind := map[string]string{"windows": "Windows sunucu", "linux": "Linux sunucu"}[a.OS]
	if kind == "" {
		kind = "sunucu"
	}
	out := map[string]any{"page_url": hostsPageURL, "window_s": windowS, "total": len(rows)}
	if len(r.Unread) > 0 {
		out["unread"] = r.Unread
	}
	if len(rows) == 0 {
		out["empty"], out["hosts"] = true, []HostFact{}
		out["summary"] = "Host'lar sayfasının verisinde " + kind + " yok: bu soruyu buradan cevaplayamam. Tam liste Host'lar sayfasında."
		if len(r.Unread) > 0 {
			out["summary"] = "Sunucu listesinin bir kısmı okunamadı (" + strings.Join(r.Unread, ", ") + "); okunan kısımda " + kind + " yok. Bu, hiç olmadığı anlamına gelmez."
		}
		return out
	}
	if hostMetricTR[a.Metric] != "" {
		read, over, top := 0, 0, 0.0
		for _, h := range rows {
			if v := h.metric(a.Metric); v != nil {
				read++
				top = max(top, *v)
				if a.Metric == "disk" && r.DiskWarnPct > 0 && *v >= r.DiskWarnPct {
					over++
				}
			}
		}
		sort.SliceStable(rows, func(i, j int) bool {
			x, y := rows[i].metric(a.Metric), rows[j].metric(a.Metric)
			if x == nil || y == nil {
				return x != nil && y == nil
			}
			return *x > *y
		})
		name := hostMetricTR[a.Metric]
		out["sorted_by"], out["measured"] = name+" (yüksekten düşüğe)", read
		unread := slices.Contains(r.UnreadMetrics, a.Metric)
		switch {
		case read == 0 && unread:
			out["summary"] = fmt.Sprintf("%d %s görünüyor ama %s ölçüsü şu an OKUNAMADI: dolu ya da boş denemez, ölçü gönderilmiyor da denemez. Biraz sonra yeniden sorulabilir; Host'lar sayfasında aynı liste var.", len(rows), kind, name)
		case read == 0:
			out["empty"] = true
			out["summary"] = fmt.Sprintf("%d %s görünüyor ama hiçbiri %s ölçüsü göndermiyor: dolu ya da boş denemez. Host'lar sayfasında aynı liste var.", len(rows), kind, name)
		case a.Metric == "disk":
			out["threshold_pct"] = r.DiskWarnPct
			out["summary"] = fmt.Sprintf("%d %s içinden %d tanesinin diski ölçülüyor; %%%s eşiğini aşan %d. En dolu disk %%%s.",
				len(rows), kind, read, healthverdict.DecTR(r.DiskWarnPct, 0), over, healthverdict.DecTR(top, 1))
		default:
			out["summary"] = fmt.Sprintf("%d %s içinden %d tanesinin %s değeri ölçülüyor. En yükseği %%%s.", len(rows), kind, read, name, healthverdict.DecTR(top, 1))
		}
		if read > 0 && read < len(rows) && unread {
			out["summary"] = out["summary"].(string) + fmt.Sprintf(" %s okuması eksik: %d tanesinin değeri okunamadı, onlar için dolu, boş ya da ölçülmüyor deme.", name, len(rows)-read)
		} else if read > 0 && read < len(rows) {
			out["summary"] = out["summary"].(string) + fmt.Sprintf(" %d tanesi bu ölçüyü göndermiyor; onlar için dolu ya da boş deme.", len(rows)-read)
		}
	}
	if s, ok := out["summary"].(string); ok && a.OS != "" && slices.Contains(r.UnreadMetrics, "os") {
		out["summary"] = s + " İşletim sistemi bilgisinin bir kısmı okunamadı; " + kind + " sayısı daha fazla olabilir."
	}
	out["truncated"] = len(rows) > limit
	if len(rows) > limit {
		rows = rows[:limit]
	}
	for i := range rows {
		if len(rows[i].Services) > hostsServicesShown {
			rows[i].Services = rows[i].Services[:hostsServicesShown]
		}
	}
	out["hosts"] = rows
	return out
}

func listHostsTool(d Deps) mcp.Tool {
	return mcp.Tool{
		Name:             ListHostsName,
		ShortDescription: "Sunucular (Host'lar sayfası): disk, bellek, CPU doluluğu, işletim sistemi ve dikkat isteyenler. Windows süzgeci os=windows.",
		WhenToUse:        "Questions about servers / hosts / machines: full disk, memory, CPU, Windows servers.",
		WhenNot:          "Kubernetes pods; use get_pod_health. Ownership or support dates of a server; that is inventory.",
		Description: "List servers (hosts) exactly as the Hosts page reads them: CPU %, memory %, fullest disk %, reported OS and what needs attention. " +
			"Pods are left out. Say `summary` first: it is the server's own verdict, including how many servers do not report the metric. " +
			"A missing field means not measured, never zero.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"os": map[string]any{"type": "string", "enum": []string{"windows", "linux"}, "description": "Keep servers that report this operating system. Empty = all."},
				"metric": map[string]any{"type": "string", "enum": []string{"disk", "memory", "cpu"},
					"description": "The measure the question is about; rows are sorted by it, highest first."},
				"name_contains": map[string]any{"type": "string", "description": "Case-insensitive part of the host name."},
				"range_s":       map[string]any{"type": "integer", "minimum": 0, "maximum": hostsMaxRangeS, "description": "Lookback seconds. Default 3600."},
				"limit":         map[string]any{"type": "integer", "minimum": 1, "maximum": hostsMaxRows, "description": "Max rows. Default 10."},
			},
		},
		MinRole: "", // REST eşi GET /api/hosts viewer'a açık
		Handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			var a listHostsArgs
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &a); err != nil {
					return nil, fmt.Errorf("decode args: %w", err)
				}
			}
			if d.Hosts == nil {
				return nil, fmt.Errorf("host list is not available on this server")
			}
			windowS := a.RangeS
			if windowS <= 0 {
				windowS = hostsDefaultRangeS
			}
			windowS = min(windowS, hostsMaxRangeS)
			from, to := rangeWindow(ctx, windowS)
			r, err := d.Hosts(ctx, from, to)
			if err != nil {
				return nil, err
			}
			return hostsPayload(r, a, windowS, clampLimit(a.Limit, hostsDefaultRows, hostsMaxRows)), nil
		},
	}
}
