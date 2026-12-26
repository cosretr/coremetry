package chstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// opamp_rows.go — OpAMP dilim 1b: opamp_agents / opamp_agent_events /
// opamp_config_blobs okuma-yazma ve opamp_agent_tokens okuması
// (docs/agent/opamp-server-design.md K3, K5).
//
// Yazma yolu: satırları bağlantının sahibi pod bellekte tutar ve tam satır
// yazar (invariant 4); yazıcı internal/opamp/opampsrv'de 200 ms'lik toplu
// gönderim yapar. Bu yüzden INSERT'ler SENKRON — async insert'in 500 ms+
// bekleme penceresi "kopma 1 sn'de görünür" ölçütünü yerdi; hacim pod başına
// saniyede birkaç toplu INSERT (telemetri yolu değil).

// OpampAgentRow — opamp_agents tam satırı.
type OpampAgentRow struct {
	InstanceUID     string
	ServiceName     string
	ServiceVersion  string
	AgentKind       string
	Env             string
	Fleet           string
	HostName        string
	HostID          string
	K8sCluster      string
	K8sNamespace    string
	K8sPod          string
	K8sPodUID       string
	EntityID        string
	DescriptionJSON string
	Capabilities    uint64
	FirstSeen       time.Time
	LastSeen        time.Time
	Connected       bool
	Pod             string
	Transport       string
	TokenID         string
	Health          int8
	HealthJSON      string
	LastError       string
	ConfigStatus    string
	ConfigStatusAt  time.Time
	DesiredHash     string
	AppliedHash     string
	EffectiveHash   string
	PackagesJSON    string
	Forgotten       bool
	Version         uint64 // 0 → yazım anı (ns)
}

// OpampAgentEvent — opamp_agent_events satırı (yalnız değişiklik).
type OpampAgentEvent struct {
	Time        time.Time
	InstanceUID string
	Kind        string
	Pod         string
	DetailJSON  string
}

// OpampConfigBlob — içerik adresli konfig gövdesi.
type OpampConfigBlob struct {
	Hash        string
	ContentType string
	Body        string
}

// OpampToken — opamp_agent_tokens satırı (düz token yok, yalnız hash).
type OpampToken struct {
	ID         string
	Name       string
	TokenHash  string
	ScopeEnv   string
	ScopeFleet string
	ExpiresAt  time.Time // sıfır = süresiz
	Revoked    bool
}

const opampAgentCols = `instance_uid, service_name, service_version, agent_kind, env, fleet,
	host_name, host_id, k8s_cluster, k8s_namespace, k8s_pod, k8s_pod_uid, entity_id,
	description_json, capabilities, first_seen, last_seen, connected, pod, transport,
	token_id, health, health_json, last_error, config_status, config_status_at,
	desired_hash, applied_hash, effective_hash, packages_json, forgotten, version`

func b2u(b bool) uint8 {
	if b {
		return 1
	}
	return 0
}

// InsertOpampAgents — tam satırlar, tek toplu INSERT.
func (s *Store) InsertOpampAgents(ctx context.Context, rows []OpampAgentRow) error {
	if len(rows) == 0 {
		return nil
	}
	batch, err := s.conn.PrepareBatch(ctx, "INSERT INTO opamp_agents ("+opampAgentCols+")")
	if err != nil {
		return err
	}
	now := uint64(time.Now().UnixNano())
	for _, r := range rows {
		v := r.Version
		if v == 0 {
			v = now
		}
		if err := batch.Append(r.InstanceUID, r.ServiceName, r.ServiceVersion, r.AgentKind, r.Env, r.Fleet,
			r.HostName, r.HostID, r.K8sCluster, r.K8sNamespace, r.K8sPod, r.K8sPodUID, r.EntityID,
			r.DescriptionJSON, r.Capabilities, r.FirstSeen.UTC(), r.LastSeen.UTC(), b2u(r.Connected), r.Pod, r.Transport,
			r.TokenID, r.Health, r.HealthJSON, r.LastError, r.ConfigStatus, r.ConfigStatusAt.UTC(),
			r.DesiredHash, r.AppliedHash, r.EffectiveHash, r.PackagesJSON, b2u(r.Forgotten), v); err != nil {
			return err
		}
	}
	return batch.Send()
}

