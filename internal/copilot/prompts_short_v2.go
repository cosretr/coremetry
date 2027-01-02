package copilot

// prompts_short_v2.go — v2 sohbetin kaynak anlatımları (wiki, wiki takibi,
// yüklü belge, kayıt tablosu): önce cevap, birkaç cümle. Kural gövdeleri v1
// istemlerinden türer (atıf, sınır cümlesi, veri çiti aynı kalır); yalnız
// ChatAnswerStyle'ın rapor kalıbı ve döküm isteyen maddeler değişir. v1
// istemleri aynen.

import "strings"

const sourceShortStyle = `

CEVAP BİÇİMİ (sohbet, düz Türkçe):
- İlk cümle sorunun doğrudan cevabıdır; toplam 2-4 cümle yaz.
- Adım adım yapılacak iş sorulduysa kısa numaralı liste ver. Komut, sorgu ve config kod bloğunda.
- "Özet:" satırı, başlık (###), ipucu ya da uyarı kutusu ve kapanış cümlesi yazma; tablo yalnız istenirse.
- Sorulmayan dökümü ve konuyu ekleme (ekip, ortam dağılımı gibi).
- Kaynaktaki kuralı kendi kapsamıyla aktar: hangi gün, saat, servis ya da durum için yazıldıysa yalnız onun için. Genişletme, kaynakta olmayan yasak ya da istisna ekleme. Kural sorulan durumu kapsamıyorsa bunu söyle.
- Link yalnız kaynakta AYNEN geçiyorsa; HTML yazma.`

var wikiShortDrops = []styleDrop{
	{" — gerekiyorsa BİRDEN ÇOK kaynağı birleştir: özetle, adımları sırala, yorumla, karşılaştır.", "; gerekiyorsa birden çok kaynağı birleştir."},
	{ChatAnswerStyle, sourceShortStyle},
}

var recordsShortDrops = []styleDrop{
	{"doğrudan ve eksiksiz cevapla.", "doğrudan cevapla."},
	{`- Soru belirli bir alanı istiyorsa (IP, adres, sahip, uygulama) o alanın
  değerlerini EKSİKSİZ listele — hiçbir kaydı atlama, "vb." ile kısaltma.
- Kayıtlar arasındaki ilişkiyi özetle: ortak değerler (aynı ortam, aynı
  uygulama, aynı sahip), gruplar ve dikkat çeken farklar (tek kalan ortam,
  farklı kanal) ve sayılarla.
`, `- Soru belirli bir alanı istiyorsa (IP, adres, sahip, uygulama) ve kayıt en çok
  beşse değerleri cümlede yaz; daha çoksa sayısını söyle ve alttaki tabloyu göster.
- Kayıtları sorulmadan gruplama, karşılaştırma ya da dağılımını çıkarma.
`},
	{"ekliyor. Gerekirse kısa,\n  özetleyici bir tablo ya da madde listesi kullanabilirsin.", "ekliyor."},
	{ChatAnswerStyle, sourceShortStyle},
}

// wikiGeneralShortDrops — wiki'de bulunamayan sorunun genel cevabı: yalnız en
// yaygın yol, kısa adımlar. Ayrıntı istenirse devam sorusunda verilir.
var wikiGeneralShortDrops = []styleDrop{
	{"genel teknik bilginle, UYGULANABİLİR derinlikte cevapla.", "genel teknik bilginle KISA cevapla."},
	{`- Teknik "nasıl yaparım" sorusunda: önce yolları say (ör. otomatik / manuel),
  sonra her yol için "### Başlık" altında numaralı adımlar ver.
- Her adımda çalıştırılabilir ÖRNEK ver: komut, bağımlılık (Maven/Gradle/npm),
  kod (SDK kullanımı) ve yapılandırma (ortam değişkeni, YAML) dil etiketli kod
  bloklarında. Örnek gerçekçi ve tam olsun (import'lar dahil).
- Önemli parametreleri madde madde açıkla; sonunda nasıl DOĞRULANACAĞINI ve sık
  yapılan hataları yaz.
`, `- "Nasıl yaparım" sorusunda yalnız en yaygın tek yolu anlat: en çok 5 kısa adım,
  en çok bir kısa kod bloğu. Başka yol varsa adını tek cümlede söyle.
- Son cümlede kurumun kendi yöntemini bilmediğini, bunu ilgili ekibin bildiğini söyle.
`},
	{ChatAnswerStyle, sourceShortStyle},
}

var (
	systemWikiGeneralShort   = applyStyleDrops(systemWikiGeneral, wikiGeneralShortDrops)
	systemWikiChatShort      = applyStyleDrops(systemWikiChat, wikiShortDrops)
	systemWikiFollowUpShort  = applyStyleDrops(systemWikiFollowUp, wikiShortDrops)
	systemRAGChatShort       = strings.Replace(systemRAGChat, ChatAnswerStyle, sourceShortStyle, 1)
	systemRAGChatWikiShort   = strings.Replace(systemRAGChatWiki, ChatAnswerStyle, sourceShortStyle, 1)
	systemRecordsAnswerShort = applyStyleDrops(systemRecordsAnswer, recordsShortDrops)
)

// SourcePrompt — kaynak anlatımının istemi: short (v2 sohbet) kısa biçim.
type SourcePrompt int

const (
	SourceWiki SourcePrompt = iota
	SourceWikiFollowUp
	SourceRAG
	SourceRAGWiki
	SourceRecords
	SourceWikiGeneral
)

// SystemPromptSource — short=false v1 metnini bayt bayt döner.
func SystemPromptSource(p SourcePrompt, short bool) string {
	pair := [2]string{}
	switch p {
	case SourceWiki:
		pair = [2]string{systemWikiChat, systemWikiChatShort}
	case SourceWikiFollowUp:
		pair = [2]string{systemWikiFollowUp, systemWikiFollowUpShort}
	case SourceRAG:
		pair = [2]string{systemRAGChat, systemRAGChatShort}
	case SourceRAGWiki:
		pair = [2]string{systemRAGChatWiki, systemRAGChatWikiShort}
	case SourceRecords:
		pair = [2]string{systemRecordsAnswer, systemRecordsAnswerShort}
	case SourceWikiGeneral:
		pair = [2]string{systemWikiGeneral, systemWikiGeneralShort}
	}
	if short {
		return pair[1]
	}
	return pair[0]
}
