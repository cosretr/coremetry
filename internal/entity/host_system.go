package entity

import (
	"context"
	"log"
	"time"
)

// host_system.go — Windows ajanı Faz 1 (docs/agent/windows-agent-design.md
// B2 / K12): yalnız host metriği (OTel hostmetrics, system.memory.usage)
// basan host da host ADAYI olur. Önceden host entity'si yalnız span'den
// (entity_seen_5m) doğuyordu → yalnız hostmetrics + event log gönderen
// Windows sunucusunun entity'si yoktu.
//
// Kimlik değişmez: `host:<host.name>`. B2 kapıları korunur ve biri eklenir:
//  1. pod şekilli ad host olmaz (LooksLikePod);
//  2. KSM'nin bu tick bildiği pod adı host olmaz;
//  3. (yeni, yalnız bu kol) KSM'nin bildiği NODE adı host olmaz — node
//     zaten node:<cluster>/<ad> entity'sidir; ikinci kimlik açılmaz;
//  4. kalıcı katmana terfi yine ≥ 24 sa kesintisiz görülmeyle; kanıt
//     metric_points'ten (servis öneki + tek metrik + ad listesi, 25 sa).
// Metrik kolunun servisi (hostmetrics'te çoğunlukla "unknown") yalnız
// kanıt okumasının ORDER BY önekidir; `runs` kenarı açmaz.
//
// Okuma: HostEvery (15 dk) kadansında tek sınırlı sorgu (15 dk pencere,
// LIMIT, max_execution_time); sonuç SystemHostsTTL boyunca her tick'in
// canlı blob'una karışır.

// SourceHostMetrics — yalnız host metriğinden doğan host entity'si.
const SourceHostMetrics = "hostmetrics"

// SystemHostsTTL — son başarılı okumanın kullanılabildiği süre.
const SystemHostsTTL = 2*HostEvery + SyncInterval

// SystemHostRow — metric_points'te görülen (host, servis) çifti.
type SystemHostRow struct {
	Name, Service string
	First, Last   time.Time
}

// SystemHostReader — chstore.Store (yapısal tipleme).
type SystemHostReader interface {
	EntitySystemHosts(ctx context.Context, since, until time.Time) ([]SystemHostRow, error)
	EntitySystemHostProof(ctx context.Context, keys []HostKey, since, hoursFrom time.Time) ([]HostProof, error)
}

// SetSystemHosts — main.go: *chstore.Store (nil = kol kapalı).
func (s *Syncer) SetSystemHosts(r SystemHostReader) { s.sysHosts = r }

// SystemHostPrimary — metrik kolunun (SetMetricSource) system.* okuyucusu
// da olabilmesi: *vmetrics.Service. SystemHostsPrimary true iken (system.*
// ailesi VM'den okunuyor) ClickHouse okuyucusunun YERİNE kullanılır; iki
// kaynak birleştirilmez (aynı host iki kez sayılmaz — yapılandırılmış
// metrik kaynağı kazanır, /hosts ile aynı kural).
type SystemHostPrimary interface {
	SystemHostReader
	SystemHostsPrimary() bool
}

// systemHostReader — bu tick'in system.* okuyucusu ve VM mi.
func (s *Syncer) systemHostReader() (SystemHostReader, bool) {
	s.mu.Lock()
	m := s.metrics
	s.mu.Unlock()
	if p, ok := m.(SystemHostPrimary); ok && p.SystemHostsPrimary() {
		return p, true
	}
	if s.sysHosts == nil {
		return nil, false
	}
	return s.sysHosts, false
}

// MergeSystemHostCands — SAF: metrik kolunun satırlarını host adaylarına
// katar. Span adayı olan ada yalnız metrik servisi ve görülme aralığı
// eklenir; yeni ad Spans=0 ile aday olur.
func MergeSystemHostCands(cands map[string]*HostCand, rows []SystemHostRow, knownPods, knownNodes map[string]bool) {
	for _, r := range rows {
		if r.Name == "" || knownPods[r.Name] || knownNodes[r.Name] || LooksLikePod(r.Name) {
			continue
		}
		c := cands[r.Name]
		if c == nil {
			c = &HostCand{Name: r.Name, Services: map[string]int64{}, ClusterValues: map[string]int64{}}
			cands[r.Name] = c
		}
		if c.MetricServices == nil {
			c.MetricServices = map[string]bool{}
		}
		if r.Service != "" {
			c.MetricServices[r.Service] = true
		}
		if !r.First.IsZero() && (c.First.IsZero() || r.First.Before(c.First)) {
			c.First = r.First
		}
		if r.Last.After(c.Last) {
			c.Last = r.Last
		}
	}
}

// hostSource — SAF: span gören aday span kaynaklıdır; yalnız metrik
// görenin kaynağı hostmetrics.
func hostSource(c *HostCand) string {
	if c.Spans > 0 || len(c.MetricServices) == 0 {
		return SourceSpan
	}
	return SourceHostMetrics
}

// refreshSystemHosts — HostEvery kadansında okur; TTL içindeki son başarılı
// sonucu döndürür (okuma hatası → önceki sonuç TTL dolana dek).
func (s *Syncer) refreshSystemHosts(ctx context.Context, now time.Time) []SystemHostRow {
	r, vm := s.systemHostReader()
	if r == nil {
		return nil
	}
	s.mu.Lock()
	switched := s.sysHostsVM != vm
	s.sysHostsVM = vm
	s.mu.Unlock()
	if switched { // kaynak değişti → eski kaynağın sonucu kullanılmaz
		s.sysHostsLast.Store(0)
	}
	last := time.Unix(0, s.sysHostsLast.Load())
	if s.sysHostsLast.Load() == 0 || now.Sub(last) >= HostEvery {
		rows, err := r.EntitySystemHosts(ctx, now.Add(-HostEvery), now)
		if err != nil {
			log.Printf("[entity] hosts metrik kolu okuması: %v", err)
		} else {
			s.sysHostsLast.Store(now.UnixNano())
			s.mu.Lock()
			s.sysHostRows = rows
			s.mu.Unlock()
		}
	}
	if s.sysHostsLast.Load() == 0 || now.Sub(time.Unix(0, s.sysHostsLast.Load())) > SystemHostsTTL {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sysHostRows
}

// systemHostProofKeys — SAF: kanıt okuması gereken adayların metrik
// anahtarları (ad, servis).
func systemHostProofKeys(cands map[string]*HostCand, need []string) []HostKey {
	var keys []HostKey
	for _, n := range need {
		for svc := range cands[n].MetricServices {
			keys = append(keys, HostKey{Name: n, Service: svc})
		}
	}
	return keys
}
