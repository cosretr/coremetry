package logstore

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// ES yumuşak zaman aşımı ve shard hatası çağırana ulaşır; tam yanıtta not boştur.
func TestHistogramReportsPartialAnswer(t *testing.T) {
	const aggs = `"aggregations":{"groups":{"buckets":[]},"total_buckets":{"buckets":[]},"buckets":{"buckets":[]}}`
	for name, c := range map[string]struct {
		env  string
		want bool
	}{
		"zaman aşımı":  {`"timed_out":true,"_shards":{"total":3,"successful":3,"failed":0}`, true},
		"shard hatası": {`"timed_out":false,"_shards":{"total":3,"successful":2,"failed":1}`, true},
		"tam":          {`"timed_out":false,"_shards":{"total":3,"successful":3,"failed":0}`, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-Elastic-Product", "Elasticsearch")
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, "{"+c.env+","+aggs+"}")
		}))
		es, err := NewES(ESConfig{Addresses: []string{srv.URL}})
		if err != nil {
			t.Fatal(err)
		}
		note := ""
		now := time.Now()
		_, err = es.Histogram(WithHistogramPartial(context.Background(), &note), Filter{Search: "x", From: now.Add(-time.Hour), To: now}, 60, "service")
		srv.Close()
		if err != nil || (note != "") != c.want {
			t.Errorf("%s: not=%q hata=%v", name, note, err)
		}
	}
}
