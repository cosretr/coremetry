package api

// cluster_kubeapi_test_route.go — Ayarlar › Clusters "Dene" düğmesi.
//
//	POST /api/settings/clusters/kube-api-test (admin)
//	gövde {id, url, token, tokenRef, caCert, insecure} → {access:[{events}], error?, errorCode?, status?}
//
// Ayar yazmaz, ama her deneme audit'e girer: operatörün kimliğiyle dışarı bağlanır.
// Bağlanamamak ve çözülemeyen referans sorunun cevabıdır: 200 + errorCode (probe
// ucu sözleşmesi, thanos_identity.go); 400 yalnız eksik ya da bozuk girdi. Boş
// token'da saklı değer YALNIZ url kayıtlı adresle aynıysa kullanılır: saklı
// token başka bir sunucuya gönderilemez.

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/kubeapi"
	"github.com/cilcenk/coremetry/internal/secretref"
	"github.com/cilcenk/coremetry/internal/thanos"
)

func init() { registerRoutesExtra("cluster-kube-api-test", (*Server).registerClusterKubeAPITestRoute) }

func (s *Server) registerClusterKubeAPITestRoute(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/settings/clusters/kube-api-test", auth.RequireRole(auth.RoleAdmin, s.testClusterKubeAPI))
}

type clusterKubeAPITestRequest struct {
	ID       string `json:"id"`
	URL      string `json:"url"`
	Token    string `json:"token"`
	TokenRef string `json:"tokenRef"`
	CACert   string `json:"caCert"`
	Insecure bool   `json:"insecure"`
}

type clusterKubeAccess struct {
	Resource string `json:"resource"`
	OK       bool   `json:"ok"`
	clusterKubeError
}

// clusterKubeError — kod (kubeapi.Code*), varsa HTTP durumu, Türkçe metin.
type clusterKubeError struct {
	Error     string `json:"error,omitempty"`
	ErrorCode string `json:"errorCode,omitempty"`
	Status    int    `json:"status,omitempty"`
}

type clusterKubeAPITestResponse struct {
	Access []clusterKubeAccess `json:"access"`
	// Üst düzey: istek hiç atılamadıysa nedeni, atıldıysa events satırının aynısı.
	clusterKubeError
}

// errKubeTokenRef — biçimi doğru referans bu podda bir değer vermedi.
var errKubeTokenRef = errors.New("token referansı bu API podunda çözülemedi")

// kubeAPITestTarget — istekten bağlantı bilgisi (ağ yok). code: hatanın kodu;
// boşsa önyüz metni gösterir.
func kubeAPITestTarget(svc *thanos.Service, in clusterKubeAPITestRequest) (t kubeapi.Target, code string, err error) {
	u, err := thanos.NormalizeAPIServerURL(in.URL)
	if err == nil {
		err = thanos.RequireHTTPS(u)
	}
	if err != nil {
		return t, kubeapi.CodeNoAddress, err
	}
	ca, err := thanos.NormalizeKubeCACert(in.CACert)
	if err != nil {
		return t, kubeapi.CodeBadCA, err
	}
	t = kubeapi.Target{ClusterID: strings.TrimSpace(in.ID), URL: u, CACert: ca, Insecure: in.Insecure}
	var stored thanos.ClusterConfig
	for _, c := range svc.CurrentSettings().Clusters {
		if t.ClusterID != "" && c.EffectiveID() == t.ClusterID {
			stored, t.Name = c, c.Name
			break
		}
	}
	if t.Name == "" {
		t.Name = u // kaydedilmemiş kayıt: hata metni adresi söyler
	}
	// Kaydetmedeki sıra: referans varsa o kullanılır.
	if ref := strings.TrimSpace(in.TokenRef); ref != "" {
		if !secretref.Valid(ref) {
			return t, kubeapi.CodeTokenRef, errors.New(secretref.InvalidMessage)
		}
		if t.Token, err = svc.ResolveKubeTokenRef(ref); err != nil {
			return t, kubeapi.CodeTokenRef, errKubeTokenRef
		}
		return t, "", nil
	}
	if t.Token, err = thanos.NormalizeKubeToken(in.Token); err != nil || t.Token != "" {
		return t, kubeapi.CodeBadToken, err
	}
	switch {
	case stored.KubeAPIToken == "":
		return t, kubeapi.CodeTokenRef, errors.New("token ya da token referansı gerekli")
	case stored.KubeAPIURL() != u:
		return t, kubeapi.CodeTokenRef, errors.New("API sunucusu adresi kayıtlı olandan farklı; kayıtlı token yeni adrese gönderilmez, token'ı yeniden girin")
	}
	t.Token = stored.KubeAPIToken
	return t, "", nil
}

func (s *Server) testClusterKubeAPI(w http.ResponseWriter, r *http.Request) {
	if s.thanos == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "cluster registry not available")
		return
	}
	var in clusterKubeAPITestRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&in); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	target, code, err := kubeAPITestTarget(s.thanos, in)
	out := clusterKubeAPITestResponse{Access: []clusterKubeAccess{}}
	// Reddedilen istek de yazılır: referansın çözülüp çözülmediğini o da söyler.
	defer func() { s.auditKubeAPITest(r, in, len(out.Access) > 0 && out.Access[0].OK) }()
	if err != nil && !errors.Is(err, errKubeTokenRef) {
		body := errorBody(err.Error())
		if code != "" {
			body["errorCode"] = code
		}
		writeJSONStatus(w, http.StatusBadRequest, body)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	var c *kubeapi.Client
	if err == nil {
		c, err = kubeapi.New(target)
	}
	if err != nil {
		if code == "" {
			code, _ = kubeapi.CodeOf(err)
		}
		out.Error, out.ErrorCode = err.Error(), code
		writeJSON(w, out)
		return
	}
	defer c.Close()
	a := c.Check(r.Context())
	out.clusterKubeError = clusterKubeError{Error: a.Error, ErrorCode: a.ErrorCode, Status: a.Status}
	out.Access = append(out.Access, clusterKubeAccess{Resource: a.Resource, OK: a.OK, clusterKubeError: out.clusterKubeError})
	writeJSON(w, out)
}

// auditKubeAPITest — nereye, hangi tür kimlikle; token da referansın kendisi de
// yazılmaz.
func (s *Server) auditKubeAPITest(r *http.Request, in clusterKubeAPITestRequest, ok bool) {
	host := ""
	if n, err := thanos.NormalizeAPIServerURL(in.URL); err == nil {
		if u, err := url.Parse(n); err == nil {
			host = u.Host
		}
	}
	kind := "stored"
	switch {
	case strings.TrimSpace(in.TokenRef) != "":
		kind = "reference"
	case strings.TrimSpace(in.Token) != "":
		kind = "typed"
	}
	// Kimlik yalnız kayıtta varsa yazılır (gövde serbest metin taşıyabilir).
	id := strings.TrimSpace(in.ID)
	if found, _, _ := s.thanos.KubeAPIAccess(id); !found {
		id = "unsaved"
	}
	details, _ := json.Marshal(map[string]any{"host": host, "auth": kind, "ok": ok})
	s.audit(r, "settings.clusters.kube_api_test", "settings", id, string(details))
}
