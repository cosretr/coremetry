package api

// problems_read_filters.go — v0.10.706. /api/problems'ın OKUMA-ANI süzgeçleri:
// öncelik (v0.5.210, api.go'dan buraya bayt-bayt taşındı) ve kategori
// (Dynatrace paritesi #5). İkisi de zenginleştirmeden SONRA çalışır çünkü
// Problem.Priority / Problem.Category CH kolonu değil, saf türetimdir ve
// SQL'e inemez. api.go BÜYÜMEZ kuralı: mantık burada, api.go tek satır.

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// parseProblemCategories — ?category=csv → (liste, küme). Boş/bilinmeyen =
// tam sözlük (süzgeç yok) — normalizeInboxSet sözleşmesi.
func parseProblemCategories(raw string) ([]string, map[string]bool) {
	cats := normalizeInboxSet(raw, chstore.ProblemCategories)
	m := make(map[string]bool, len(cats))
	for _, c := range cats {
		m[c] = true
	}
	return cats, m
}

// filterProblemsByPriority — Priority chip filter, applied AFTER enrich
// because Problem.Priority is populated by EnrichProblemsWithPriority, not
// stored on the CH row. Default "P3" matches the frontend's fallback for
// un-bucketed rows so the chip behaviour is consistent across read and render.
func filterProblemsByPriority(probs []chstore.Problem, prios []string, prioMap map[string]bool) []chstore.Problem {
	if len(prios) == 0 {
		return probs
	}
	keep := make([]chstore.Problem, 0, len(probs))
	for _, p := range probs {
		bucket := p.Priority
		if bucket == "" {
			bucket = "P3"
		}
		if prioMap[bucket] {
			keep = append(keep, p)
		}
	}
	return keep
}

// filterProblemsByCategory — tam sözlük = süzgeç yok; alt küme = yalnız o
// kategoriler (Category boşsa satır düşer: zenginleştirme koşmadıysa bu
// yol zaten çalışmaz).
func filterProblemsByCategory(probs []chstore.Problem, cats []string, catMap map[string]bool) []chstore.Problem {
	if len(cats) >= len(chstore.ProblemCategories) {
		return probs
	}
	keep := make([]chstore.Problem, 0, len(probs))
	for _, p := range probs {
		if catMap[p.Category] {
			keep = append(keep, p)
		}
	}
	return keep
}

// narrowProblemScan — takım ve cluster süzgecini SQL'e inen servis kümesine
// çevirir (v0.9.342). Katalog ya da cluster eşlemesi okunamazsa HATA döner:
// eskiden SQL süzgeci atlanıyor, aşağıdaki Go süzgeci de aynı boş veriye
// baktığı için bütün satırları eliyordu; sayfa "açık Problem yok" diyordu.
func (s *Server) narrowProblemScan(ctx context.Context, scan *chstore.ProblemFilter, ownerTeam, sreTeam, cluster string) error {
	if ownerTeam != "" || sreTeam != "" {
		mds, err := s.store.ListServiceMetadata(ctx)
		if err != nil {
			return fmt.Errorf("team filter: %w", err)
		}
		scan.Services = servicesForTeam(s.teamAliasesCtx(ctx), mds, ownerTeam, sreTeam)
		// v0.9.1345 — db özneleri bu listede OLAMAZ (liste servis adlarından
		// kuruluyor, onların `service` alanı bir DBSubjectID). Sahiplikleri
		// TÜRETİLİYOR: SQL daraltmasından geçerler, kesin eşleştirmeyi
		// matchesTeamFilter geçişi yapar.
		scan.ServicesAllowDBSubjects = true
	}
	if cluster == "" {
		return nil
	}
	cm, err := s.store.GetServiceClusterMap(ctx, time.Hour)
	if err != nil {
		return fmt.Errorf("cluster filter: %w", err)
	}
	scan.Services = intersectServices(scan.Services, servicesInCluster(cm, cluster))
	return nil
}

// servicesInCluster — SAF; asla nil dönmez (nil = kısıt yok).
func servicesInCluster(cm map[string][]string, cluster string) []string {
	out := make([]string, 0, 32)
	for svc, cs := range cm {
		if slices.Contains(cs, cluster) {
			out = append(out, svc)
		}
	}
	return out
}
