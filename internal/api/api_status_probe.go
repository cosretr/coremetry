package api

// unansweredProbes — SAF: durum sayfasının, yoklama süresi dolmadan cevap
// gelmeyen bağımlılık için gösterdiği satırlar. Cevap gelince satır yoklamanın
// sonucuyla değişir; gelmezse "outage" kalır. Eskiden satır adsız ve boş
// kalıyor, sayfanın genel durumu "operational" çıkıyordu.
func unansweredProbes(names ...string) []componentStatus {
	out := make([]componentStatus, 0, len(names))
	for _, n := range names {
		out = append(out, componentStatus{Name: n, Status: "outage", Message: "no answer within the probe time limit"})
	}
	return out
}
