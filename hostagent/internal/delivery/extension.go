package delivery

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strings"
	"time"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/extension"
	"go.opentelemetry.io/collector/extension/extensionmiddleware"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/cilcenk/coremetry/hostagent/internal/collectorcfg"
)

// Config of the extension.
type Config struct {
	File string `mapstructure:"file"`
	// LogsOptional: only the selected Windows events use the logs pipeline
	// (receivers.events, on by default). A central Collector without one is
	// noted apart, and its "no" goes no further: the exporter would write an
	// error for every batch. Each batch is still tried, so it needs no restart
	// once logs are taken.
	LogsOptional bool `mapstructure:"logs_optional"`
}

// Validate implements xconfmap.Validator.
func (c *Config) Validate() error {
	if c.File == "" {
		return errors.New("file is required")
	}
	return nil
}

// NewFactory — the extension the exporter names in its middlewares. It looks
// at the answers and changes nothing about the requests, nor about the answers
// but for LogsOptional.
func NewFactory() extension.Factory {
	return extension.NewFactory(component.MustNewType(collectorcfg.DeliveryExtension),
		func() component.Config { return &Config{} },
		func(_ context.Context, _ extension.Settings, c component.Config) (extension.Extension, error) {
			cfg := c.(*Config)
			return &ext{rec: recorder{path: cfg.File, now: time.Now}, logsOptional: cfg.LogsOptional}, nil
		}, component.StabilityLevelStable)
}

type ext struct {
	rec          recorder
	logsOptional bool
}

var (
	_ extensionmiddleware.HTTPClient = (*ext)(nil)
	_ extensionmiddleware.GRPCClient = (*ext)(nil)
)

// Start forgets what an earlier process saw. A file that cannot be written
// must not stop the telemetry.
func (e *ext) Start(context.Context, component.Host) error { _ = e.rec.start(); return nil }
func (e *ext) Shutdown(context.Context) error              { return nil }

// NoteReceiver — see embedcol.patient.
func (e *ext) NoteReceiver(id string, err error) { e.rec.receiver(id, err) }

func (e *ext) GetHTTPRoundTripper(context.Context) (extensionmiddleware.WrapHTTPRoundTripperFunc, error) {
	return func(_ context.Context, next http.RoundTripper) (http.RoundTripper, error) {
		return roundTripper(func(req *http.Request) (*http.Response, error) {
			resp, err := next.RoundTrip(req)
			if e.logsOptional && strings.HasSuffix(req.URL.Path, "/v1/logs") {
				return e.optionalHTTP(resp, err)
			}
			if !canceled(req.Context(), err) {
				if err == nil {
					e.rec.note(Answer(resp))
				} else {
					e.rec.note(err)
				}
			}
			return resp, err
		}), nil
	}, nil
}

func (e *ext) GetGRPCClientOptions(context.Context) ([]grpc.DialOption, error) {
	return []grpc.DialOption{grpc.WithChainUnaryInterceptor(func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoke grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		err := invoke(ctx, method, req, reply, cc, opts...)
		if e.logsOptional && strings.Contains(method, ".logs.") {
			return e.optionalGRPC(err)
		}
		switch {
		case err == nil:
			e.rec.note(nil)
		case !canceled(ctx, err):
			e.rec.note(errors.New(status.Convert(err).Message()))
		}
		return err
	})}, nil
}

// optionalHTTP and optionalGRPC: a "no" that another attempt cannot change is
// noted and answered with "taken". The rest (nobody answers, too busy) is left
// to the exporter, and to the metrics, which fail the same way.
func (e *ext) optionalHTTP(resp *http.Response, err error) (*http.Response, error) {
	if err != nil || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusRequestTimeout ||
		resp.StatusCode >= 500 && resp.StatusCode != http.StatusNotImplemented {
		return resp, err
	}
	no := Answer(resp)
	if no == nil {
		e.rec.logs("")
		return resp, nil
	}
	e.rec.logs(no.Error())
	_ = resp.Body.Close()
	return &http.Response{Status: "200 OK", StatusCode: http.StatusOK, Proto: resp.Proto, ProtoMajor: resp.ProtoMajor,
		ProtoMinor: resp.ProtoMinor, Header: http.Header{}, Body: http.NoBody, Request: resp.Request}, nil
}

func (e *ext) optionalGRPC(err error) error {
	st := status.Convert(err)
	switch st.Code() {
	case codes.OK:
		e.rec.logs("")
	case codes.Unimplemented, codes.PermissionDenied, codes.Unauthenticated, codes.NotFound, codes.InvalidArgument:
		e.rec.logs(st.Message())
	default:
		return err
	}
	return nil
}

// canceled — the Collector is stopping; says nothing about the other side.
func canceled(ctx context.Context, err error) bool {
	return err != nil && errors.Is(ctx.Err(), context.Canceled)
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Answer — does this HTTP answer mean the data was taken? A web page with
// status 200 comes from a proxy or a load balancer, not from a Collector.
func Answer(resp *http.Response) error {
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("answered %s", resp.Status)
	}
	if t, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); t == "text/html" {
		return errors.New("answered with a web page: this is not a Collector address")
	}
	return nil
}
