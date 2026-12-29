package mcptools

// v0.10.407 — CoSRE denetimi M3: limit'li araçlar sessiz kırpıyordu; model
// count == limit iken "tam liste" sanıyordu. Her limit'li zarf has_more taşır
// (search_traces.go doktrini). Kaynak-pin: yeni bir limit'li araç bu listeye
// girmeden gemiye çıkamaz.

import (
	"os"
	"strings"
	"testing"
)

func TestLimitedToolEnvelopesCarryHasMore(t *testing.T) {
	for file, needles := range map[string][]string{
		"tools.go":             {`"services": rows, "count": len(rows), "source": src, "has_more"`, `"problems": rows, "count": len(rows), "has_more": hasMore`, `"anomalies": rows, "count": len(rows), "has_more"`},
		"list_slo_status.go":   {`"total": total, "has_more": total > len(out)`},
		"list_metric_names.go": {`"total": total, "has_more": total > len(names)`},
		"pivots.go":            {`HasMore: hasMore, // v0.10.407`, `"items": items, "count": len(items), "has_more"`}, // v0.10.944 — get_logs_for_trace sıralı struct döner (kaynak durumu önce)
		"team_ownership.go":    {`"has_more":         hasMore,`},
		"guided_parity.go":     {`"has_more":       data.HeapTruncated`},
		"analysis.go":          {`"has_more":`},
		"bubble_up.go":         {`out["attributes"], out["count"], out["has_more"] = rows, len(rows), hasMore`}, // v0.10.993
		"db_table_usage.go":    {`"has_more": len(u.Apps) > limit || len(u.Statements) > limit || u.Truncated`},
		"pivot_trace.go":       {`FindingsHasMore bool`, `CandidatesHasMore bool`, `res.Findings, res.FindingsHasMore = rankFindings(findings)`}, // v0.10.1275
		"service_sweep.go":     {`FindingsHasMore bool`, `res.FindingsHasMore = more`},                                                           // v0.10.1276
		"log_spike.go":         {`ContributorsHasMore bool`, `res.Contributors, res.ContributorsHasMore = rankSpikeContributors(`},               // v0.10.1284
	} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range needles {
			if !strings.Contains(string(b), n) {
				t.Errorf("%s: has_more zarfı kayıp: %s", file, n)
			}
		}
	}
}
