package api

// exception_scope.go — v0.10.2692: Exceptions listesinin ortam + takım kapsamı.
// Gövde api.go listExceptionGroups'tan TAŞINDI (davranış aynı) ki CSV dışa
// aktarımı (triage_export.go) ekrandaki listeyle aynı servis kümesini okusun;
// ikinci bir kopya zamanla ayrışırdı.

import (
	"context"
	"log"
)

// exceptionScopeServices — ?env= + ?ownerTeam= / ?sreTeam= → servis kümesi.
// scoped=false: kısıt yok. scoped=true ve boş küme: BOŞ sayfa (kısıtsız DEĞİL,
// v0.8.310) — çağıran sorguya gitmeden boş döner.
//
// Ortam ÖNCE çözülür ki takım süzgeciyle KESİŞEBİLSİN: ikisi birden seçiliyse
// cevap "bu takımın BU ortamdaki servisleri", biri diğerini ezmez. Env haritası
// hatası SOFT-FAIL → kısıtsız (kardeş yüzeylerle aynı duruş: geçici bir CH
// tökezlemesi ateş eden bir P1'i saklayamamalı). Takım süzgeci bilerek farklı
// (hata döner): o operatörün açık daraltma isteği.
//
// Exception grupları HER ZAMAN bir servis taşır; inbox'taki "servissiz satır
// her zaman sayılır" istisnasının burada karşılığı yok: katı IN.
func (s *Server) exceptionScopeServices(ctx context.Context, env, ownerTeam, sreTeam string) ([]string, bool, error) {
	var envServices []string
	envScoped := false
	if env != "" {
		if members, err := s.store.EnvMemberServices(ctx, env); err == nil {
			envServices, envScoped = members, true
			if envServices == nil {
				// "Çözüldü ama boş" ≠ "kısıt yok": nil, intersectServices'te
				// "bu eksenden kısıt yok" demek; süzgeç sessizce kaybolurdu.
				envServices = []string{}
			}
		} else {
			log.Printf("[exception-groups] env %q çözülemedi (kısıtsız devam): %v", env, err)
		}
	}
	if ownerTeam == "" && sreTeam == "" {
		return envServices, envScoped, nil
	}
	mds, err := s.store.ListServiceMetadata(ctx)
	if err != nil {
		return nil, false, err
	}
	svcs := servicesForTeam(s.teamAliasesCtx(ctx), mds, ownerTeam, sreTeam)
	if envScoped {
		svcs = intersectServices(svcs, envServices)
	}
	return svcs, true, nil
}
