package api

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/mcptools"
)

func TestNamedSubjectCall(t *testing.T) {
	old := dbHealthCatalogFn
	t.Cleanup(func() { dbHealthCatalogFn = old })
	dbHealthCatalogFn = func(context.Context, time.Time, time.Time) ([]mcptools.DBHealthRow, error) {
		return []mcptools.DBHealthRow{{System: "oracle", Instance: "ora-1", DBName: "SHOPDB"}}, nil
	}
	s, _ := newLoopTestServer(t, noLLM(t), "u-named") // katalog: checkout, payments
	for _, c := range []struct{ q, tool, args string }{
		{"SHOPDB veritabanına hangi kullanıcılar bağlanıyor?", mcptools.LFTopErrorsName, `{"breakdown":"db_users","database":"oracle://ora-1/SHOPDB","range_s":86400}`},
		{"SHOPDB'de APP_USER kullanıcısı son 2 saatte hata aldı mı?", mcptools.LFTopErrorsName, `{"breakdown":"db_users","database":"oracle://ora-1/SHOPDB","db_user":"APP_USER","range_s":7200}`},
		{"ORA-00060 ne zaman başladı, hangi servislerde kaç kez?", mcptools.LFTopErrorsName, `{"contains":"ORA-00060","range_s":86400}`},
		{"payments son 1 saat loglarını analiz et", mcptools.LFTopErrorsName, `{"service":"payments","breakdown":"log_patterns","range_s":3600}`},
		{"checkout ve payments hata oranını aynı grafikte karşılaştır", mcptools.LFMetricChartName, `{"service":"checkout","others":["payments"],"metric":"error_rate","range_s":3600}`},
		{"payments nasıl?", "", ""},
	} {
		tool, args, ok := s.namedSubjectCall(context.Background(), subjectPrefetchIn{Question: c.q, Offered: func(string) bool { return true }})
		if ok != (c.tool != "") || tool != c.tool || (ok && string(args) != c.args) {
			t.Errorf("%q → %s %s", c.q, tool, json.RawMessage(args))
		}
	}
	if _, _, ok := s.namedSubjectCall(context.Background(), subjectPrefetchIn{Blocked: true, Question: "ORA-00060 var mı", Offered: func(string) bool { return true }}); ok {
		t.Error("kapalı turda okuma yok")
	}
}
