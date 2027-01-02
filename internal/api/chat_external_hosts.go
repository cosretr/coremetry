package api

// chat_external_hosts.go — dependencies view=outbound, hedefsiz: dış hedeflerin
// hata ve süre sıralaması.
//
// Sohbet turu 1 (2027-01-01): "dış servislerden hata dönen var mı" sorusuna
// hiçbir araç cevap veremiyordu; outbound görünümü tam host adı istiyor, model
// adı bilmiyordu. Okuma /external sayfasının topoloji özetidir (ham span yok).

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	externalHostsTop     = 8
	externalHostsCallers = 3
)

// externalHostsSeam — test dikişi (nil → gerçek okuma).
var externalHostsSeam func(ctx context.Context, from, to time.Time) ([]chstore.ExternalHost, error)

func (s *Server) lfExternalHosts(ctx context.Context, cp *lfRecorder, route guidedRoute, from, to time.Time) (bool, error) {
	read := externalHostsSeam
	if read == nil {
		if s.store == nil {
			return false, nil
		}
		read = s.store.GetExternalHosts
	}
	rows, err := read(ctx, from, to)
	if err != nil {
		return false, err
	}
	cp.text = externalHostsTextTR(rows, route.Service, route.Env)
	cp.links = []guidedAnswerLink{{Label: "External", Href: linkWindowBetween(from, to).apply("/external")}}
	return true, nil
}

// externalHostsTextTR — SAF: hata sayısına göre dış hedefler + en yavaşları.
// service doluysa yalnız onun çağırdığı hedefler; satır sayıları hedefin
// bütün çağıranlarınındır ve metin bunu söyler.
func externalHostsTextTR(rows []chstore.ExternalHost, service, env string) string {
	in := make([]chstore.ExternalHost, 0, len(rows))
	var calls, errs uint64
	var unknown []string // çağıran listesi tavanlı: servis listede yoksa "çağırmıyor" denemez
	for _, r := range rows {
		if r.Calls > 0 && service != "" && int(r.Callers) > len(r.CallerNames) && !containsFold(r.CallerNames, service) {
			unknown = append(unknown, r.Host)
		}
		if r.Calls == 0 || (service != "" && !containsFold(r.CallerNames, service)) {
			continue
		}
		in = append(in, r)
		calls, errs = calls+r.Calls, errs+r.Errors
	}
	var b strings.Builder
	scope := "Dış hedefler"
	if service != "" {
		scope = service + " servisinin çağırdığı dış hedefler"
	}
	if env != "" {
		fmt.Fprintf(&b, "Ortam süzgeci (%s) uygulanmadı: bu okuma ortam ayırmaz.\n", env)
	}
	if len(in) == 0 {
		if len(unknown) == 0 {
			fmt.Fprintf(&b, "%s: bu aralıkta dış çağrı kaydı yok.\n", scope)
		}
		if service != "" {
			b.WriteString(externalHostsScopeTR)
		}
		b.WriteString(externalHostsUnknownTR(service, unknown))
		return b.String()
	}
	fmt.Fprintf(&b, "%s: %d hedef, %s çağrı, %s hata.", scope, len(in), trThousands(calls), trThousands(errs))
	if service != "" {
		b.WriteString(" Sayılar hedefin bütün çağıranlarını kapsar.")
	}
	b.WriteByte('\n')
	sort.SliceStable(in, func(i, j int) bool {
		if in[i].Errors != in[j].Errors {
			return in[i].Errors > in[j].Errors
		}
		return in[i].Calls > in[j].Calls
	})
	if in[0].Errors == 0 {
		b.WriteString("Hata dönen dış hedef yok.\n")
	} else {
		b.WriteString("Hata dönenler, çoktan aza:\n")
		for i, r := range in {
			if i == externalHostsTop || r.Errors == 0 {
				break
			}
			fmt.Fprintf(&b, "%d. %s\n", i+1, externalHostLineTR(r))
		}
	}
	slow := append([]chstore.ExternalHost(nil), in...)
	sort.SliceStable(slow, func(i, j int) bool { return slow[i].P99Ms > slow[j].P99Ms })
	b.WriteString("En yavaşlar, p99'a göre:\n")
	for i, r := range slow {
		if i == externalHostsCallers {
			break
		}
		fmt.Fprintf(&b, "%d. %s\n", i+1, externalHostLineTR(r))
	}
	b.WriteString(externalHostsUnknownTR(service, unknown))
	return b.String()
}

// externalHostsScopeTR — boş sonuç "servis hiçbir şey çağırmıyor" diye okundu;
// oysa bu görünüm yalnız izlenmeyen dış host'ları sayar.
const externalHostsScopeTR = "Bu görünüm yalnız dış host'ları sayar; servisin çağırdığı İÇ servisler, veritabanları ve kuyruklar burada yoktur, " +
	"onlar için dependencies view=topology çağır. Buradan \"hiçbir şey çağırmıyor\" sonucu çıkmaz.\n"

// externalHostsUnknownTR — SAF: çok çağıranlı hedeflerde servisin çağırıp
// çağırmadığı bu okumadan bilinmez; susmak "çağırmıyor" diye okunurdu.
func externalHostsUnknownTR(service string, hosts []string) string {
	if len(hosts) == 0 {
		return ""
	}
	names, more := hosts, ""
	if len(names) > externalHostsTop {
		names, more = hosts[:externalHostsTop], fmt.Sprintf(" ve %d hedef daha", len(hosts)-externalHostsTop)
	}
	return fmt.Sprintf("Çağıran listesi tam okunamayan hedefler (%s çağırıyor olabilir, bilinmiyor): %s%s.\n", service, strings.Join(names, ", "), more)
}

func externalHostLineTR(r chstore.ExternalHost) string {
	names := r.CallerNames
	if len(names) > externalHostsCallers {
		names = names[:externalHostsCallers]
	}
	line := fmt.Sprintf("%s: %s çağrı, %s hata (%%%s), ortalama %s ms, p99 %s ms", r.Host, trThousands(r.Calls),
		trThousands(r.Errors), trDec(r.ErrorRate, 2), trDec(r.AvgMs, 0), trDec(r.P99Ms, 0))
	if len(names) > 0 {
		line += "; çağıran: " + strings.Join(names, ", ")
		if more := int(r.Callers) - len(names); more > 0 {
			line += fmt.Sprintf(" ve %d servis daha", more)
		}
	}
	return line + "."
}
