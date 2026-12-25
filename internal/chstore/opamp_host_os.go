package chstore

import "context"

// opamp_host_os.go — /hosts "Tür" kolonu (operatör 2026-12-25): sunucuda
// koşan ajanın / Collector'ın OpAMP kaydında BİLDİRDİĞİ işletim sistemi.
// Sürüm metni ("Red Hat Enterprise Linux …") metriklerde yok (ajan metriğe
// yalnız os.type basar), tek güvenilir yeri burası. Host adından çıkarım yok.

// HostOS — bir host'un bildirdiği os.type / os.description, olduğu gibi.
type HostOS struct {
	Host, Type, Text string
}

// OpampHostOSCap — satır tavanı.
const OpampHostOSCap = 5000

// opampHostOSSQL — host başına en son görülen kayıt. Pod içinde koşan ajanın
// host.name'i pod adıdır, sunucuyu anlatmaz: dışarıda.
var opampHostOSSQL = `SELECT host_name,
	  JSONExtractString(description_json, 'non_identifying', 'os.type') AS os_type,
	  JSONExtractString(description_json, 'non_identifying', 'os.description') AS os_text
	FROM opamp_agents FINAL
	WHERE host_name != '' AND k8s_pod = '' AND forgotten = 0
	ORDER BY host_name, last_seen DESC
	LIMIT 1 BY host_name
	LIMIT ` + itoa(int64(OpampHostOSCap)) + `
	SETTINGS max_execution_time = 5`

// OpampHostOS — ajanı olan sunucuların bildirdiği işletim sistemi.
func (s *Store) OpampHostOS(ctx context.Context) ([]HostOS, error) {
	rows, err := s.conn.Query(ctx, opampHostOSSQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HostOS{}
	for rows.Next() {
		var h HostOS
		if err := rows.Scan(&h.Host, &h.Type, &h.Text); err != nil {
			return nil, err
		}
		if h.Type != "" || h.Text != "" {
			out = append(out, h)
		}
	}
	return out, rows.Err()
}
