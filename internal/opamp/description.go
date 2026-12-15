package opamp

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Description — AgentDescription'ın düzleştirilmiş hali (1b'de opamp-go
// protobuf'undan dönüştürülür). Değerler metin; OTel AnyValue'nun metin
// dışı türleri dönüştürücünün işi.
type Description struct {
	Identifying    map[string]string
	NonIdentifying map[string]string
}

// AgentDescriptionRow — opamp_agents satırının description'dan türeyen
// dilimi. Bağlantı, sağlık ve konfig alanları ayrı yollardan dolar; tam
// satır değişiminde (invariant 4) bağlantının sahibi pod hepsini birleştirir.
// entity_id burada YOK: K8s cluster kökü Remote Cluster kaydına `same_as`
// ile, Windows host'u entity katmanındaki terfiye bağlı — ikisi de G/Ç ister
// ve ad eşleştirmesi yapılmaz (K8).
type AgentDescriptionRow struct {
	InstanceUID     string
	ServiceName     string
	ServiceVersion  string
	AgentKind       string
	Env             string
	Fleet           string
	HostName        string
	HostID          string
	K8sCluster      string
	K8sNamespace    string
	K8sPod          string
	K8sPodUID       string
	DescriptionJSON string
	Packages        map[string]string // S6 paket adı → sürüm
}

// Issue — sözleşme ihlali. Blocking olanlar bağlantıyı reddettirir; diğerleri
// satırı yazdırır, UI'da gösterilir.
type Issue struct {
	Code     string // missing_required | uid_mismatch | invalid_value | unknown_package
	Key      string // öznitelik anahtarı
	Blocking bool
}

// Blocking — en az bir engelleyici issue var mı.
func Blocking(is []Issue) bool {
	for _, i := range is {
		if i.Blocking {
			return true
		}
	}
	return false
}

// S2 anahtarları.
const (
	AttrServiceName    = "service.name"
	AttrServiceVersion = "service.version"
	AttrInstanceID     = "service.instance.id"
	AttrEnv            = "deployment.environment.name"
	AttrAgentKind      = "coremetry.agent.kind"
	AttrFleet          = "coremetry.fleet"
	AttrHostName       = "host.name"
	AttrHostID         = "host.id"
	AttrK8sCluster     = "k8s.cluster.name"
	AttrK8sNamespace   = "k8s.namespace.name"
	AttrK8sPod         = "k8s.pod.name"
	AttrK8sPodUID      = "k8s.pod.uid"
	AttrK8sNode        = "k8s.node.name"

	packageAttrPrefix = "coremetry.package."
	packageAttrSuffix = ".version"
)

// AgentKinds — S2 `coremetry.agent.kind` değer kümesi.
var AgentKinds = map[string]bool{"collector": true, "windows-agent": true, "collector-gateway": true}

// PackageNames — S6 paket adları.
var PackageNames = map[string]bool{
	"otelcol": true, "dotnet-autoinstrumentation": true, "java-agent": true, "coremetry-windows-agent": true,
}

var (
	fleetRe = regexp.MustCompile(`^[a-z0-9-]{1,63}$`)
	// extension varsayılan non-identifying öznitelikleri (X5) — herkes için zorunlu.
	requiredNonIdent = []string{"os.type", "host.arch", AttrHostName, "os.description"}
	k8sAttrs         = []string{AttrK8sCluster, AttrK8sNamespace, AttrK8sPod, AttrK8sPodUID, AttrK8sNode}
)

