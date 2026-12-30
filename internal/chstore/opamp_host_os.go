package chstore

import (
	"context"
	"strings"
)

// opamp_host_os.go — /hosts "Tür" kolonu (operatör 2026-12-25): sunucuda
// koşan ajanın / Collector'ın OpAMP kaydında BİLDİRDİĞİ işletim sistemi.
// Sürüm metni ("Red Hat Enterprise Linux …") metriklerde yok (ajan metriğe
// yalnız os.type basar), tek güvenilir yeri burası. Host adından çıkarım yok.

// 2026-12-30 (operatör): aynı okuma sunucuya kurulu Coremetry ajanının sürümünü
// de verir. Sunucuda ayrı bir Collector da kayıtlı olabilir: işletim sistemi en
// son görülen kayıttan, sürüm yalnız ajanın kendi kaydından gelir.

// HostOS — bir host'un bildirdiği os.type / os.description, olduğu gibi.
type HostOS struct {
	Host, Type, Text string
	// AgentVersion — Coremetry ajanının sürümü, baştaki "v" olmadan; "" = kayıtlı ajan yok.
	AgentVersion string
}

// HasOS — kayıt işletim sistemi bildiriyor. Yalnız sürüm taşıyan satır host
// türü kararlarında kanıt sayılmaz.
func (h HostOS) HasOS() bool { return h.Type != "" || h.Text != "" }

// OpampHostOSCap — satır tavanı.
const OpampHostOSCap = 5000

// hostAgentKind — Coremetry ajanının coremetry.agent.kind değeri (hostagent).
const hostAgentKind = "windows-agent"

// opampHostOSSQL — host başına en son görülen kayıt (ve ajanın kendi son
// kaydı). Pod içinde koşan ajanın host.name'i pod adıdır, sunucuyu anlatmaz:
// dışarıda.
var opampHostOSSQL = `SELECT host_name,
	  JSONExtractString(argMax(description_json, last_seen), 'non_identifying', 'os.type') AS os_type,
	  JSONExtractString(argMax(description_json, last_seen), 'non_identifying', 'os.description') AS os_text,
	  argMaxIf(service_version, last_seen, agent_kind = '` + hostAgentKind + `') AS agent_version
	FROM opamp_agents FINAL
	WHERE host_name != '' AND k8s_pod = '' AND forgotten = 0
	GROUP BY host_name
	ORDER BY host_name
	LIMIT ` + itoa(int64(OpampHostOSCap)) + `
	SETTINGS max_execution_time = 5`

// agentVersionText — SAF: "v1.0.26" ve "1.0.26" tek biçimde yazılır; sürüm
// numarası olmayan değer ("dev") olduğu gibi kalır.
func agentVersionText(v string) string {
	v = strings.TrimSpace(v)
	if len(v) > 1 && v[0] == 'v' && v[1] >= '0' && v[1] <= '9' {
		return v[1:]
	}
	return v
}

// OpampHostOS — ajanı olan sunucuların bildirdiği işletim sistemi ve ajan sürümü.
func (s *Store) OpampHostOS(ctx context.Context) ([]HostOS, error) {
	rows, err := s.conn.Query(ctx, opampHostOSSQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HostOS{}
	for rows.Next() {
		var h HostOS
		if err := rows.Scan(&h.Host, &h.Type, &h.Text, &h.AgentVersion); err != nil {
			return nil, err
		}
		h.AgentVersion = agentVersionText(h.AgentVersion)
		if h.HasOS() || h.AgentVersion != "" {
			out = append(out, h)
		}
	}
	return out, rows.Err()
}
