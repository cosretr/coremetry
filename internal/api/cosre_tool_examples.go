package api

// cosre_tool_examples.go — CoSRE araç dizisi örnekleri dilim 1: admin
// havuz listesi ve gizleme (docs/cosre/tool-sequence-examples-spec.md;
// operatör kararı 1: havuza giriş otomatik, admin satır gizler).
//
// api.go BÜYÜMEYECEK kuralı (TestApiGoDoesNotGrow): rotalar kendi dosyasında,
// kayıt init()'te registerRoutesExtra ile.
//
//	GET  /api/ai/tool-examples             admin — havuz (gizliler dahil) + ayar
//	POST /api/ai/tool-examples/{id}/hide   admin — gövde {"hidden": bool}
//	                                       (yoksa true), audit ai.tool_example.hide
//
// Neden admin (viewer değil): satır başka takımların şablonlanmış sorularını
// taşır; takım süzgeci sohbet turunda uygulanır, liste ise bütün havuzu
// gösterir (inceleme yüzeyi). Neden requireCopilot YOK: gizleme model
// çağırmaz ve copilot kapalıyken de havuz temizlenebilmeli. Gizleme satırın
// tamamını yeniden yazar (RMT version; FINAL okunur); bellek kopyası bu pod'da
// bir sonraki tikte, diğer pod'larda ≤ 10 dk içinde yakınsar.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/cosrelearn"
)

func init() { registerRoutesExtra("cosre-tool-examples", (*Server).registerToolExampleRoutes) }

func (s *Server) registerToolExampleRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/ai/tool-examples", auth.RequireRole(auth.RoleAdmin, s.listToolExamples))
	mux.HandleFunc("POST /api/ai/tool-examples/{id}/hide", auth.RequireRole(auth.RoleAdmin, s.hideToolExample))
}

// toolExampleAdminStore — liste + gizleme yüzeyi (*chstore.Store karşılar).
type toolExampleAdminStore interface {
	ListCosreToolExampleRows(ctx context.Context) ([]chstore.SavedView, error)
	GetSavedView(ctx context.Context, id string) (*chstore.SavedView, error)
	UpsertCosreToolExampleRows(ctx context.Context, rows []chstore.SavedView) error
}

var toolExampleAdminStoreOf = func(s *Server) toolExampleAdminStore {
	if s == nil || s.store == nil {
		return nil
	}
	return s.store
}

// toolExampleList — GET yanıtı.
type toolExampleList struct {
	Mode     string                   `json:"mode"`
	PoolMax  int                      `json:"poolMax"`
	Examples []cosrelearn.ToolExample `json:"examples"`
}

func (s *Server) listToolExamples(w http.ResponseWriter, r *http.Request) {
	out := toolExampleList{Mode: toolExamplesMode(), PoolMax: cosrelearn.ToolExamplePoolMax, Examples: []cosrelearn.ToolExample{}}
	if st := toolExampleAdminStoreOf(s); st != nil {
		rows, err := st.ListCosreToolExampleRows(r.Context())
		if err != nil {
			writeErr(w, err)
			return
		}
		out.Examples = append(out.Examples, cosrelearn.DecodeToolExampleRows(rows)...)
	}
	writeJSON(w, out)
}

const toolExampleHideMaxBody = 1 << 10

func (s *Server) hideToolExample(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	st := toolExampleAdminStoreOf(s)
	if st == nil || id == "" || len(id) > 64 || !strings.HasPrefix(id, cosrelearn.ToolExampleIDPrefix) {
		writeJSONError(w, http.StatusNotFound, "örnek bulunamadı")
		return
	}
	hidden, err := decodeToolExampleHide(http.MaxBytesReader(w, r.Body, toolExampleHideMaxBody))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	row, err := st.GetSavedView(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	var ex cosrelearn.ToolExample
	ok := false
	if row != nil {
		ex, ok = cosrelearn.DecodeToolExample(*row)
	}
	if !ok {
		writeJSONError(w, http.StatusNotFound, "örnek bulunamadı")
		return
	}
	if ex.Hidden == hidden {
		writeJSON(w, map[string]any{"example": ex})
		return
	}
	ex.Hidden = hidden
	next, err := cosrelearn.ToolExampleRow(ex)
	if err != nil {
		writeErr(w, err)
		return
	}
	if err := st.UpsertCosreToolExampleRows(r.Context(), []chstore.SavedView{next}); err != nil {
		writeErr(w, err)
		return
	}
	toolExampleLastLoad.Store(0) // bu pod bir sonraki tikte yeniden okur
	s.audit(r, "ai.tool_example.hide", "ai_tool_example", id, "hidden="+strconv.FormatBool(hidden))
	writeJSON(w, map[string]any{"example": ex})
}

// decodeToolExampleHide — SAF: boş gövde = gizle; {"hidden": false} = geri aç.
func decodeToolExampleHide(body io.Reader) (bool, error) {
	var in struct {
		Hidden *bool `json:"hidden"`
	}
	if body == nil {
		return true, nil
	}
	if err := json.NewDecoder(body).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
		return false, errors.New("gövde: {\"hidden\": bool}")
	}
	if in.Hidden == nil {
		return true, nil
	}
	return *in.Hidden, nil
}
