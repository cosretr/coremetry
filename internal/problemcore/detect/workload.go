package detect

// workload.go — iş yükü olayının kullanıcıyla bağı (§2.3). "Hazır pod yok" ve
// "çökme" ölçümü kullanıcı etkisini söylemez: prod'da küme bileşenleri tek
// başına P1 açıyordu (2026-12-31 gölge raporu, yeni motor 93, eski 11 Problem).

// Reach — iş yükünün telemetri gönderen servislerle bağı.
type Reach uint8

const (
	ReachPlatform Reach = iota // platform bileşeni: yalnız kanıt, Problem açmaz
	ReachSilent                // uygulama alanında, telemetri göndermiyor: en çok P3
	ReachService               // bir servisin iş yükü
)

// Reached — SAF. system: sistem namespace'i. known: canlı dizin okundu. apps:
// namespace'te telemetri gönderen bir iş yükü görüldü. Dizin okunamadıysa
// "platform" denmez.
func Reached(system, known, apps bool, service string) Reach {
	switch {
	case system || known && !apps && service == "":
		return ReachPlatform
	case service != "":
		return ReachService
	}
	return ReachSilent
}

// LostLoad — SAF: servisin olağan isteğinin en az yarısı gelmiyorsa 5 dakikada
// kaybolan istek; başka bir iş yükü ya da cluster karşılıyorsa 0.
func LostLoad(usual, now float64) float64 {
	if !(usual > 0) || now > usual/2 {
		return 0
	}
	return 5 * (usual - now)
}
