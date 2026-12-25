package chstore

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// opamp_config.go — OpAMP dilim 2a (docs/agent/opamp-server-design.md K5, K6):
// konfig katmanları ve değişmez revizyonları.
//
//	opamp_config_layers     RMT, ORDER BY layer_id — geçerli işaretçi
//	opamp_config_revisions  MergeTree, ORDER BY (layer_id, revision) — geçmiş
//	opamp_config_blobs      gövdeler (içerik adresli; dilim 1a)
//
// Yazma sırası: gövde → revizyon → katman. Katman satırı işleme noktasıdır;
// arada ölen süreç geride hiç yayına girmemiş bir revizyon bırakır, eksik
// geçmiş bırakmaz (sonraki yazım onu "aborted" satırıyla işaretler:
// opampsrv.CommitLayer). Yazmalar senkron INSERT (async insert beklemesi yok).

// OpampConfigTables — dilim 2a'nın tabloları. OpampTables'tan AYRI: ertelenen
// DDL sürerken envanter çalışmaya devam eder, yalnız konfig gönderimi bekler.
var OpampConfigTables = []string{"opamp_config_layers", "opamp_config_revisions"}

// OpampLayerCap — katman tavanı (host anahtarları dahil).
const OpampLayerCap = 5000

// OpampConfigTablesReady — iki konfig tablosu da var mı.
func (s *Store) OpampConfigTablesReady(ctx context.Context) (bool, error) {
	for _, t := range OpampConfigTables {
		ok, err := s.tableExists(ctx, t)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// OpampConfigLayer — opamp_config_layers tam satırı.
type OpampConfigLayer struct {
	ID           string
	Name         string
	Scope        string
	SelectorJSON string
	FileKey      string
	Revision     uint32
	BodyHash     string
	Active       bool
	UpdatedBy    string
	UpdatedAt    time.Time
	PendingJSON  string
	LastAction   string // yayındaki revizyonun işlemi; rollback bekletilmez
}

// OpampConfigRevision — opamp_config_revisions satırı.
type OpampConfigRevision struct {
	LayerID    string
	Revision   uint32
	Action     string // publish | rollback | remove | aborted
	BodyHash   string
	SourceRev  uint32 // rollback: gövdesi alınan revizyon
	Author     string
	ApprovedBy string
	Comment    string
	CreatedAt  time.Time
}

const opampLayerCols = `layer_id, name, scope, selector_json, file_key, revision, body_hash, active, updated_by, updated_at, pending_json, last_action`

func scanOpampLayer(sc rowScanner) (OpampConfigLayer, error) {
	var l OpampConfigLayer
	var active uint8
	err := sc.Scan(&l.ID, &l.Name, &l.Scope, &l.SelectorJSON, &l.FileKey, &l.Revision, &l.BodyHash, &active, &l.UpdatedBy, &l.UpdatedAt, &l.PendingJSON, &l.LastAction)
	l.Active = active == 1
	return l, err
}

// ListOpampConfigLayers — katmanlar; activeOnly → yalnız yayında olanlar.
func (s *Store) ListOpampConfigLayers(ctx context.Context, activeOnly bool) ([]OpampConfigLayer, error) {
	where := "1 = 1"
	if activeOnly {
		where = "active = 1"
	}
	rows, err := s.conn.Query(ctx, `SELECT `+opampLayerCols+`
		FROM opamp_config_layers FINAL
		WHERE `+where+`
		ORDER BY file_key, layer_id
		LIMIT `+itoa(int64(OpampLayerCap))+`
		SETTINGS max_execution_time = 10`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OpampConfigLayer
	for rows.Next() {
		l, err := scanOpampLayer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// GetOpampConfigLayer — tek katman; yoksa ok=false.
func (s *Store) GetOpampConfigLayer(ctx context.Context, id string) (OpampConfigLayer, bool, error) {
	l, err := scanOpampLayer(s.conn.QueryRow(ctx, `SELECT `+opampLayerCols+`
		FROM opamp_config_layers FINAL
		WHERE layer_id = ?
		LIMIT 1
		SETTINGS max_execution_time = 5`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return OpampConfigLayer{}, false, nil
	}
	return l, err == nil, err
}

// WriteOpampConfigLayer — tam satır (invariant 4).
func (s *Store) WriteOpampConfigLayer(ctx context.Context, l OpampConfigLayer) error {
	batch, err := s.conn.PrepareBatch(ctx, "INSERT INTO opamp_config_layers ("+opampLayerCols+", version)")
	if err != nil {
		return err
	}
	if err := batch.Append(l.ID, l.Name, l.Scope, l.SelectorJSON, l.FileKey, l.Revision, l.BodyHash, b2u(l.Active),
		l.UpdatedBy, l.UpdatedAt.UTC(), l.PendingJSON, l.LastAction, uint64(time.Now().UnixNano())); err != nil {
		return err
	}
	return batch.Send()
}

const opampRevisionCols = `layer_id, revision, action, body_hash, source_rev, author, approved_by, comment, created_at`

// InsertOpampConfigRevision — geçmişe tek satır; güncellenmez, silinmez.
func (s *Store) InsertOpampConfigRevision(ctx context.Context, r OpampConfigRevision) error {
	batch, err := s.conn.PrepareBatch(ctx, "INSERT INTO opamp_config_revisions ("+opampRevisionCols+")")
	if err != nil {
		return err
	}
	if err := batch.Append(r.LayerID, r.Revision, r.Action, r.BodyHash, r.SourceRev, r.Author, r.ApprovedBy, r.Comment, r.CreatedAt.UTC()); err != nil {
		return err
	}
	return batch.Send()
}

// ListOpampConfigRevisions — yeniden eskiye, en çok 200.
func (s *Store) ListOpampConfigRevisions(ctx context.Context, layerID string) ([]OpampConfigRevision, error) {
	rows, err := s.conn.Query(ctx, `SELECT `+opampRevisionCols+`
		FROM opamp_config_revisions
		WHERE layer_id = ?
		ORDER BY revision DESC, created_at DESC
		LIMIT 200
		SETTINGS max_execution_time = 10`, layerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OpampConfigRevision
	for rows.Next() {
		var r OpampConfigRevision
		if err := rows.Scan(&r.LayerID, &r.Revision, &r.Action, &r.BodyHash, &r.SourceRev, &r.Author, &r.ApprovedBy, &r.Comment, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// LoadOpampBlobs — gövdeler hash ile; bulunmayan hash map'te yoktur.
func (s *Store) LoadOpampBlobs(ctx context.Context, hashes []string) (map[string]string, error) {
	out := map[string]string{}
	if len(hashes) == 0 {
		return out, nil
	}
	rows, err := s.conn.Query(ctx, `SELECT hash, body
		FROM opamp_config_blobs FINAL
		WHERE has(?, hash)
		LIMIT `+itoa(int64(OpampLayerCap))+`
		SETTINGS max_execution_time = 10`, hashes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var h, b string
		if err := rows.Scan(&h, &b); err != nil {
			return nil, err
		}
		out[h] = b
	}
	return out, rows.Err()
}

// OpampLastConfigStatus — ajanın son config_status olayı (hata metni ajan
// satırında tutulmaz). Yoksa ok=false.
func (s *Store) OpampLastConfigStatus(ctx context.Context, uid string) (OpampAgentEvent, bool, error) {
	var e OpampAgentEvent
	err := s.conn.QueryRow(ctx, `SELECT time, instance_uid, kind, pod, detail_json
		FROM opamp_agent_events
		WHERE instance_uid = ? AND kind = 'config_status'
		ORDER BY time DESC
		LIMIT 1
		SETTINGS max_execution_time = 5`, uid).Scan(&e.Time, &e.InstanceUID, &e.Kind, &e.Pod, &e.DetailJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return OpampAgentEvent{}, false, nil
	}
	return e, err == nil, err
}
