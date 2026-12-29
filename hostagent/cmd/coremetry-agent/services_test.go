package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/svctrace"
	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

type fakeServices struct {
	rep     svctrace.Report
	err     error
	retried []string
	done    []string
	left    []svctrace.Left
}

func (f *fakeServices) Look(context.Context) (svctrace.Report, error) { return f.rep, f.err }
func (f *fakeServices) Retry(_ context.Context, names []string) (svctrace.Report, error) {
	f.retried = names
	f.rep.Services[1].State, f.rep.Services[1].Reason = tracing.Waiting, svctrace.Reason{}
	return f.rep, nil
}
func (f *fakeServices) TakeBackAll(context.Context) ([]string, []svctrace.Left, error) {
	return f.done, f.left, f.err
}

func someServices() *fakeServices {
	return &fakeServices{rep: svctrace.Report{Missing: []string{"Gone"}, Services: []svctrace.Status{
		{Name: "Orders Api", Service: "orders-api", Selected: true, Written: true, Run: svctrace.Running, Runtime: "Java 17.0.9", State: tracing.Active},
		{Name: "Shop", Service: "shop", Selected: true, Run: svctrace.Stopped, State: tracing.TakenBack, Reason: svctrace.Reason{Code: "c", Text: "hata verdi"}},
		{Name: "Billing", Service: "billing", Run: svctrace.Running, Runtime: ".NET Framework 4.8", State: tracing.NotTraced},
		{Name: "Old", Service: "old", Run: svctrace.Running, Runtime: "Java 1.7.0", State: tracing.Blocked, Reason: svctrace.Reason{Code: "s", Text: "Java 1.7.0"}},
	}}}
}

func TestListServices(t *testing.T) {
	var out bytes.Buffer
	if err := listServices(context.Background(), someServices(), &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"  Orders Api  çalışıyor  Java 17.0.9         orders-api          aktif\n",
		"  Billing     çalışıyor  .NET Framework 4.8  billing             seçilmedi\n",
		"  Old         çalışıyor  Java 1.7.0          -                   seçilmedi, izlenemez: Java 1.7.0\n",
		`services retry "Shop"`, "olmayan servis: Gone",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("%q is missing in\n%s", want, &out)
		}
	}
	out.Reset()
	if err := listServices(context.Background(), &fakeServices{err: svctrace.ErrUnsupported}, &out); err != nil || !strings.Contains(out.String(), noServices) {
		t.Errorf("%v %s", err, &out)
	}
	if err := listServices(context.Background(), &fakeServices{err: errors.New("x")}, &out); err == nil {
		t.Error("no error")
	}
}

func TestRetryService(t *testing.T) {
	var out bytes.Buffer
	f := someServices()
	if err := retryService(context.Background(), f, "shop", &out); err != nil || len(f.retried) != 1 || f.retried[0] != "Shop" {
		t.Errorf("%v %q", err, f.retried)
	}
	f = someServices()
	if err := retryService(context.Background(), f, "Orders Api", &out); err != nil || f.retried != nil {
		t.Errorf("active one: %v %q", err, f.retried)
	}
	for _, n := range []string{"Billing", "Nobody"} {
		if err := retryService(context.Background(), f, n, &out); err == nil || f.retried != nil {
			t.Errorf("%s: %v", n, err)
		}
	}
}

func TestCheckSelectedServices(t *testing.T) {
	var out bytes.Buffer
	checkSelectedServices(context.Background(), someServices(), &config.ServiceTracing{Services: []string{"Shop"}}, &out)
	if s := out.String(); !strings.Contains(s, "seçili: Shop") || !strings.Contains(s, "Shop: geri-alındı") || strings.Contains(s, "Billing") {
		t.Error(s)
	}
}

func TestTakeBackServices(t *testing.T) {
	var out bytes.Buffer
	warned := ""
	warn := func(s string) { warned = s }
	if found, err := takeBackServices(context.Background(), &fakeServices{}, &out, warn); found || err != nil || out.Len() > 0 {
		t.Errorf("nothing there: %v %v %s", found, err, &out)
	}
	f := &fakeServices{done: []string{"Orders"}}
	if found, err := takeBackServices(context.Background(), f, &out, warn); !found || err != nil || warned != "" || !strings.Contains(out.String(), "geri alındı: Orders.") {
		t.Errorf("%v %v %s", found, err, &out)
	}
	f.left = []svctrace.Left{{Service: "Shop", Reason: "kapalı"}}
	if found, err := takeBackServices(context.Background(), f, &out, warn); !found || err == nil || warned != "Shop: kapalı" {
		t.Errorf("%v %v %q", found, err, warned)
	}
}
