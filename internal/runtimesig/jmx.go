package runtimesig

// jmx.go — v0.10.2517 (operatör 2026-11-30: JBoss pod'larının JVM ve GC
// metrikleri yalnız cluster'ın kendi izlemesinde, Thanos'ta): Thanos JMX
// keşfinin (/api/clusters/jmx-metrics) döndürdüğü GERÇEK jvm_* adları, bu
// paketin RuntimeJVM eşlemesindeki BİLİNEN kaynaklarla eşlenir. Ad listesi
// kopyalanmaz (tek tablo: mappings[RuntimeJVM]); hiçbir bilinen kaynağın
// tanımlamadığı keşif adı EŞLENMEZ — tahminle ad eklenmez. Etiket süzgeci
// (area=heap, jvm.memory.type=heap) ve tür (sayaç → rate) kaynağın tanımından.

// jmxSignals — Trace › Metrics'in JMX ailesinden okuduğu sinyaller.
var jmxSignals = map[SignalKey]bool{SigHeapUsed: true, SigHeapLimit: true, SigGCTime: true}

// ResolveJMX — SAF: keşfedilen adlar → heap kullanımı, heap limiti ve GC
// zamanı için çözülmüş kaynaklar (yalnız RuntimeJVM'in kendi adayları;
// süreç düzeyi ortak adaylar dahil değil). Boş liste = eşlenen yok.
func ResolveJMX(discovered []string) []Resolved {
	p := ResolveGen(RuntimeJVM, discovered, "")
	out := make([]Resolved, 0, len(jmxSignals))
	for _, r := range p.Signals {
		if jmxSignals[r.Signal] {
			out = append(out, r)
		}
	}
	return out
}
