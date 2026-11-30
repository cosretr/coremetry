package main

// k8s_memleak_test.go — v0.10.2515: simülatörün iki bellek senaryosu
// pod_mem_leak'in düzenlilik kuralından (internal/trend.Steady, dedektörle
// aynı çekirdek) beklenen sonucu verir: sızıntı geçer, plato geçmez; sızıntı
// döngü sonunda restart eder (koşu kapanır).

import (
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/trend"
)

func demoSteady(f func(el time.Duration) float64, from time.Duration) trend.SteadyResult {
	var xs, ys []float64
	for i := 0; i <= 72; i++ {
		el := from + time.Duration(i)*5*time.Minute
		xs, ys = append(xs, float64(i)/12), append(ys, f(el)*1024)
	}
	return trend.Steady(xs, ys, 73, trend.SteadyRule{MinR2: 0.85, MinCoverage: 0.8, MaxStepFrac: 0.5, MinLastThirdFrac: 0.2})
}

func TestK8sMemLeakScenarios(t *testing.T) {
	leak := func(el time.Duration) float64 { f, _ := k8sLeakAt(el); return f }
	if r := demoSteady(leak, 30*time.Minute); !r.OK {
		t.Errorf("sızıntı geçmeli: %+v", r)
	}
	if r := demoSteady(k8sPlateauAt, 30*time.Minute); r.OK {
		t.Errorf("plato geçmemeli: %+v", r)
	}
	f0, r0 := k8sLeakAt(k8sLeakPeriod - time.Minute)
	f1, r1 := k8sLeakAt(k8sLeakPeriod + time.Minute)
	if !(f0 > 0.9 && f1 < 0.45 && r1 == r0+1) {
		t.Errorf("döngü sonu restart: %.2f→%.2f restart %d→%d", f0, f1, r0, r1)
	}
	sim := buildK8sSim(services, time.Unix(0, 0), defaultK8sSchedule(75*time.Minute), func() (float64, float64) { return 1, 1 })
	roles := map[k8sPodRole]string{}
	for _, p := range sim.pods {
		if p.role == k8sRoleLeak || p.role == k8sRolePlateau {
			roles[p.role] = p.workload
		}
	}
	if roles[k8sRoleLeak] != k8sLeakService || roles[k8sRolePlateau] != k8sPlateauService {
		t.Errorf("roller %+v", roles)
	}
}
