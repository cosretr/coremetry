package chstore

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strings"
	"time"
)

// InsertProfile stores a single pprof profile.
func (s *Store) InsertProfile(ctx context.Context, p *Profile) error {
	batch, err := s.ingestWriteConn().PrepareBatch(ctx, "INSERT INTO profiles")
	if err != nil {
		return fmt.Errorf("prepare profiles: %w", err)
	}
	if err := batch.Append(
		p.ProfileID, p.ServiceName, p.HostName, p.ProfileType,
		p.StartTime, p.DurationNs, string(p.PprofData), p.SampleCount,
		p.LabelsKeys, p.LabelsValues,
	); err != nil {
		return fmt.Errorf("append profile: %w", err)
	}
	return batch.Send()
}

// InsertProfiles stores the profiles of one upload in a single batch. Goes
// through async insert: at one upload per pod every 10 s a direct INSERT per
// request would create a part each.
func (s *Store) InsertProfiles(ctx context.Context, ps []*Profile) error {
	batch, err := s.ingestWriteConn().PrepareBatch(asyncInsertCtx(ctx), "INSERT INTO profiles")
	if err != nil {
		return fmt.Errorf("prepare profiles: %w", err)
	}
	for _, p := range ps {
		if err := batch.Append(
			p.ProfileID, p.ServiceName, p.HostName, p.ProfileType,
			p.StartTime, p.DurationNs, string(p.PprofData), p.SampleCount,
			p.LabelsKeys, p.LabelsValues,
		); err != nil {
			return fmt.Errorf("append profile: %w", err)
		}
	}
	return batch.Send()
}

type ProfileFilter struct {
	Service     string
	ProfileType string
	From, To    time.Time
	Limit       int
}

