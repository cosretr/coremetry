package api

// chat_loopfirst_knowledge_test.go — v0.10.2497: wiki araçları döngü-önce
// evrende yoktur (operatör kararı 6 a: wiki kademesi önde). Bilgi sorusu
// döngü-önce turda da cevabını wiki kademesinden alır: araç döngüsüne ve
// modele araç kataloğuyla hiç gidilmez, kaynak bağlantısı cevaptadır.

import (
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/wiki"
)

func TestLoopFirstKnowledgeQuestionIsAnsweredByTheWikiTier(t *testing.T) {
	api := &fakeWikiAPI{pages: map[string]string{"/Runbooks/Restart svc-orders": runbookText}}
	withWikiService(t, wiki.Config{Enabled: true}, api)
	seen := withFakeNarrator(t, "svc-orders'ı yeniden başlatmak için rollout restart çalıştırılır.")
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	run := lfV2Exchange(t, auth.RoleViewer, "svc-orders runbook'unda yeniden başlatma nasıl anlatılıyor?", nil)
	if len(run.bodies) != 0 {
		t.Fatalf("bilgi sorusu araç döngüsüne inmemeli: %d model çağrısı (döngü)", len(run.bodies))
	}
	if len(*seen) != 1 || !strings.Contains((*seen)[0], "kubectl rollout restart deploy/svc-orders") {
		t.Fatalf("wiki kademesi sayfa metniyle bir kez anlatmalı: %q", *seen)
	}
	for _, w := range []string{"rollout restart çalıştırılır", "https://devops.example.test/"} {
		if !strings.Contains(run.stream, w) {
			t.Errorf("v2 akışında %q yok (cevap / kaynak bağlantısı)", w)
		}
	}
	if calls := run.tools.snapshot(); len(calls) != 0 {
		t.Errorf("araç yürümemeli: %+v", calls)
	}
}
