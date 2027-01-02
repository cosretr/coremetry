package api

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func TestDBUserAsk(t *testing.T) {
	for _, c := range []struct {
		q    string
		user string
		ok   bool
	}{
		{"SHOPDB veritabanına hangi kullanıcılar bağlanıyor?", "", true},
		{"SHOPDB'ye bağlanan kullanıcılar kimler", "", true},
		{"APP_USER kullanıcısı en son ne zaman hata aldı?", "APP_USER", true},
		{"SHOPDB veritabanında APP_USER kullanıcısı hata alıyor mu", "APP_USER", true},
		{"which users connect to the SHOPDB database", "", true},
		{"Coremetry'ye kullanıcı nasıl eklerim?", "", false},
		{"kaç kullanıcı etkilendi?", "", false},
		{"kullanıcı APP_USER en son ne zaman hata aldı", "APP_USER", true},
		{"SHOP_DB veritabanında APP_USER kullanıcısı hata alıyor mu", "APP_USER", true},
		{"oracle'a APP_USER ile hangi servisler bağlanıyor, kullanıcı hata alıyor mu", "APP_USER", true},
		{"kullanıcılar PAYMENT_TIMEOUT hatası alıyor, neden?", "", false},
		{"Kullanıcılar giriş yaparken LOGIN_FAILED alıyor", "", false},
		{"kullanıcı CARD_BLOCKED hatası alıyor", "", false},
		{"kullanıcılar oracle'a bağlanırken LOGIN_FAILED alıyor", "", true},
		{"SHOPDB veritabanı nasıl?", "", false},
		{"APP_USER tablosuna hangi servisler yazıyor?", "", false},
	} {
		user, ok := dbUserAsk(c.q)
		if ok != c.ok || user != c.user {
			t.Errorf("%q → %q %v, beklenen %q %v", c.q, user, ok, c.user, c.ok)
		}
	}
	// "kullanıcı" sorusunu veritabanı sağlık ön okuması kapmaz.
	if dbHealthAskShaped("SHOPDB veritabanında APP_USER kullanıcısı en son ne zaman hata aldı") {
		t.Error("kullanıcı sorusu veritabanı sağlık sorusu sayıldı")
	}
}

func TestLFPlanDBUsers(t *testing.T) {
	c, err := lfPlanTopErrors(mcptools.LFTopErrorsArgs{Breakdown: "db_users", Database: " SHOPDB ", DBUser: "APP_USER", RangeS: 86400})
	if err != nil || c.Answer != lfAnswerDBUsers || c.DBUsers.Database != "SHOPDB" || c.DBUsers.User != "APP_USER" || c.RangeS != 86400 {
		t.Fatalf("%+v %v", c, err)
	}
	if c, err = lfPlanTopErrors(mcptools.LFTopErrorsArgs{Database: "SHOPDB"}); err != nil || c.Answer != lfAnswerDBUsers {
		t.Fatalf("database tek başına db_users demektir: %+v %v", c, err)
	}
	if _, err = lfPlanTopErrors(mcptools.LFTopErrorsArgs{Breakdown: "db_users"}); err == nil {
		t.Fatal("veritabanı, kullanıcı ve servis yokken hata beklenir")
	}
}

