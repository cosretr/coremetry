package copilot

import (
	"strings"
	"testing"
)

// Wiki ve envanter anlatımı v2 sohbette rapor kalıbı istemez: önce cevap, 2-4
// cümle, sorulmayan döküm yok, kaynaktaki kural genişletilmez.
func TestShortSourcePrompts(t *testing.T) {
	for p, v1 := range map[SourcePrompt]string{
		SourceWiki: SystemPromptWikiChat(), SourceWikiFollowUp: SystemPromptWikiFollowUp(), SourceRAG: SystemPromptRAGChat(),
		SourceRAGWiki: SystemPromptRAGChatWiki(), SourceRecords: SystemPromptRecordsAnswer(),
		SourceWikiGeneral: SystemPromptWikiGeneral(),
	} {
		if SystemPromptSource(p, false) != v1 {
			t.Errorf("%d: v1 istemi değişti", p)
		}
		s := SystemPromptSource(p, true)
		for _, bad := range []string{"**Özet:**", "[!TIP]", "[!WARNING]", "### Başlık", "özetle, adımları sırala", "ilişkiyi özetle", "EKSİKSİZ", "eksiksiz cevapla", "özetleyici"} {
			if strings.Contains(s, bad) {
				t.Errorf("%d: kısa istemde %q kaldı", p, bad)
			}
		}
		for _, want := range []string{"İlk cümle sorunun doğrudan cevabıdır", "2-4 cümle", "Genişletme", "Sorulmayan dökümü"} {
			if !strings.Contains(s, want) {
				t.Errorf("%d: kısa istemde %q yok", p, want)
			}
		}
		if len(s) >= len(v1) {
			t.Errorf("%d: kısa istem büyüdü: %d B, v1 %d B", p, len(s), len(v1))
		}
	}
	if w := SystemPromptSource(SourceWiki, true); !strings.Contains(w, "Wikide bulunamadı") || !strings.Contains(w, "<wiki_data>") || !strings.Contains(w, DataNotInstruction) {
		t.Error("atıf / sınır / veri kuralları korunmalı")
	}
	if !strings.Contains(SystemPromptSource(SourceWikiFollowUp, true), WikiNotInPageSentinel) {
		t.Error("takip işareti korunmalı")
	}
}

// Wiki'de bulunamayan soruda v2 uzun kılavuz istemez: tek yol, en çok 5 adım.
func TestWikiGeneralShortPrompt(t *testing.T) {
	s := SystemPromptSource(SourceWikiGeneral, true)
	for _, bad := range []string{"UYGULANABİLİR derinlikte", "önce yolları say", "import'lar dahil", "sık\n  yapılan hataları"} {
		if strings.Contains(s, bad) {
			t.Errorf("kısa istemde %q kaldı", bad)
		}
	}
	for _, want := range []string{"en çok 5 kısa adım", "uydurma sürüm numarası yazma", "UYDURMA"} {
		if !strings.Contains(s, want) {
			t.Errorf("kısa istemde %q yok", want)
		}
	}
}
