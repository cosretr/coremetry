// Package sim — Problem motoru v2'nin benzetimcisi: dünya üreticisi, senaryo
// kataloğu ve puanlayıcı (docs/anomaly/problem-motoru-v2.md §7, §8 D0 ve D3).
// Yalnız test ve eval kullanır. Bu dosyada mantık yok ve D0'dan sonra
// dondurulmuştur.
package sim

import (
	"time"

	"github.com/cilcenk/coremetry/internal/problemcore"
)

// Fact — dünyada bir dakikada başlayan ayrık olgu.
type Fact struct {
	Minute int
	DurMin int
	// Kind — deploy | rollout_stuck | exception_new | oom_kill | node_notready |
	// node_pressure | workload_down | host_service_down | probe_fail |
	// maintenance | source_cut | series_cut
	Kind   string
	Entity string
	Detail string
}

// Entity — dünyadaki varlık.
type Entity struct {
	ID      string
	Kind    string // problemcore.Event.Kind ile aynı adlar
	Cluster string
	Service string
	Profile string // "" | batch | platform
}

// Expect — senaryonun beklenen sonucu.
type Expect struct {
	Problems       int
	Notifications  int
	Root           string
	RootConfidence string
	Priority       string
	DetectMaxMin   int
	CloseMaxMin    int

	// Sınav satırları (catalog_exam.go).
	Brief     int    // açılmadan biten ağır arızanın geçmiş kaydı; −1 = olabilir de olmayabilir de
	BriefRoot string // o kayıtların kökü
	MaxNotify bool   // Notifications üst sınırdır; Problems -1 = sayılmaz
	ClosedAs  string // kapanış notu; "" = sınanmaz
}

// Scenario — katalog satırı ya da varyantı.
type Scenario struct {
	ID           int
	Variant      string
	Name         string
	Needs        string // bekleyen karar: "" | "4" | "10"
	Seed         int64
	Minutes      int
	OffsetsSec   []int // dakika kaymaları
	Noise        bool  // gürültü senaryosu: beklenen Problem 0
	Expect       Expect
	ExpectDenied Expect // Needs'teki karar onaylanmazsa beklenen
}

// Outcome — bir koşunun sonucu.
type Outcome struct {
	Problems      []problemcore.Problem
	Notifications int
	DetectMin     int
	CloseMin      int
	Dropped       int
	StepMax       time.Duration
	Closings      []string // kapanış notları
}

// Report — puanlama satırı.
type Report struct {
	ID        int
	Variant   string
	Name      string
	OffsetSec int
	Pass      bool
	Fails     []string
}