// InsertOpampEvents — olay satırları, tek toplu INSERT.
func (s *Store) InsertOpampEvents(ctx context.Context, evs []OpampAgentEvent) error {
	if len(evs) == 0 {
		return nil
	}
	batch, err := s.conn.PrepareBatch(ctx, "INSERT INTO opamp_agent_events (time, instance_uid, kind, pod, detail_json)")
	if err != nil {
		return err
	}
	for _, e := range evs {
		if err := batch.Append(e.Time.UTC(), e.InstanceUID, e.Kind, e.Pod, e.DetailJSON); err != nil {
			return err
		}
	}
	return batch.Send()
}

// InsertOpampBlobs — içerik adresli gövdeler (aynı hash RMT'de tek satıra iner).
func (s *Store) InsertOpampBlobs(ctx context.Context, blobs []OpampConfigBlob) error {
	if len(blobs) == 0 {
		return nil
	}
	batch, err := s.conn.PrepareBatch(ctx, "INSERT INTO opamp_config_blobs (hash, content_type, body, created_at, version)")
	if err != nil {
		return err
	}
	now := time.Now()
	for _, b := range blobs {
		if err := batch.Append(b.Hash, b.ContentType, b.Body, now.UTC(), uint64(now.UnixNano())); err != nil {
			return err
		}
	}
	return batch.Send()
}

// LoadOpampAgent — anahtar okuması (yeniden bağlanan ajanın first_seen,
// desired_hash gibi alanlarını taşımak için). Yoksa ok=false.
func (s *Store) LoadOpampAgent(ctx context.Context, uid string) (OpampAgentRow, bool, error) {
	var r OpampAgentRow
	var conn, forgotten uint8
	row := s.conn.QueryRow(ctx, `SELECT `+opampAgentCols+`
		FROM opamp_agents FINAL
		WHERE instance_uid = ?
		LIMIT 1
		SETTINGS max_execution_time = 5`, uid)
	err := row.Scan(&r.InstanceUID, &r.ServiceName, &r.ServiceVersion, &r.AgentKind, &r.Env, &r.Fleet,
		&r.HostName, &r.HostID, &r.K8sCluster, &r.K8sNamespace, &r.K8sPod, &r.K8sPodUID, &r.EntityID,
		&r.DescriptionJSON, &r.Capabilities, &r.FirstSeen, &r.LastSeen, &conn, &r.Pod, &r.Transport,
		&r.TokenID, &r.Health, &r.HealthJSON, &r.LastError, &r.ConfigStatus, &r.ConfigStatusAt,
		&r.DesiredHash, &r.AppliedHash, &r.EffectiveHash, &r.PackagesJSON, &forgotten, &r.Version)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return OpampAgentRow{}, false, nil
		}
		return OpampAgentRow{}, false, err
	}
	r.Connected, r.Forgotten = conn == 1, forgotten == 1
	return r, true, nil
}

