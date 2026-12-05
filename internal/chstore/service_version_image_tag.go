package chstore

// service_version_image_tag.go — v0.10.2564: service_version_5m `image_tag`
// kolonu (sürüm = konteyner imaj tag'i; deploys.go effectiveVersionExpr).
//
// Prod ~70 milyar span / 30 gün: ham spans üstünde backfill YOK, MV'yi düşürüp
// yeniden kurmak (45 günlük deploy tarihçesi) YOK. Çalışan kurulum YERİNDE
// göçer — sampling-weight Phase 2 / spanmetrics mekanizması:
//
//	ALTER TABLE `<inner>` [ON CLUSTER] ADD COLUMN IF NOT EXISTS
//	    image_tag SimpleAggregateFunction(max, String) CODEC(ZSTD(3))
//	ALTER TABLE service_version_5m[_local] [ON CLUSTER] MODIFY QUERY <canonical SELECT>
//	ALTER TABLE service_version_5m [ON CLUSTER] ADD COLUMN IF NOT EXISTS
//	    image_tag SimpleAggregateFunction(max, String)          -- küme: Distributed sarmalayıcı
//
// Yeni SELECT `version`'ı deployKeyExpr ile yazar (imaj tag'i → service.version;
// Helm / label halkaları düştü — label'dan gelen anahtar boşa düşer, yeni bir
// boş-olmayan anahtar DOĞMAZ, göç anında hayalet deploy yok). Eski satırların
// image_tag'i '' → o sürümler rollout_events'ten çözülür ya da sürümsüz
// görünür (resolveDeploys). Her adım idempotent; hata eski sorguyu bırakır,
// sonraki boot yeniden dener. Geri alma: MODIFY QUERY eski SELECT ile (kolon
// kalabilir, okumalar svImageTagReady=false iken onu anmaz).

import (
	"context"
	"fmt"
	"log"
	"time"
)

const (
	svImageTagMV       = "service_version_5m"
	svImageTagCol      = "image_tag"
	svImageTagType     = "SimpleAggregateFunction(max, String)"
	svWeightedCountCol = "w_span_count_state"
)

// svImageTagInnerAlter — SAF: iç tablo DDL'i (ON CLUSTER çağırandan).
func svImageTagInnerAlter(inner, on string) string {
	return "ALTER TABLE `" + inner + "`" + on + " ADD COLUMN IF NOT EXISTS " + svImageTagCol + " " + svImageTagType + " CODEC(ZSTD(3))"
}

// svImageTagWrapperAlter — SAF: küme sarmalayıcısı DDL'i.
func svImageTagWrapperAlter(mv, on string) string {
	return "ALTER TABLE " + mv + on + " ADD COLUMN IF NOT EXISTS " + svImageTagCol + " " + svImageTagType
}

// svImageTagDDL — SAF: MODIFY QUERY'nin kaynağı olan kanonik CREATE; MV
// ağırlıklı state'i zaten yazıyorsa (sampling Phase 2) ağırlıklı biçim —
// aksi hâlde yeni SELECT iç tabloyla eşleşmez ve ingest kapısı durdurur.
func svImageTagDDL(weighted bool) string {
	ddl := canonicalMVDDL(svImageTagMV)
	if weighted {
		ddl = weightMVDDL(ddl)
	}
	return ddl
}

// applyServiceVersionImageTagOnce — arka planda, boot'tan sonra (New başlatır;
// ağırlıklı MV göçünden ÖNCE koşar ki ikisinin MODIFY QUERY'si yarışmasın).
func (s *Store) applyServiceVersionImageTagOnce() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	migrated, err := s.migrateServiceVersionImageTag(ctx)
	switch {
	case err != nil:
		log.Printf("[deploys] %s.%s: %v — eski sorgu kaldı, sürüm okumaları tag'siz; sonraki boot yeniden dener", svImageTagMV, svImageTagCol, err)
	case migrated:
		log.Printf("[deploys] %s.%s yerinde eklendi (tarihçe korundu)", svImageTagMV, svImageTagCol)
	}
}

func (s *Store) migrateServiceVersionImageTag(ctx context.Context) (bool, error) {
	storage := s.mvStorageName(svImageTagMV)
	if exists, err := s.objectExistsAnyHost(ctx, storage); err != nil || !exists {
		return false, err
	}
	// MV'nin kolon listesi sorgusunu izler: her host'ta varsa MODIFY QUERY
	// her yerde inmiş demektir (taze kurulum: CREATE'ten).
	if ok, err := s.columnPresentAllHosts(ctx, storage, svImageTagCol); err != nil || ok {
		if ok {
			if err = s.ensureSVImageTagWrapper(ctx); err == nil {
				s.svImageTagReady.Store(true)
			}
		}
		return false, err
	}
	inner, err := s.mvInnerName(ctx, storage)
	if err != nil {
		return false, err
	}
	on := s.onCluster()
	if err := s.conn.Exec(ctx, svImageTagInnerAlter(inner, on)); err != nil {
		return false, fmt.Errorf("inner ADD COLUMN: %w", err)
	}
	weighted, err := s.columnPresentAllHosts(ctx, storage, svWeightedCountCol)
	if err != nil {
		return false, err
	}
	sel := mvSelectBody(s.adaptDDL(svImageTagDDL(weighted))[0])
	if sel == "" {
		return false, fmt.Errorf("could not extract SELECT")
	}
	// INGEST KAPISI: yeni SELECT'in çıktısı iç tabloyla eşleşmiyorsa her
	// span INSERT'i düşerdi (v0.8.186 sınıfı).
	if err := s.weightedQueryMatchesInner(ctx, sel, inner); err != nil {
		return false, err
	}
	if err := s.conn.Exec(ctx, "ALTER TABLE "+storage+on+" MODIFY QUERY "+sel); err != nil {
		return false, fmt.Errorf("MODIFY QUERY: %w", err)
	}
	if err := s.ensureSVImageTagWrapper(ctx); err != nil {
		return false, err
	}
	ok, err := s.columnPresentAllHosts(ctx, storage, svImageTagCol)
	if err == nil && !ok {
		err = fmt.Errorf("MODIFY QUERY not visible on every host yet")
	}
	if ok {
		s.svImageTagReady.Store(true)
	}
	return ok, err
}

// ensureSVImageTagWrapper — küme: Distributed sarmalayıcı kendi kolon
// listesini taşır (v0.8.162 sınıfı).
func (s *Store) ensureSVImageTagWrapper(ctx context.Context) error {
	if !s.clusterMode() || !highVolumeTables[svImageTagMV] {
		return nil
	}
	if exists, err := s.objectExistsAnyHost(ctx, svImageTagMV); err != nil || !exists {
		return err
	}
	if ok, err := s.columnPresentAllHosts(ctx, svImageTagMV, svImageTagCol); err != nil || ok {
		return err
	}
	if err := s.conn.Exec(ctx, svImageTagWrapperAlter(svImageTagMV, s.onCluster())); err != nil {
		return fmt.Errorf("wrapper ADD COLUMN: %w", err)
	}
	return nil
}
