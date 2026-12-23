package api

// copilot_code_pin.go — v0.10.2682 (operatör onayı 2026-12-23): yığın logdan
// geldiğinde servis adı LOG kaydının adıdır ("orders-api"); katalog pini ise
// span adıyla ("orders-api-prod") kayıtlıdır. Ad tutmayınca pin sessizce
// atlanıyor ve depo konvansiyondan tahmin ediliyordu — operatörün pinle
// kapattığı yanlış depo geri açılıyordu.

import (
	"context"
	"sort"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/devops"
)

// spanServiceNames — SAF: span'lerdeki tekil servis adları, sıralı.
func spanServiceNames(spans []chstore.SpanRow) []string {
	seen := map[string]bool{}
	var out []string
	for _, sp := range spans {
		if n := sp.ServiceName; n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// pinnedStackService — kod yolunun servis adı: stackService'in katalog satırı
// yoksa ve trace'te aynı servisin pinli TEK yazımı varsa o yazım.
func (s *Server) pinnedStackService(ctx context.Context, stackService string, spanServices []string) string {
	if s.devops == nil || s.store == nil {
		return stackService
	}
	return siblingPinService(stackService, spanServices, s.devops.ResolveConfig(), func(name string) (string, bool, error) {
		md, err := s.store.GetServiceMetadataStrict(ctx, name)
		if err != nil || md == nil {
			return "", false, err
		}
		return md.Repository, true, nil
	})
}

// siblingPinService — SAF çekirdek (read: ad → depo pini, satır var mı, hata).
//
//   - stackService'in satırı varsa (pini boş olsa da) ya da okunamadıysa ad
//     AYNEN döner: kararı pinReadDecision verir.
//   - Yazımın satırı okunamazsa o yazım döner; buildCodeContext aynı okumayı
//     yineler ve hata sürüyorsa adımı iptal eder (fail-closed, v0.9.1236).
//   - Yazımlar FARKLI depolara pinliyse seçim yapılmaz (bugünkü davranış).
func siblingPinService(stackService string, spanServices []string, cfg devops.ResolveConfig, read func(string) (string, bool, error)) string {
	if stackService == "" {
		return stackService
	}
	var sib []string
	for _, n := range spanServices {
		if n == stackService {
			return stackService
		}
		if devops.SameService(n, stackService, cfg) {
			sib = append(sib, n)
		}
	}
	if len(sib) == 0 {
		return stackService
	}
	if _, found, err := read(stackService); err != nil || found {
		return stackService
	}
	pick, pin := stackService, ""
	for _, n := range sib {
		repo, _, err := read(n)
		if err != nil {
			return n
		}
		repo, _ = pinReadDecision(repo, true, nil)
		switch {
		case repo == "" || repo == pin:
		case pin != "":
			return stackService
		default:
			pick, pin = n, repo
		}
	}
	return pick
}
