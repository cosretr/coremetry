package chstore

// cosre_tool_examples.go — CoSRE araç dizisi örnekleri dilim 1
// (docs/cosre/tool-sequence-examples-spec.md "Depolama").
//
// Değişmez 5 (yeni şema yok): havuzun her satırı bir saved_views sistem
// satırıdır —
//
//	page='cosre_tool_example', id='toolex-<fnv(exchange_id)>', owner_id='',
//	name='example', query_string = cosrelearn.ToolExample JSON (≤ 1 KiB).
//
// Yalnız gece kalite işinin havuz kancası (lider kilidi) ve admin gizleme ucu
// (POST /api/ai/tool-examples/{id}/hide, denetimli) yazar; genel /api/views
// yazamaz (systemSavedViewPages). Sohbet turu CH okumaz: api paketi havuzu
// 10 dk'da bir belleğe alır (chat_tool_examples.go).
//
// Kaynak okuması (ListCosreToolExampleSources) puanlama okumasının
// (ListCosreInteractionsForScoring) kolonlarına model, yüzey, kullanıcı
// kimliği, cevap boyu ve araç argümanlarını ekler; argümanlar YALNIZ
// döngü-önce yüzeyinin satırlarında taşınır (diğer turlar yalnız başarısız
// tur tespiti — yeniden sorma / şikâyet — için okunur). Araç çıktısı ve cevap
// metni okunmaz.

import (
	"context"
	"time"
)

const (
	// CosreToolExamplePage — havuz satırlarının page değeri.
	CosreToolExamplePage = "cosre_tool_example"
	// CosreToolExampleRowName — canlı satırın name değeri ('' = tombstone).
	CosreToolExampleRowName = "example"
	// cosreToolExampleListLimit — havuz tavanı (500) + gizli/eski satır payı.
	cosreToolExampleListLimit = 1000
)

const listCosreToolExamplesSQL = `
		SELECT id, owner_id, name, page, query_string, pinned, created_at
		FROM saved_views FINAL
		WHERE page = ? AND owner_id = '' AND name != ''
		ORDER BY created_at DESC
		LIMIT ?
		SETTINGS max_execution_time = 5`

// ListCosreToolExampleRows — havuzun canlı satırları (gizliler dahil), en yeni önce.
func (s *Store) ListCosreToolExampleRows(ctx context.Context) ([]SavedView, error) {
	return s.querySavedViews(ctx, listCosreToolExamplesSQL, CosreToolExamplePage, cosreToolExampleListLimit)
}

// UpsertCosreToolExampleRows — havuz satırlarını tek INSERT ile yazar (yeni
// satır, gizleme ya da tombstone: name=”). Satırın page değeri zorunlu olarak
// havuz sayfasıdır; başka sayfaya yazım çağıranın bug'ıdır ve satır atlanır.
func (s *Store) UpsertCosreToolExampleRows(ctx context.Context, rows []SavedView) error {
	rows = cosreToolExampleRowsOnly(rows)
	if len(rows) == 0 {
		return nil
	}
	batch, err := s.conn.PrepareBatch(ctx, "INSERT INTO saved_views ("+savedViewsInsertCols+")")
	if err != nil {
		return err
	}
	for _, v := range rows {
		if v.CreatedAt == 0 {
			v.CreatedAt = time.Now().UnixNano()
		}
		if err := batch.Append(v.ID, "", v.Name, v.Page, v.QueryString, uint8(0), time.Unix(0, v.CreatedAt)); err != nil {
			return err
		}
	}
	if err := batch.Send(); err != nil {
		return err
	}
	s.ctlBump(ctx, ctlSavedViews)
	return nil
}

// cosreToolExampleRowsOnly — SAF: yalnız havuz sayfasının kimlikli satırları.
func cosreToolExampleRowsOnly(rows []SavedView) []SavedView {
	out := make([]SavedView, 0, len(rows))
	for _, v := range rows {
		if v.Page == CosreToolExamplePage && v.ID != "" {
			out = append(out, v)
		}
	}
	return out
}

// listCosreToolExampleSourcesSQL — pencerenin turları; tool_args yalnız
// döngü-önce yüzeyinde (position > 0), diğer satırlarda boş dizi.
const listCosreToolExampleSourcesSQL = `
		SELECT exchange_id, conversation_id, turn, created_at, user_id, user_email, tier, surface,
		       problem_id, question, answer_chars, model, tool_name, tool_ok, tool_ms, tool_error,
		       if(position(surface, '/loop_first') > 0, tool_args, CAST([], 'Array(String)')) AS args,
		       total_ms, status, error_msg, attempt, empty_answer, no_evidence
		FROM cosre_interactions
		WHERE created_at >= toDateTime64(?, 3, 'UTC') AND created_at < toDateTime64(?, 3, 'UTC')
		ORDER BY created_at
		LIMIT 200000
		SETTINGS max_execution_time = 25`

// ListCosreToolExampleSources — havuz kurucusunun girdisi (bkz. dosya başlığı).
func (s *Store) ListCosreToolExampleSources(ctx context.Context, from, to time.Time) ([]CosreInteraction, error) {
	rows, err := s.conn.Query(ctx, listCosreToolExampleSourcesSQL, chDateTime64Arg(from), chDateTime64Arg(to))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CosreInteraction
	for rows.Next() {
		var r CosreInteraction
		var names, errs, args []string
		var oks []uint8
		var ms []uint32
		var empty, noEv uint8
		if err := rows.Scan(&r.ExchangeID, &r.ConversationID, &r.Turn, &r.CreatedAt, &r.UserID, &r.UserEmail, &r.Tier, &r.Surface,
			&r.ProblemID, &r.Question, &r.AnswerChars, &r.Model, &names, &oks, &ms, &errs, &args,
			&r.TotalMs, &r.Status, &r.ErrorMsg, &r.Attempt, &empty, &noEv); err != nil {
			return nil, err
		}
		r.EmptyAnswer, r.NoEvidence = empty == 1, noEv == 1
		r.Tools = make([]CosreTool, len(names))
		for i := range names {
			t := CosreTool{Name: names[i]}
			if i < len(oks) {
				t.OK = oks[i] == 1
			}
			if i < len(ms) {
				t.Ms = ms[i]
			}
			if i < len(errs) {
				t.Error = errs[i]
			}
			if i < len(args) {
				t.Args = args[i]
			}
			r.Tools[i] = t
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CosreGroundingVerdicts — pencerenin hakem kararları: exchange_id → verdict
// (grounded | ungrounded | no_evidence | no_claims | judge_error).
func (s *Store) CosreGroundingVerdicts(ctx context.Context, from, to time.Time) (map[string]string, error) {
	rows, err := s.conn.Query(ctx, `
		SELECT exchange_id, verdict FROM cosre_answer_grounding FINAL
		WHERE created_at >= toDateTime64(?, 3, 'UTC') AND created_at < toDateTime64(?, 3, 'UTC')
		LIMIT 100000
		SETTINGS max_execution_time = 10`, chDateTime64Arg(from), chDateTime64Arg(to))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, v string
		if err := rows.Scan(&id, &v); err != nil {
			return nil, err
		}
		out[id] = v
	}
	return out, rows.Err()
}
