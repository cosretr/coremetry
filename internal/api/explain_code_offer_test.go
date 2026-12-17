package api

import (
	"context"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/devops"
)

func TestNewCodeOfferHint(t *testing.T) {
	stack := "com.example.BadOrder: amount\n\tat org.springframework.web.Filter.run(Filter.java:10)\n\tat com.example.orders.OrderMapper.toRequest(OrderMapper.java:42)\n"
	h := newCodeOfferHint(stack, "com.example.BadOrder", "orders-api", "OP1", nil)
	if h == nil || *h != (codeOfferHint{File: "OrderMapper.java", Line: 42, Method: "OrderMapper.toRequest", ExType: "BadOrder", Service: "orders-api"}) {
		t.Fatalf("stack: %+v", h)
	}
	if h := newCodeOfferHint("", "", "orders-api", "OP1", nil); h == nil || h.Operation != "OP1" || h.File != "" {
		t.Fatalf("operasyon: %+v", h)
	}
	if h := newCodeOfferHint("", "", "orders-api", "", nil); h != nil {
		t.Fatalf("bilinen bir şey yoksa ipucu yok: %+v", h)
	}
}

func TestFinishCodeAnswerAddsSource(t *testing.T) {
	cc := devops.CodeContext{Windows: []devops.CodeWindow{{Path: "src/OrderMapper.java", Line: 2, Content: "1| a\n>>> 2| map(x);\n3| c"}}}
	got := finishCodeAnswer("Business hata\nKARAR: x.\nKod bulgusu: OrderMapper.java:2 boş.\nSonraki adım: y.", cc)
	if !strings.Contains(got, "// src/OrderMapper.java:1-3\n1| a\n>>> 2| map(x);\n3| c\n```\nSonraki adım") {
		t.Fatalf("kaynak satırları yok:\n%s", got)
	}
}

// Kod okunan açıklama turu konuşmayı yerel modele kilitler; okunamayan kilitlemez.
func TestExplainCodeReadLocksConversation(t *testing.T) {
	s := &Server{}
	n := 0
	emit := func(kind string, _ any) {
		if kind == codeLockEvent {
			n++
		}
	}
	s.noteExplainCodeRead(context.Background(), emit, devops.CodeContext{Reason: "yok"})
	if n != 0 {
		t.Fatal("kod yokken kilit")
	}
	s.noteExplainCodeRead(context.Background(), emit, devops.CodeContext{Windows: []devops.CodeWindow{{Path: "A.java", Content: "1| a"}}})
	if n != 1 {
		t.Fatal("kod okununca kilit olayı beklenir")
	}
}
