package opampclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/platform"
)

// profileSuffix follows the path of the management address: a Route or an
// Ingress for /v1/opamp lets it through as it is. Names below are the
// contract with internal/opamp/opampsrv/profile.go.
const profileSuffix = "/profiles"

const (
	headerUID             = "Coremetry-Agent-Uid"
	headerProfileService  = "Coremetry-Profile-Service"
	headerProfilePool     = "Coremetry-Profile-Pool"
	headerProfileStart    = "Coremetry-Profile-Start"
	headerProfileDuration = "Coremetry-Profile-Duration"
)

// ProfileSender hands one CPU profile to Coremetry, over the connection the
// agent is managed with: same address, token, CA and proxy. Not the
// Collector's.
type ProfileSender struct {
	client       *http.Client
	target       string
	token, agent string
}

// ProfileMeta says what a profile is of.
type ProfileMeta struct {
	Service, Pool string
	Start         time.Time
	Duration      time.Duration
}

// NewProfileSender reads all that sending needs, so that what is missing is
// said before anything is sampled. It connects to nothing.
func NewProfileSender(cfg *config.Config, hostID, machine string) (*ProfileSender, error) {
	o := cfg.OpAMP
	if o == nil {
		return nil, errors.New("bu ajan Coremetry'ye bağlı değil (agent.yaml'da opamp bloğu yok)")
	}
	if o.TokenEnv != "" && os.Getenv(o.TokenEnv) == "" {
		return nil, fmt.Errorf("ajanın belirteci %s ortam değişkeninde; bu konsolda tanımlı değil", o.TokenEnv)
	}
	token, err := TokenSource(o)()
	if err != nil {
		return nil, err
	}
	agent, err := storedUID(cfg.StateDir, hostID, machine)
	if err != nil {
		return nil, err
	}
	_, target, err := o.URLs()
	if err != nil {
		return nil, fmt.Errorf("opamp.endpoint: %w", err)
	}
	target = strings.TrimRight(target, "/") + profileSuffix
	tc, err := tlsConfig(o)
	if err != nil {
		return nil, err
	}
	proxy, err := proxyFor(o, target)
	if err != nil {
		return nil, fmt.Errorf("opamp.proxy: %w", err)
	}
	tr := &http.Transport{TLSClientConfig: tc, DisableKeepAlives: true, TLSHandshakeTimeout: 10 * time.Second}
	tr.DialContext = Dialer(proxy, tc) // the proxy, if any, is inside the dialer
	return &ProfileSender{target: target, token: token, agent: agent, client: &http.Client{Transport: tr, Timeout: time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return errRedirect }}}, nil
}

// storedUID is the uid the service made; never a new one.
func storedUID(dir, hostID, machine string) (string, error) {
	b, err := os.ReadFile(filepath.Join(dir, uidFile))
	if err != nil {
		return "", fmt.Errorf("ajan servisi Coremetry'ye henüz bağlanmamış: %w", err)
	}
	f := append(strings.Split(strings.ReplaceAll(string(b), "\r", ""), "\n"), "", "")
	u, err := uuid.Parse(strings.TrimSpace(f[0]))
	if err != nil || !platform.SameHost(f[1], hostID) || !platform.SameHost(f[2], machine) {
		return "", errors.New("ajan servisi bu sunucuda Coremetry'ye henüz bağlanmamış")
	}
	return u.String(), nil
}

// profileRefusals — what Coremetry's codes mean to the one at the console.
var profileRefusals = map[string]string{
	"token":     "ajanın belirteci geçerli değil (iptal edilmiş ya da süresi dolmuş)",
	"agent":     "Coremetry bu sunucuyu tanımıyor; ajan servisi çalışıyor ve Settings > Agents'ta görünüyor mu?",
	"too_big":   "profil çok büyük; daha kısa bir süre deneyin",
	"not_pprof": "Coremetry profili okuyamadı",
	"clock":     "sunucunun saati Coremetry'ninkinden bir günden fazla farklı",
	"busy":      "Coremetry şu anda başka profiller alıyor; biraz sonra yeniden deneyin",
	"not_ready": "Coremetry yeniden başlıyor; biraz sonra yeniden deneyin",
	"store":     "Coremetry profili yazamadı; biraz sonra yeniden deneyin",
}

// Send sends one profile once.
func (p *ProfileSender) Send(ctx context.Context, m ProfileMeta, pprof []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.target, bytes.NewReader(pprof))
	if err != nil {
		return err
	}
	for k, v := range map[string]string{
		"Authorization":       "Bearer " + p.token,
		"Content-Type":        "application/octet-stream",
		headerUID:             p.agent,
		headerProfileService:  url.QueryEscape(m.Service),
		headerProfilePool:     url.QueryEscape(m.Pool),
		headerProfileStart:    strconv.FormatInt(m.Start.UnixNano(), 10),
		headerProfileDuration: strconv.FormatInt(int64(m.Duration), 10),
	} {
		req.Header.Set(k, v)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var a struct{ Error, ProfileID string }
	_ = json.Unmarshal(b, &a)
	switch {
	case resp.StatusCode == http.StatusOK && a.ProfileID != "":
		return nil
	case profileRefusals[a.Error] != "":
		return errors.New(profileRefusals[a.Error])
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed:
		return errors.New("bu Coremetry sürümü profil almıyor; v0.10.2726 ya da üstü gerekir")
	}
	return fmt.Errorf("sunucu %s yanıtı verdi", resp.Status)
}
