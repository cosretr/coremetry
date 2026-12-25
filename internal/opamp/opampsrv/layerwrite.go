package opampsrv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/opamp"
)

// layerwrite.go — katman revizyonu yazımı (API yayını ve klona taşınan host
// katmanı aynı yoldan geçer).

// RevisionAborted — geçmişteki işaret satırı: aynı numaralı revizyon yazıldı
// ama katman satırı yazılamadan süreç öldü; hiç yayına girmedi.
const RevisionAborted = "aborted"

// RevisionRollback — "Geri al": önceki gövdenin yeniden yayını; bekletilmez (rollout.go).
const RevisionRollback = "rollback"

// LayerWriter — revizyon + katman satırı yazımı.
type LayerWriter interface {
	WriteOpampConfigLayer(ctx context.Context, l chstore.OpampConfigLayer) error
	InsertOpampConfigRevision(ctx context.Context, r chstore.OpampConfigRevision) error
	ListOpampConfigRevisions(ctx context.Context, layerID string) ([]chstore.OpampConfigRevision, error)
}

// NeverLive — geçmişten, hiç yayına girmemiş revizyon numaraları. current =
// katman satırının revizyonu; ondan büyük numara yarıda kalmış yazımdır.
func NeverLive(revs []chstore.OpampConfigRevision, current uint32) map[uint32]bool {
	out := map[uint32]bool{}
	for _, r := range revs {
		if r.Revision > current || r.Action == RevisionAborted {
			out[r.Revision] = true
		}
	}
	return out
}

// CommitLayer — revizyon → katman satırı. İki ayrı INSERT'tir: arada ölen
// süreç geçmişte yayına girmemiş bir revizyon bırakır. Numarası yeniden
// kullanılmaz ve sonraki yazım onu RevisionAborted ile işaretler (katman
// numarası onu geçince artık ayırt edilemezdi). rev'in LayerID ve Revision
// alanları burada dolar; dönen değer yayındaki numaradır.
func CommitLayer(ctx context.Context, st LayerWriter, row chstore.OpampConfigLayer, rev chstore.OpampConfigRevision) (uint32, error) {
	revs, err := st.ListOpampConfigRevisions(ctx, row.ID)
	if err != nil {
		return 0, err
	}
	next, marked := row.Revision+1, map[uint32]bool{}
	for _, r := range revs {
		next = max(next, r.Revision+1)
		if r.Action == RevisionAborted {
			marked[r.Revision] = true
		}
	}
	for n := range NeverLive(revs, row.Revision) {
		if marked[n] {
			continue
		}
		if err := st.InsertOpampConfigRevision(ctx, chstore.OpampConfigRevision{LayerID: row.ID, Revision: n,
			Action: RevisionAborted, Author: rev.Author, CreatedAt: rev.CreatedAt}); err != nil {
			return 0, err
		}
	}
	rev.LayerID, rev.Revision = row.ID, next
	if err := st.InsertOpampConfigRevision(ctx, rev); err != nil {
		return 0, err
	}
	row.Revision, row.BodyHash, row.Active, row.PendingJSON = next, rev.BodyHash, rev.BodyHash != "", ""
	row.UpdatedBy, row.UpdatedAt, row.LastAction = rev.Author, rev.CreatedAt, rev.Action
	return next, st.WriteOpampConfigLayer(ctx, row)
}

// cloneAuthor — klona taşınan katmanın yazanı (geçmişte ve listede görünür).
const cloneAuthor = "coremetry (yeni kimlik)"

// inheritHostOff — S1: old'un yayındaki host katmanı ajanı ya da enjeksiyonu
// kapatıyorsa aynı gövde next için de yayınlanır. Kapatmayan host katmanı
// taşınmaz. Yeni bir karar değil, var olan kapatmanın sürmesidir: ikinci onay
// istenmez, açmak normal onay yolundan geçer.
func (s *Server) inheritHostOff(ctx context.Context, old, next string, now time.Time) (bool, error) {
	if ok, err := s.store.OpampConfigTablesReady(ctx); err != nil || !ok {
		return false, err
	}
	rows, err := s.store.ListOpampConfigLayers(ctx, false)
	if err != nil {
		return false, err
	}
	byID := make(map[string]chstore.OpampConfigLayer, len(rows))
	for _, r := range rows {
		byID[r.ID] = r
	}
	copied := false
	for _, r := range rows {
		var sel opamp.Selector
		if !r.Active || r.Scope != string(opamp.ScopeHost) || json.Unmarshal([]byte(r.SelectorJSON), &sel) != nil || sel.UID != old {
			continue
		}
		bodies, err := s.store.LoadOpampBlobs(ctx, []string{r.BodyHash})
		if err != nil {
			return false, err
		}
		in, err := opamp.ParseIntent([]byte(bodies[r.BodyHash]))
		if err != nil {
			return false, fmt.Errorf("katman %s r%d: %w", r.ID, r.Revision, err)
		}
		if in.Agent != "off" && in.Instrumentation != "off" {
			continue
		}
		l, err := opamp.NewLayer(opamp.ScopeHost, r.Name, opamp.Selector{Env: sel.Env, UID: next})
		if err != nil {
			return false, err
		}
		copied = true
		if have := byID[l.ID]; have.Revision > 0 {
			continue // önceki deneme yazdı; operatörün sonraki kararı ezilmez
		}
		if len(rows) >= chstore.OpampLayerCap {
			return false, errors.New("katman tavanına ulaşıldı")
		}
		sj, err := json.Marshal(l.Selector)
		if err != nil {
			return false, err
		}
		rev, err := CommitLayer(ctx, s.store, chstore.OpampConfigLayer{ID: l.ID, Name: l.Name, Scope: string(l.Scope),
			SelectorJSON: string(sj), FileKey: l.FileKey},
			chstore.OpampConfigRevision{Action: "publish", BodyHash: r.BodyHash, Author: cloneAuthor,
				Comment: "Aynı kimliği kullanan ajana yeni kimlik verildi; " + old + " kapalıydı", CreatedAt: now})
		if err != nil {
			return false, err
		}
		if err := PublishConfig(ctx, s.cache, s.opt.DB, l.ID, rev); err != nil {
			log.Printf("[opamp] host katmanı bildirimi: %v", err)
		}
	}
	return copied, nil
}