func TestRenderDBUsers(t *testing.T) {
	to := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	ns := func(d time.Duration) int64 { return to.Add(-d).UnixNano() }
	base := chstore.DBUserActivity{Calls: 1000, Errors: 30, Services: []string{"orders-api", "billing-api"},
		CallsFrom: to.Add(-24 * time.Hour), ErrorsFrom: to.Add(-24 * time.Hour), To: to}
	full := base
	full.Users = []chstore.DBUserRow{{User: "", Calls: 900, Errors: 20, Services: []string{"orders-api"}}, {User: "APP_USER", Calls: 100, Errors: 10, Services: []string{"billing-api"}}}
	full.Groups = []chstore.DBUserError{
		{User: "", Service: "orders-api", Message: "timeout", Count: 20, UserErrors: 20, UserFirst: ns(5 * time.Hour), UserLast: ns(time.Hour)},
		{User: "APP_USER", Service: "billing-api", Message: "insufficient funds", Count: 10, FirstSeen: ns(3 * time.Hour), LastSeen: ns(2 * time.Hour), UserErrors: 10, UserFirst: ns(3 * time.Hour), UserLast: ns(2 * time.Hour)},
	}
	noName := base
	noName.Users = []chstore.DBUserRow{{User: "", Calls: 1000, Errors: 30}}
	failed := base
	failed.CallsErr, failed.ErrorsErr = errors.New("timeout"), errors.New("timeout")
	short := base
	short.ErrorsFrom = to.Add(-3 * time.Hour)
	short.Users = []chstore.DBUserRow{{User: "APP_CORE", Calls: 5000, Errors: 40, Services: []string{"orders-api"}}, {User: "RPT_USER", Calls: 10, Services: []string{"orders-api"}}}
	cutGroups := short
	cutGroups.ErrorsFrom, cutGroups.GroupsCut = base.ErrorsFrom, true
	cutServices, cutUsers := full, full
	cutServices.ServicesCut, cutUsers.UsersCut = true, true
	for _, c := range []struct {
		name string
		user string
		a    chstore.DBUserActivity
		want []string
		not  []string
		past time.Duration // şimdi, pencere sonundan bu kadar sonra
	}{
		{"tam", "", full, []string{"APP_USER: 100 çağrı, 10 hata", "İlk hata 2026-11-01T09:00:00Z", "son hata 2026-11-01T10:00:00Z", `"insufficient funds"`, "Kullanıcı adı taşımayan çağrıların payı %90"}, nil, 0},
		{"tek kullanıcı", "app_user", full, []string{"APP_USER: 100 çağrı"}, nil, 0},
		{"kullanıcı görülmedi", "RPT_USER", full, []string{"RPT_USER adıyla çağrı görülmedi", "APP_USER"}, nil, 0},
		{"ad hiç gelmiyor", "", noName, []string{"uygulama bu bilgiyi göndermiyor", "servis adlarıdır, kullanıcı değildir"}, []string{"kullanıcı yok"}, 0},
		{"okunamadı", "", failed, []string{"okunamadı"}, []string{"göndermiyor", "görülmedi", "hata yok"}, 0},
		{"çağrı yok", "", chstore.DBUserActivity{To: to}, []string{"çağrı görülmedi"}, []string{"göndermiyor"}, 0},
		{"hata okuması kısa", "", short, []string{"APP_CORE: 5.000 çağrı, 40 hata", "son hatanın saati bilinmiyor", "RPT_USER: 10 çağrı, 0 hata", "son 3sa içinde hata almadı; daha öncesinin"}, []string{"Bu pencerede hata almadı"}, 0},
		{"hata listesi kesik", "", cutGroups, []string{"liste kesildi"}, []string{"hata almadı"}, 0},
		{"servis listesi kesik", "APP_RARE", cutServices, []string{"APP_RARE adı okunan 2 servisin", "bağlanmıyor deme"}, []string{"çağrı görülmedi"}, 0},
		{"kullanıcı listesi kesik", "", cutUsers, []string{"en çok çağıran 50 kullanıcı"}, nil, 0},
		{"geçmiş pencere", "", short, []string{"31/10", "01/11"}, []string{"son 1gün", "son 3sa"}, 48 * time.Hour},
	} {
		got := renderDBUsersTR("SHOPDB", c.user, c.a, to.Add(-24*time.Hour), testWinLabel(to.Add(c.past)))
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q yok\n%s", c.name, w, got)
			}
		}
		for _, w := range c.not {
			if strings.Contains(got, w) {
				t.Errorf("%s: %q olmamalı\n%s", c.name, w, got)
			}
		}
		if len(got) > dbUsersMaxBytes {
			t.Errorf("%s: %d B", c.name, len(got))
		}
	}
}
