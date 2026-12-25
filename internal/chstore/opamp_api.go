package chstore

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// opamp_api.go — OpAMP dilim 1d (docs/agent/opamp-server-design.md K8, K9):
// Settings → Agents okuma yüzeyi, cma_ token yönetimi ve S1 "forgotten"
// işareti. Yazma yolu (bağlantı satırları) opamp_rows.go'da kalır; bu dosya
// API'nin ve süpürücünün ek okumaları ile token satırlarının tek yazarıdır.
//
// Tablo düşük hacimli bir durum tablosudur (≤ 20k ajan tasarım hedefi, karar
// 7): liste okuması süzgeçten geçen satırları TAVANLI (OpampAgentListCap)
// çeker, türetilmiş sağlık süzgeci ve sayfalama API'de yapılır — sağlık S5
// önceliği Go'da (opamp.DeriveHealth) tek yerde durur, SQL'de ikinci kopyası
// yazılmaz.

// OpampAgentListCap — liste okumasının satır tavanı.
const OpampAgentListCap = 20000

// OpampAgentFilter — liste süzgeçleri (hepsi SQL parametresi).
type OpampAgentFilter struct {
	Env              string
	Kind             string
	Connected        string // "" | "1" | "0"
	TokenID          string // bu token / paketle bağlananlar
	Search           string // host / pod / uid / servis adında alt dize
	IncludeForgotten bool
}

// opampAgentListWhere — süzgeç → WHERE gövdesi + argümanlar (SAF; test pinler).
func opampAgentListWhere(f OpampAgentFilter) (string, []any) {
	conds := []string{"1 = 1"}
	var args []any
	if !f.IncludeForgotten {
		conds = append(conds, "forgotten = 0")
	}
	if f.Env != "" {
		conds = append(conds, "env = ?")
		args = append(args, f.Env)
	}
	if f.Kind != "" {
		conds = append(conds, "agent_kind = ?")
		args = append(args, f.Kind)
	}
	if f.TokenID != "" {
		conds = append(conds, "token_id = ?")
		args = append(args, f.TokenID)
	}
	switch f.Connected {
	case "1":
		conds = append(conds, "connected = 1")
	case "0":
		conds = append(conds, "connected = 0")
	}
	if f.Search != "" {
		conds = append(conds, "(positionCaseInsensitive(host_name, ?) > 0 OR positionCaseInsensitive(k8s_pod, ?) > 0 OR positionCaseInsensitive(instance_uid, ?) > 0 OR positionCaseInsensitive(service_name, ?) > 0)")
		args = append(args, f.Search, f.Search, f.Search, f.Search)
	}
	return strings.Join(conds, " AND "), args
}

// opampAgentLightCols — liste için description/health/packages JSON'u
// taşımayan sütun listesi; tarama sırası opampAgentCols ile aynı.
var opampAgentLightCols = strings.NewReplacer(
	"description_json,", "'' AS description_json,",
	"health_json,", "'' AS health_json,",
	"packages_json,", "'' AS packages_json,",
).Replace(opampAgentCols)

func scanOpampAgent(sc rowScanner) (OpampAgentRow, error) {
	var r OpampAgentRow
	var conn, forgotten uint8
	err := sc.Scan(&r.InstanceUID, &r.ServiceName, &r.ServiceVersion, &r.AgentKind, &r.Env, &r.Fleet,
		&r.HostName, &r.HostID, &r.K8sCluster, &r.K8sNamespace, &r.K8sPod, &r.K8sPodUID, &r.EntityID,
		&r.DescriptionJSON, &r.Capabilities, &r.FirstSeen, &r.LastSeen, &conn, &r.Pod, &r.Transport,
		&r.TokenID, &r.Health, &r.HealthJSON, &r.LastError, &r.ConfigStatus, &r.ConfigStatusAt,
		&r.DesiredHash, &r.AppliedHash, &r.EffectiveHash, &r.PackagesJSON, &forgotten, &r.Version)
	r.Connected, r.Forgotten = conn == 1, forgotten == 1
	return r, err
}

