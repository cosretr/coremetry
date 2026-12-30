package vmetrics

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/promapi"
)

func cappedVM(t *testing.T, services, les int, partial bool) *Service {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		var b strings.Builder
		for i := range services {
			for j := range les {
				if b.Len() > 0 {
					b.WriteByte(',')
				}
				fmt.Fprintf(&b, `{"metric":{"service_name":"svc-%d","le":"%d"},"value":[1,"%d"]}`, i, j, i+j)
			}
		}
		fmt.Fprintf(w, `{"status":"success","isPartial":%t,"data":{"resultType":"vector","result":[%s]}}`, partial, b.String())
	}))
	t.Cleanup(srv.Close)
	s := New()
	s.Configure(Settings{Enabled: true, BaseURL: srv.URL})
	return s
}

// 1.300 servis × 15 le: eski metot 1.000 seride keser, bu tam okur.
func TestInstantCappedReadsWholeFleet(t *testing.T) {
	s := cappedVM(t, 1300, 15, false)
	at := time.Unix(1_800_000_000, 0)
	rows, err := s.QueryPromQLInstantCapped(context.Background(), "up", at, 40_000)
	if err != nil || len(rows) != 19_500 {
		t.Fatalf("%d satır, %v", len(rows), err)
	}
	last := rows[len(rows)-1]
	if len(last.Points) != 1 || last.Points[0].Value != 1299+14 || last.Points[0].Time != at.UnixNano() {
		t.Errorf("son satır %+v", last)
	}
	old, err := s.QueryPromQLInstant(context.Background(), "up", at)
	if err != nil || len(old) != promapi.MaxSeriesParsed {
		t.Errorf("eski metodun davranışı değişti: %d satır, %v", len(old), err)
	}
}

func TestInstantCappedIncompleteIsError(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		services, max int
		partial       bool
		want          error
	}{
		{1300, 19_499, false, promapi.ErrTooLarge},
		{10, 100, false, promapi.ErrTooLarge}, // 1.000'in altındaki tavan da geçerli
		{10, 1000, true, ErrPartial},
	} {
		rows, err := cappedVM(t, c.services, 15, c.partial).QueryPromQLInstantCapped(ctx, "up", time.Unix(1, 0), c.max)
		if !errors.Is(err, c.want) || rows != nil {
			t.Errorf("%+v → %d satır, %v", c, len(rows), err)
		}
	}
	if _, err := New().QueryPromQLInstantCapped(ctx, "up", time.Time{}, 1); err == nil {
		t.Error("yapılandırılmamış VM hata vermedi")
	}
}
