package api

// explain_deploy_impact.go — "deploy etkisi" düğmesinin model girdisi
// (POST /api/copilot/deploy-impact; okuma api.go copilotDeployImpact'te).
//
// Önceki pencere boşken girdi "Before: 0 spans … p99 NaNms" diyordu; model
// bunu "temiz deploy, deploy'u koru" diye okudu. Kıyas yapılamıyorsa girdi
// bunu söyler, modele fark ve "yeni operasyon" listesi yazılmaz.

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// deployExplainStats — bir pencerenin ölçüleri (HTTP cevabındaki before / after).
type deployExplainStats struct {
	Count     uint64  `json:"count"`
	RPS       float64 `json:"rps"`
	ErrorRate float64 `json:"errorRate"` // yüzde
	P99Ms     float64 `json:"p99Ms"`
	AvgMs     float64 `json:"avgMs"`
}

// newDeployExplainStats — SAF: boş pencerede ClickHouse'un NaN'ı 0 olur.
func newDeployExplainStats(count, errs uint64, p99, avg float64, windowSec int) deployExplainStats {
	num := func(v float64) float64 {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0
		}
		return v
	}
	out := deployExplainStats{Count: count, RPS: float64(count) / float64(windowSec), P99Ms: num(p99), AvgMs: num(avg)}
	if count > 0 {
		out.ErrorRate = float64(errs) / float64(count) * 100
	}
	return out
}

// deployNewOps — SAF: öncesi boşsa her operasyon "yeni" görünür; liste anlamsızdır.
func deployNewOps(ops []string, before deployExplainStats) []string {
	if before.Count == 0 {
		return nil
	}
	return ops[:min(len(ops), 10)]
}

// deployNoVerdictTR — SAF: kıyas neden hüküm taşımıyor ("" = taşıyor).
func deployNoVerdictTR(before, after deployExplainStats) string {
	switch {
	case before.Count == 0 && after.Count == 0:
		return "deploy'un öncesinde de sonrasında da trafik yok"
	case before.Count == 0:
		return "deploy'un öncesinde trafik yok"
	case after.Count == 0:
		return "deploy'un sonrasında trafik yok"
	case before.Count < chstore.DeployDiffMinCalls || after.Count < chstore.DeployDiffMinCalls:
		return fmt.Sprintf("örnek çok küçük (öncesi %d, sonrası %d span; en az %d gerekir)", before.Count, after.Count, chstore.DeployDiffMinCalls)
	}
	return ""
}

func deployImpactPromptTR(service, version string, deployT time.Time, windowSec int, before, after deployExplainStats, newOps []string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Service: %s\n", service)
	if version != "" {
		fmt.Fprintf(&sb, "Deploy version: %s\n", version)
	}
	fmt.Fprintf(&sb, "Deploy time: %s (windows ±%ds)\n\n", deployT.UTC().Format(time.RFC3339), windowSec)
	side := func(label string, st deployExplainStats) {
		if st.Count == 0 {
			fmt.Fprintf(&sb, "%s no traffic (0 spans)\n", label)
			return
		}
		fmt.Fprintf(&sb, "%s %d spans @ %.2f rps, %.2f%% errors, p99 %.0fms, avg %.0fms\n",
			label, st.Count, st.RPS, st.ErrorRate, st.P99Ms, st.AvgMs)
	}
	side("Before:", before)
	side("After: ", after)
	why := deployNoVerdictTR(before, after)
	if why != "" {
		fmt.Fprintf(&sb, "KIYAS YAPILAMAZ: %s. Deploy'un etkisi ölçülemedi; iyi, kötü ya da etkisiz deme.\n", why)
	} else {
		if before.P99Ms > 0 {
			fmt.Fprintf(&sb, "P99 delta: %+.0fms (%+.1f%%)\n",
				after.P99Ms-before.P99Ms, (after.P99Ms-before.P99Ms)/before.P99Ms*100)
		}
		if before.ErrorRate > 0 || after.ErrorRate > 0 {
			fmt.Fprintf(&sb, "Error-rate delta: %+.2f pp\n", after.ErrorRate-before.ErrorRate)
		}
	}
	if why == "" && len(newOps) > 0 { // küçük örnekte görülmemiş operasyon "yeni" değildir; ekrandaki liste kalır
		sb.WriteString("New operations (after only):\n")
		for _, op := range newOps {
			fmt.Fprintf(&sb, "  • %s\n", op)
		}
	}
	return sb.String()
}