// MapDescription — S2 sözleşmesini uygular. Satır her durumda döner (UID
// dolu, description_json geçerli JSON); reddetme kararı Blocking(issues).
// Engelleyici yalnız ikisi: service.instance.id ≠ UID ve ortam yokluğu (token
// kapsamı K4 ortamsız denetlenemez).
func MapDescription(uid InstanceUID, d Description) (AgentDescriptionRow, []Issue) {
	id := d.Identifying
	ni := d.NonIdentifying
	get := func(m map[string]string, k string) string { return strings.TrimSpace(m[k]) }

	var issues []Issue
	missing := func(k string, blocking bool) {
		issues = append(issues, Issue{Code: "missing_required", Key: k, Blocking: blocking})
	}

	row := AgentDescriptionRow{
		InstanceUID:    uid.String(),
		ServiceName:    get(id, AttrServiceName),
		ServiceVersion: get(id, AttrServiceVersion),
		Env:            get(ni, AttrEnv),
		HostName:       get(ni, AttrHostName),
		HostID:         get(ni, AttrHostID),
		K8sCluster:     get(ni, AttrK8sCluster),
		K8sNamespace:   get(ni, AttrK8sNamespace),
		K8sPod:         get(ni, AttrK8sPod),
		K8sPodUID:      get(ni, AttrK8sPodUID),
		Packages:       map[string]string{},
	}

	// identifying
	if row.ServiceName == "" {
		missing(AttrServiceName, false)
	}
	if row.ServiceVersion == "" {
		missing(AttrServiceVersion, false)
	}
	if got, err := ParseInstanceUIDText(id[AttrInstanceID]); err != nil || got != uid {
		// Operator decision (2026-12-15): not blocking. The opamp extension's
		// instance_uid (v7) and the Collector's service.instance.id (v4)
		// differ by default; rejecting would lock out every GitOps-managed
		// Collector. The OpAMP instance_uid stays the identity; the mismatch
		// is recorded as a visible issue.
		issues = append(issues, Issue{Code: "uid_mismatch", Key: AttrInstanceID})
	}

	// non-identifying
	for _, k := range requiredNonIdent {
		if get(ni, k) == "" {
			missing(k, false)
		}
	}
	if row.Env == "" {
		missing(AttrEnv, true)
	}
	switch kind := get(ni, AttrAgentKind); {
	case kind == "":
		missing(AttrAgentKind, false)
	case !AgentKinds[kind]:
		issues = append(issues, Issue{Code: "invalid_value", Key: AttrAgentKind})
	default:
		row.AgentKind = kind
	}
	if f, ok := ni[AttrFleet]; ok {
		if fleetRe.MatchString(f) {
			row.Fleet = f
		} else {
			issues = append(issues, Issue{Code: "invalid_value", Key: AttrFleet})
		}
	}

	// K8s ajanı: herhangi bir k8s.* özniteliği varsa beşlinin hepsi zorunlu;
	// değilse (Windows/VM) host.id zorunlu.
	isK8s := false
	for _, k := range k8sAttrs {
		if get(ni, k) != "" {
			isK8s = true
			break
		}
	}
	if isK8s {
		for _, k := range k8sAttrs {
			if get(ni, k) == "" {
				missing(k, false)
			}
		}
	} else if row.HostID == "" {
		missing(AttrHostID, false)
	}

	// Paketler: coremetry.package.<ad>.version
	for k, v := range ni {
		if !strings.HasPrefix(k, packageAttrPrefix) || !strings.HasSuffix(k, packageAttrSuffix) {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(k, packageAttrPrefix), packageAttrSuffix)
		if !PackageNames[name] {
			issues = append(issues, Issue{Code: "unknown_package", Key: k})
			continue
		}
		row.Packages[name] = strings.TrimSpace(v)
	}

	row.DescriptionJSON = descriptionJSON(d)
	return row, issues
}

// descriptionJSON — tüm öznitelikler olduğu gibi (invariant 1). encoding/json
// map anahtarlarını sıralar → aynı girdi aynı metin.
func descriptionJSON(d Description) string {
	nz := func(m map[string]string) map[string]string {
		if m == nil {
			return map[string]string{}
		}
		return m
	}
	b, err := json.Marshal(struct {
		Identifying    map[string]string `json:"identifying"`
		NonIdentifying map[string]string `json:"non_identifying"`
	}{nz(d.Identifying), nz(d.NonIdentifying)})
	if err != nil { // map[string]string için olmaz
		return "{}"
	}
	return string(b)
}

// StoredIssues — opamp_agents.description_json'dan sözleşme issue'larını
// yeniden türetir (dilim 1d, ajan çekmecesi). Issue'lar satırda ayrı sütun
// olarak saklanmaz; aynı MapDescription kuralı aynı sonucu verir (engelleyici
// olanlar satırı zaten yazdırmaz, kalanlar uyarıdır: uid_mismatch vb.).
// Boş ya da bozuk JSON → nil (description henüz gelmedi).
func StoredIssues(uidText, descJSON string) []Issue {
	if strings.TrimSpace(descJSON) == "" {
		return nil
	}
	var d struct {
		Identifying    map[string]string `json:"identifying"`
		NonIdentifying map[string]string `json:"non_identifying"`
	}
	if err := json.Unmarshal([]byte(descJSON), &d); err != nil {
		return nil
	}
	uid, err := ParseInstanceUIDText(uidText)
	if err != nil {
		return nil
	}
	_, issues := MapDescription(uid, Description{Identifying: d.Identifying, NonIdentifying: d.NonIdentifying})
	return issues
}
