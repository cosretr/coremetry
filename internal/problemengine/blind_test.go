package problemengine

import (
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/problemdetect"
)

// Motor göremediği süreyi raporuna yazar; öz sağlık kuralı onu okur.
func TestReportSaysBlind(t *testing.T) {
	detectOwn(t)
	cov := func(services, measured int, errs ...string) problemdetect.Result {
		return problemdetect.Result{Coverage: chstore.ProblemEngineCoverage{Services: services, Measured: measured, Errors: errs}}
	}
	f := &fake{}
	e := New(f, nil, f, lead())
	det := &fakeDet{res: cov(0, 0)}
	e.SetDetector(det)
	want := func(name string, since int64, why string) {
		t.Helper()
		r := lastReportOf(f)
		if r.BlindSince != since || r.BlindWhy != why {
			t.Errorf("%s: %d %q", name, r.BlindSince, r.BlindWhy)
		}
	}
	run(t, e, f, 0, 15)
	want("yeni kurulum, servis yok", 0, "")
	det.res = cov(5, 5)
	run(t, e, f, 16, 31)
	want("ölçüyor", 0, "")
	det.res = cov(5, 0, "503")
	run(t, e, f, 32, 40)
	det.res = cov(0, 0) // bekleme: sorulmadı, hata yok
	run(t, e, f, 41, 60)
	want("okunamıyor", at(32).UnixNano(), "503")

	e = New(f, nil, f, lead()) // yeni lider süreyi baştan saymaz
	e.SetDetector(det)
	run(t, e, f, 61, 80)
	want("devirden sonra", at(32).UnixNano(), "503")
	det.res = cov(5, 4, "bir aile")
	run(t, e, f, 81, 90)
	want("düzeldi", 0, "")
}
