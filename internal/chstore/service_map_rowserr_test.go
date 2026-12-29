package chstore

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
)

// Örnek trace listesi yarıda kesilince (zaman aşımı, kopan bağlantı) sürücü
// hatayı Next()'te değil Err()'de verir. Okunmazsa boş harita "servis yok"
// diye döner ve 30 sn önbelleğe girer.
type svcMapCutRows struct {
	driver.Rows
	err error
}

func (svcMapCutRows) Next() bool   { return false }
func (r svcMapCutRows) Err() error { return r.err }
func (svcMapCutRows) Close() error { return nil }

type svcMapCutConn struct {
	driver.Conn
	err error
}

func (c svcMapCutConn) Query(context.Context, string, ...any) (driver.Rows, error) {
	return svcMapCutRows{err: c.err}, nil
}

func TestServiceMapSurfacesCutTraceList(t *testing.T) {
	end := time.Now()
	cut := errors.New("timeout exceeded")
	for _, tc := range []struct {
		name string
		err  error
	}{{"kesilen sorgu hata döner", cut}, {"gerçekten boş pencere hata değildir", nil}} {
		t.Run(tc.name, func(t *testing.T) {
			s := &Store{conn: svcMapCutConn{err: tc.err}}
			m, err := s.getServiceMapAt(context.Background(), end.Add(-time.Hour), end, 200)
			if !errors.Is(err, tc.err) {
				t.Fatalf("err = %v, beklenen %v", err, tc.err)
			}
			if tc.err == nil && (m == nil || m.Nodes == nil || m.Edges == nil) {
				t.Fatalf("boş pencere nil olmayan boş liste dönmeli: %+v", m)
			}
		})
	}
}