// ListProfiles returns recent profiles matching the filter (without payload).
func (s *Store) ListProfiles(ctx context.Context, f ProfileFilter) ([]ProfileRow, error) {
	var wc whereClause
	if !f.From.IsZero() {
		wc.add("start_time >= ?", f.From)
	}
	if !f.To.IsZero() {
		wc.add("start_time <= ?", f.To)
	}
	if f.Service != "" {
		wc.add("service_name = ?", f.Service)
	}
	if f.ProfileType != "" {
		wc.add("profile_type = ?", f.ProfileType)
	}
	if f.Limit == 0 {
		f.Limit = 100
	}
	rows, err := s.telemetryReadConn().Query(ctx, `
		SELECT profile_id, service_name, host_name, profile_type,
		       start_time, duration_ns, sample_count
		FROM profiles `+wc.sql()+`
		ORDER BY start_time DESC
		LIMIT ?`, append(wc.args, f.Limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProfileRow
	for rows.Next() {
		var p ProfileRow
		var t time.Time
		var durNs int64
		if err := rows.Scan(&p.ProfileID, &p.ServiceName, &p.HostName, &p.ProfileType,
			&t, &durNs, &p.SampleCount); err != nil {
			return nil, err
		}
		p.StartTime = t.UnixNano()
		p.DurationMs = durNs / 1_000_000
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetProfileBytes returns the raw pprof payload for a profile id.
func (s *Store) GetProfileBytes(ctx context.Context, id string) ([]byte, *ProfileRow, error) {
	// ClickHouse driver scans `String` columns into Go strings; convert after.
	var dataStr string
	var t time.Time
	var meta ProfileRow
	var durNs int64
	err := s.telemetryReadConn().QueryRow(ctx, `
		SELECT profile_id, service_name, host_name, profile_type,
		       start_time, duration_ns, sample_count, pprof_data
		FROM profiles WHERE profile_id = ? LIMIT 1`, id).
		Scan(&meta.ProfileID, &meta.ServiceName, &meta.HostName, &meta.ProfileType,
			&t, &durNs, &meta.SampleCount, &dataStr)
	if err != nil {
		return nil, nil, err
	}
	meta.StartTime = t.UnixNano()
	meta.DurationMs = durNs / 1_000_000
	return []byte(dataStr), &meta, nil
}

// ProfilePayload is a profile's raw bytes alongside the metadata
// needed to attribute hotspots back to a host / window.
type ProfilePayload struct {
	ProfileID   string
	ProfileType string
	StartTime   time.Time
	DurationNs  int64
	HostName    string
	Bytes       []byte
}

// spanProfileWhere — span penceresiyle çakışan profiller. ptype boşsa tip
// süzülmez. hosts span'in pod / sunucu adlarıdır: verilirse başka pod'un
// profili elenir, adı olmayan profil kalır; verilmezse süzgeç yoktur.
func spanProfileWhere(service string, spanStart, spanEnd time.Time, ptype string, hosts []string) (string, []any) {
	where := `
		WHERE service_name = ?
		  AND (
		    (duration_ns >  0 AND start_time <= ? AND addNanoseconds(start_time, duration_ns) >= ?)
		    OR
		    (duration_ns =  0 AND start_time >= ? AND start_time <= ?)
		  )`
	args := []any{service, spanEnd, spanStart, spanStart.Add(-profileSnapshotTolerance), spanEnd.Add(profileSnapshotTolerance)}
	if ptype != "" {
		where += `
		  AND profile_type = ?`
		args = append(args, ptype)
	}
	if keys := profileHostKeys(hosts); len(keys) > 0 {
		where += `
		  AND (host_name = '' OR lower(host_name) IN (?) OR lower(splitByChar('.', host_name)[1]) IN (?))`
		args = append(args, keys, keys)
	}
	return where, args
}

// profileHostKeys — küçük harf, tekrarsız; alan adlı sunucu adının kısa hali
// de eklenir (span "sunucu.alan", profil "SUNUCU" yazabilir). IP kısaltılmaz.
func profileHostKeys(hosts []string) []string {
	var out []string
	add := func(h string) {
		if h != "" && !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	for _, h := range hosts[:min(len(hosts), 4)] {
		h = strings.ToLower(strings.TrimSpace(h))
		add(h)
		if net.ParseIP(h) == nil {
			short, _, _ := strings.Cut(h, ".")
			add(short)
		}
	}
	return out
}

// IterateProfilesForSpan streams every CPU profile (summing types would add
// samples to allocated objects) whose sample window overlaps a span's window (same overlap rules as
// FindProfilesForSpan), handing the pprof bytes inline so the
// caller doesn't need a second GetProfileBytes per row.
// Removes the N+1 round-trip pattern in
// profileHotspotsForSpan (v0.5.340).
func (s *Store) IterateProfilesForSpan(ctx context.Context, service string, spanStart, spanEnd time.Time, hosts []string, fn func(ProfilePayload) error) error {
	where, args := spanProfileWhere(service, spanStart, spanEnd, "cpu", hosts)

	rows, err := s.telemetryReadConn().Query(ctx, `
		SELECT profile_id, profile_type, start_time, duration_ns,
		       host_name, pprof_data
		FROM profiles `+where+`
		ORDER BY start_time DESC
		LIMIT 20
		SETTINGS max_execution_time = 5`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p ProfilePayload
		var dataStr string
		if err := rows.Scan(&p.ProfileID, &p.ProfileType, &p.StartTime,
			&p.DurationNs, &p.HostName, &dataStr); err != nil {
			return err
		}
		p.Bytes = []byte(dataStr)
		if err := fn(p); err != nil {
			return err
		}
		p.Bytes = nil
	}
	return rows.Err()
}

// FindProfilesForSpan returns profiles related to a span's time window.
//
// Two cases:
//   - Ranged profiles (cpu, etc., duration_ns > 0): true overlap test
//     between [profile.start, profile.start+duration_ns] and [spanStart, spanEnd].
//   - Instantaneous profiles (heap, goroutine, alloc, duration_ns = 0):
//     the snapshot has no inherent window, so we pick those captured
//     within ±tolerance of the span — most recent first.
const profileSnapshotTolerance = 30 * time.Second

func (s *Store) FindProfilesForSpan(ctx context.Context, service string, spanStart, spanEnd time.Time, hosts []string) ([]ProfileRow, error) {
	where, args := spanProfileWhere(service, spanStart, spanEnd, "", hosts)

	rows, err := s.telemetryReadConn().Query(ctx, `
		SELECT profile_id, service_name, host_name, profile_type,
		       start_time, duration_ns, sample_count
		FROM profiles `+where+`
		ORDER BY start_time DESC
		LIMIT 20`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProfileRow
	for rows.Next() {
		var p ProfileRow
		var t time.Time
		var durNs int64
		if err := rows.Scan(&p.ProfileID, &p.ServiceName, &p.HostName, &p.ProfileType,
			&t, &durNs, &p.SampleCount); err != nil {
			return nil, err
		}
		p.StartTime = t.UnixNano()
		p.DurationMs = durNs / 1_000_000
		out = append(out, p)
	}
	return out, rows.Err()
}

// SpreadProfileIDs picks up to f.Limit profiles spread evenly over the window
// (the newest few per slot) and counts all that match. pprof_data okunmaz.
func (s *Store) SpreadProfileIDs(ctx context.Context, f ProfileFilter, slots int) (ids []string, total uint64, err error) {
	slot := max(int64(f.To.Sub(f.From)/time.Second)/int64(slots), 1)
	perSlot := max((f.Limit+slots-1)/slots, 1)
	rows, err := s.telemetryReadConn().Query(ctx, `
		SELECT profile_id, count() OVER () AS total
		FROM profiles
		WHERE service_name = ? AND profile_type = ? AND start_time >= ? AND start_time <= ?
		ORDER BY start_time DESC
		LIMIT ? BY intDiv(toUnixTimestamp(start_time), ?)
		LIMIT ?
		SETTINGS max_execution_time = 5`,
		f.Service, f.ProfileType, f.From, f.To, perSlot, slot, f.Limit+perSlot)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id, &total); err != nil {
			return nil, 0, err
		}
		ids = append(ids, id)
	}
	return ids, total, rows.Err()
}

// IterateProfilesByID streams the picked profiles' payloads one at a time.
func (s *Store) IterateProfilesByID(ctx context.Context, f ProfileFilter, ids []string, fn func(ProfilePayload) error) error {
	if len(ids) == 0 {
		return nil
	}
	rows, err := s.telemetryReadConn().Query(ctx, `
		SELECT profile_id, start_time, pprof_data
		FROM profiles
		PREWHERE service_name = ? AND profile_type = ? AND start_time >= ? AND start_time <= ? AND profile_id IN (?)
		LIMIT ?
		SETTINGS max_execution_time = 10`,
		f.Service, f.ProfileType, f.From, f.To, ids, len(ids))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p ProfilePayload
		var data string
		if err := rows.Scan(&p.ProfileID, &p.StartTime, &data); err != nil {
			return err
		}
		p.Bytes = []byte(data)
		if err := fn(p); err != nil {
			return err
		}
	}
	return rows.Err()
}
