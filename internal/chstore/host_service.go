package chstore

import "strings"

// host_service.go — Windows servisi Problem'inin kimliği (evaluator/host_service.go).
// Kimlik kuralın değil satırın kendisindedir: "host-service:<sunucu>:<servis>".
// Sunucu "*" ise satır, aynı servisin birçok sunucudaki duruşunu tek başına anlatır.
const (
	RuleHostService   = "host-service"
	HostServiceMetric = "host.service_down"
	HostServiceFleet  = "*"
)

// HostServiceProblemID — ad Windows'un verdiği yazımla: başlıkta da o görünür.
func HostServiceProblemID(host, name string) string {
	return RuleHostService + ":" + host + ":" + name
}

// ParseHostServiceID — SAF: HostServiceProblemID'nin tersi. Sunucu adında ":" olmaz.
func ParseHostServiceID(id string) (host, name string, ok bool) {
	rest, ok := strings.CutPrefix(id, RuleHostService+":")
	if !ok {
		return "", "", false
	}
	return strings.Cut(rest, ":")
}