// ListOpampAgents — süzgeçten geçen satırlar (hafif sütunlar), en çok
// OpampAgentListCap. capped=true → tavana çarpıldı.
func (s *Store) ListOpampAgents(ctx context.Context, f OpampAgentFilter) ([]OpampAgentRow, bool, error) {
	where, args := opampAgentListWhere(f)
	rows, err := s.conn.Query(ctx, `SELECT `+opampAgentLightCols+`
		FROM opamp_agents FINAL
		WHERE `+where+`
		ORDER BY instance_uid
		LIMIT `+itoa(int64(OpampAgentListCap+1))+`
		SETTINGS max_execution_time = 10`, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	var out []OpampAgentRow
	for rows.Next() {
		r, err := scanOpampAgent(rows)
		if err != nil {
			return nil, false, err
		}
		out = append(out, r)
	}
	capped := len(out) > OpampAgentListCap
	if capped {
		out = out[:OpampAgentListCap]
	}
	return out, capped, rows.Err()
}

// LoadOpampAgents — tam satırlar (description_json dahil), uid listesiyle;
// sayfanın issue sayımı için. Tavan 500.
func (s *Store) LoadOpampAgents(ctx context.Context, uids []string) (map[string]OpampAgentRow, error) {
	out := map[string]OpampAgentRow{}
	if len(uids) == 0 {
		return out, nil
	}
	if len(uids) > 500 {
		uids = uids[:500]
	}
	rows, err := s.conn.Query(ctx, `SELECT `+opampAgentCols+`
		FROM opamp_agents FINAL
		WHERE has(?, instance_uid)
		LIMIT 500
		SETTINGS max_execution_time = 10`, uids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		r, err := scanOpampAgent(rows)
		if err != nil {
			return nil, err
		}
		out[r.InstanceUID] = r
	}
	return out, rows.Err()
}

// OpampAgentEvents — ajanın son olayları, yeniden eskiye.
func (s *Store) OpampAgentEvents(ctx context.Context, uid string, limit int) ([]OpampAgentEvent, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.conn.Query(ctx, `
		SELECT time, instance_uid, kind, pod, detail_json
		FROM opamp_agent_events
		WHERE instance_uid = ?
		ORDER BY time DESC
		LIMIT `+itoa(int64(limit))+`
		SETTINGS max_execution_time = 10`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OpampAgentEvent
	for rows.Next() {
		var e OpampAgentEvent
		if err := rows.Scan(&e.Time, &e.InstanceUID, &e.Kind, &e.Pod, &e.DetailJSON); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// OpampMarkForgotten — S1: before'dan beri görülmeyen bağlantısız satırlar
// forgotten=1 olur. Tam satır taşınır, version+1 (OpampMarkOffline ile aynı
// gerekçe: bu arada yeniden bağlanan ajanın canlı satırı ezilmez; canlı
// yazıcı bağlanınca forgotten'ı 0'a çeker). Etkilenen satır sayısı döner.
func (s *Store) OpampMarkForgotten(ctx context.Context, before time.Time) (int, error) {
	const where = "connected = 0 AND forgotten = 0 AND last_seen < ?"
	var n uint64
	if err := s.conn.QueryRow(ctx, `SELECT count() FROM opamp_agents FINAL WHERE `+where+`
		SETTINGS max_execution_time = 10`, before.UTC()).Scan(&n); err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, nil
	}
	if err := s.conn.Exec(ctx, `INSERT INTO opamp_agents
		SELECT * REPLACE (toUInt8(1) AS forgotten, version + 1 AS version)
		FROM (
			SELECT * FROM opamp_agents FINAL WHERE `+where+`
		)
		SETTINGS max_execution_time = 20`, before.UTC()); err != nil {
		return 0, err
	}
	return int(n), nil
}

// OpampTokenRecord — opamp_agent_tokens tam satırı (token_hash API'ye
// çıkmaz; json etiketi yok, handler kendi görünümünü kurar).
type OpampTokenRecord struct {
	ID         string
	Name       string
	Prefix     string
	TokenHash  string
	ScopeEnv   string
	ScopeFleet string
	CreatedBy  string
	CreatedAt  time.Time
	ExpiresAt  time.Time // sıfır = süresiz
	Revoked    bool
}

const opampTokenCols = `id, name, prefix, token_hash, scope_env, scope_fleet, created_by, created_at, expires_at, revoked`

func scanOpampToken(sc rowScanner) (OpampTokenRecord, error) {
	var t OpampTokenRecord
	var rev uint8
	err := sc.Scan(&t.ID, &t.Name, &t.Prefix, &t.TokenHash, &t.ScopeEnv, &t.ScopeFleet, &t.CreatedBy, &t.CreatedAt, &t.ExpiresAt, &rev)
	t.Revoked = rev == 1
	if t.ExpiresAt.Unix() <= 0 {
		t.ExpiresAt = time.Time{}
	}
	return t, err
}

// ListOpampTokens — hepsi (iptal edilmişler dahil, denetim izi), yeniden eskiye.
func (s *Store) ListOpampTokens(ctx context.Context) ([]OpampTokenRecord, error) {
	rows, err := s.conn.Query(ctx, `SELECT `+opampTokenCols+`
		FROM opamp_agent_tokens FINAL
		ORDER BY created_at DESC
		LIMIT 5000
		SETTINGS max_execution_time = 10`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OpampTokenRecord
	for rows.Next() {
		t, err := scanOpampToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// OpampAgentsByToken — kimliği prefix ile başlayan token başına kayıtlı ajan sayısı.
func (s *Store) OpampAgentsByToken(ctx context.Context, prefix string) (map[string]uint64, error) {
	rows, err := s.conn.Query(ctx, `
		SELECT token_id, count()
		FROM opamp_agents FINAL
		WHERE startsWith(token_id, ?)
		GROUP BY token_id
		LIMIT 5000
		SETTINGS max_execution_time = 10`, prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]uint64{}
	for rows.Next() {
		var id string
		var n uint64
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// WriteOpampToken — tam satır (oluşturma ve iptal tombstone'u).
func (s *Store) WriteOpampToken(ctx context.Context, t OpampTokenRecord) error {
	batch, err := s.conn.PrepareBatch(ctx, "INSERT INTO opamp_agent_tokens ("+opampTokenCols+", version)")
	if err != nil {
		return err
	}
	exp := t.ExpiresAt
	if exp.IsZero() {
		exp = time.Unix(0, 0)
	}
	if err := batch.Append(t.ID, t.Name, t.Prefix, t.TokenHash, t.ScopeEnv, t.ScopeFleet, t.CreatedBy,
		t.CreatedAt.UTC(), exp.UTC(), b2u(t.Revoked), uint64(time.Now().UnixNano())); err != nil {
		return err
	}
	return batch.Send()
}

// ErrOpampTokenNotFound — iptal edilecek token yok.
var ErrOpampTokenNotFound = errors.New("opamp token bulunamadı")

// RevokeOpampToken — tombstone: tam satır revoked=1 ile yeniden yazılır
// (kayıt denetim izi olarak kalır). Zaten iptal edilmişse yazmaz.
func (s *Store) RevokeOpampToken(ctx context.Context, id string) (OpampTokenRecord, error) {
	t, err := scanOpampToken(s.conn.QueryRow(ctx, `SELECT `+opampTokenCols+`
		FROM opamp_agent_tokens FINAL
		WHERE id = ?
		LIMIT 1
		SETTINGS max_execution_time = 5`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return OpampTokenRecord{}, ErrOpampTokenNotFound
		}
		return OpampTokenRecord{}, err
	}
	if t.Revoked {
		return t, nil
	}
	t.Revoked = true
	return t, s.WriteOpampToken(ctx, t)
}