// ActiveOpampTokens — iptal edilmemiş token'lar ve bütün kurulum paketleri
// (opamp.PackageTokenPrefix: kapanan paketle eklenmiş sunucu bağlı kalır).
// Tavan 5000: token ajan başına değil kapsam başınadır.
func (s *Store) ActiveOpampTokens(ctx context.Context) ([]OpampToken, error) {
	rows, err := s.conn.Query(ctx, `
		SELECT id, name, token_hash, scope_env, scope_fleet, expires_at, revoked
		FROM opamp_agent_tokens FINAL
		WHERE revoked = 0 OR startsWith(id, 'pkg_')
		ORDER BY revoked, created_at DESC
		LIMIT 5000
		SETTINGS max_execution_time = 10`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OpampToken
	for rows.Next() {
		var t OpampToken
		var rev uint8
		if err := rows.Scan(&t.ID, &t.Name, &t.TokenHash, &t.ScopeEnv, &t.ScopeFleet, &t.ExpiresAt, &rev); err != nil {
			return nil, err
		}
		t.Revoked = rev == 1
		if t.ExpiresAt.Unix() <= 0 {
			t.ExpiresAt = time.Time{}
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// OpampConnectedPods — WS ajanı bağlı görünen pod'lar (süpürücünün kira
// kontrolü için). Tavan 1000 pod.
func (s *Store) OpampConnectedPods(ctx context.Context) ([]string, error) {
	rows, err := s.conn.Query(ctx, `
		SELECT DISTINCT pod
		FROM opamp_agents FINAL
		WHERE connected = 1 AND transport = 'ws' AND pod != ''
		LIMIT 1000
		SETTINGS max_execution_time = 10`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// opampOfflineWhere — süpürücünün seçtiği bağlı satırlar: kirası düşen
// pod'un WS ajanları ya da last_seen'i httpBefore'dan eski HTTP ajanları.
// Değerler parametre; yalnız yapı sabit.
func opampOfflineWhere(pods []string, httpBefore time.Time) (string, []any) {
	var conds []string
	var args []any
	if len(pods) > 0 {
		conds = append(conds, "(transport = 'ws' AND has(?, pod))")
		args = append(args, pods)
	}
	if !httpBefore.IsZero() {
		conds = append(conds, "(transport = 'http' AND last_seen < ?)")
		args = append(args, httpBefore.UTC())
	}
	if len(conds) == 0 {
		return "", nil
	}
	return "connected = 1 AND (" + strings.Join(conds, " OR ") + ")", args
}

// OpampMarkOffline — seçilen satırlara `disconnected` olayı yazar, ardından
// satırları connected=0 ile yeniden yazar. Tam satır taşınır (invariant 4,
// `SELECT * REPLACE`); version eski satırın version+1'i: bu arada başka bir
// pod'a bağlanıp daha yeni satır yazan ajanın satırı EZİLMEZ (canlı yazıcı
// version'ı duvar saati ns'si, her zaman büyük). Etkilenen satır sayısı döner.
func (s *Store) OpampMarkOffline(ctx context.Context, pods []string, httpBefore time.Time, reason string) (int, error) {
	where, args := opampOfflineWhere(pods, httpBefore)
	if where == "" {
		return 0, nil
	}
	var n uint64
	if err := s.conn.QueryRow(ctx, `SELECT count() FROM opamp_agents FINAL WHERE `+where+`
		SETTINGS max_execution_time = 10`, args...).Scan(&n); err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, nil
	}
	evArgs := append([]any{reason}, args...)
	if err := s.conn.Exec(ctx, `INSERT INTO opamp_agent_events (time, instance_uid, kind, pod, detail_json)
		SELECT now64(3), instance_uid, 'disconnected', pod, concat('{"reason":"', ?, '"}')
		FROM opamp_agents FINAL WHERE `+where+`
		SETTINGS max_execution_time = 20`, evArgs...); err != nil {
		return 0, fmt.Errorf("opamp offline events: %w", err)
	}
	// İç sorgu şart: REPLACE takma adları (connected, version) aynı
	// seviyedeki WHERE'de sütunu gölgeler — `connected = 1` 0'a bakardı.
	if err := s.conn.Exec(ctx, `INSERT INTO opamp_agents
		SELECT * REPLACE (toUInt8(0) AS connected, version + 1 AS version)
		FROM (
			SELECT * FROM opamp_agents FINAL WHERE `+where+`
		)
		SETTINGS max_execution_time = 20`, args...); err != nil {
		return 0, fmt.Errorf("opamp offline rows: %w", err)
	}
	return int(n), nil
}
