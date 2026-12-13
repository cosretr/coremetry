package chstore

import (
	"errors"
	"strings"
	"testing"
)

// v0.10.2631 — operator-reported (test ortamı): host listesinin başındaki
// düğümün açılış DDL işçisi başlamamıştı; CREATE DATABASE … ON CLUSTER her
// açılışta kod 722 döndü ve pod dönüp durdu. pickDDLHosts DDL'i başlatacak
// host'ları seçer; bu test seçimi pinler. Host adları uydurmadır.
func TestPickDDLHosts(t *testing.T) {
	down := errors.New(ddlDownSample)
	queued := errors.New("code: 159, message: Distributed DDL task is not finished on 1 of 4 hosts, going to execute the query in background")
	dial := errors.New("dial tcp: i/o timeout")
	cases := []struct {
		name       string
		res        map[string]error
		wantUsable string
		wantDown   string
		wantOK     bool
	}{
		{"ilk host düşük, kalanlar sağlam", map[string]error{"h1": down}, "h2,h3,h4", "h1", true},
		{"hiçbiri düşük değil: liste ve sıra aynı", map[string]error{}, "h1,h2,h3,h4", "", true},
		{"kuyruğa alındı (159) doğrulanmış sayılır", map[string]error{"h1": down, "h2": queued}, "h2,h3,h4", "h1", true},
		{"erişilemeyen host doğrulanmışların arkasında kalır", map[string]error{"h1": down, "h2": dial}, "h3,h4,h2", "h1", true},
		{"hepsi düşük: seçim yok", map[string]error{"h1": down, "h2": down, "h3": down, "h4": down}, "", "h1,h2,h3,h4", false},
		{"düşük + erişilemeyen, doğrulanan yok: seçim yok", map[string]error{"h1": down, "h2": dial, "h3": dial, "h4": dial}, "", "h1", false},
	}
	hosts := []string{"h1", "h2", "h3", "h4"}
	for _, c := range cases {
		var probed []string
		usable, dn, ok := pickDDLHosts(hosts, func(h string) error {
			probed = append(probed, h)
			return c.res[h]
		})
		if strings.Join(usable, ",") != c.wantUsable || strings.Join(dn, ",") != c.wantDown || ok != c.wantOK {
			t.Errorf("%s: usable=%v down=%v ok=%v", c.name, usable, dn, ok)
		}
		if strings.Join(probed, ",") != "h1,h2,h3,h4" {
			t.Errorf("%s: her host bir kez, sırayla sondalanmalı: %v", c.name, probed)
		}
	}
	if hosts[0] != "h1" || len(hosts) != 4 {
		t.Error("girdi listesi yerinde değişmemeli")
	}
}
