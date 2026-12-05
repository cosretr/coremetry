package chstore

import "testing"

// detailRoute (api/chat_detail_route.go): alan yok, boş ya da bilinmeyen =
// on; yazılı "off" saklanır ve kapalı okunur.
func TestCosreConversationDetailRouteField(t *testing.T) {
	if DefaultCosreConversation().DetailRoute != CosreArgFillOn {
		t.Fatalf("varsayılan %q, want on", DefaultCosreConversation().DetailRoute)
	}
	for _, tc := range []struct{ raw, want string }{
		{`{"state":true}`, CosreArgFillOn},
		{`{"detailRoute":"off"}`, CosreArgFillOff},
		{`{"detailRoute":"on"}`, CosreArgFillOn},
		{`{"detailRoute":"bogus"}`, CosreArgFillOn},
		{`{"detailRoute":""}`, CosreArgFillOn},
	} {
		c, ok := parseCosreConversation([]byte(tc.raw))
		if !ok || c.DetailRoute != tc.want {
			t.Errorf("%s → detailRoute=%q, want %q", tc.raw, c.DetailRoute, tc.want)
		}
	}
}
