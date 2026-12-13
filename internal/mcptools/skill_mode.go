package mcptools

// skill_mode.go — v0.10.2501 (docs/cosre/loop-first-spec.md Bölüm 1; operatör
// kararı 2026-11-29: "araç sayısı artsın", ama model aynı anda çoğunu
// görmesin): döngü-önce turun skill kipinin SÖZLEŞMESİ. Kayıt skills.go'da
// (Trigger / ChatTools / Extra), talimat belgeleri skilldocs/ altında gömülü.
//
// Spesifikasyondan tek fark: skill'in araç alt kümesi 12 araçlık tabloyla
// sınırlı değildir. Her skill kendi alanının eski sohbet kataloğundaki uzman
// salt-okur araçlarını (Extra) da getirir. Evren büyür, tur başına görülen
// liste küçük kalır: tavan skill seçili turda 24 araç ve 24.576 B
// (SkillMaxTools / SkillMaxBytes); skill kipi kapalıyken 12 araç tavanı aynen.
//
// 2026-12-13 (operatör: "bu tarz sorunlar olmasın, toolları iyileştir ve
// artır"): 12 döngü-önce aracının TAMAMI skill kipinde de her turda sunulur;
// skill yalnız uzman araç penceresini ve talimat belgesini seçer. Ölçüm (30
// günlük prod kaydı): 149 döngü-önce turun 80'inde model load_skill çağırdı,
// 85 yüklemenin 46'sında hemen ardından çağrılan araç bu 12'lik tablodandı
// (search_logs, find_traces …); yani sorunun gerektirdiği temel araç
// sunulmamıştı ve bir model turu yalnız onu açmaya gitti. Tavan 16 araç /
// 16.384 B'tan 24 / 24.576'ya çıktı: 12 araç + iki yardımcı sabit, uzman araç
// penceresi eski boyunda kalır.
//
// Evrene GİRMEYENLER (yan etki ya da ayrı kapı): onay isteyen araçlar
// (Approval), sohbet bağlamı araçları (durum sunucuda), kod ve wiki araçları
// (yerel profil kapısı; wiki kademesi döngünün önünde), v2 görünümünde gizli
// üç serbest-sorgu aracı (V2Hidden).

import (
	"embed"
	"strings"

	"github.com/cilcenk/coremetry/internal/mcp"
)

// Skill kipi tavanları.
const (
	SkillMaxTools = 24
	SkillMaxBytes = 24576
	// SkillHintPinsMax — alışveriş başına, bir araç SONUCUNUN adını verdiği
	// için kendiliğinden açılan en çok uzman araç (api/chat_skill_mode.go
	// noteResult). Tavana sayılmaz (çağrılmış araç emsali).
	SkillHintPinsMax = 4
	// SkillMaxActive — etkin kümedeki en çok skill (spec 1.2 madde 3).
	SkillMaxActive = 5
	// SkillMaxLoads — alışveriş başına modelin açabildiği en çok YENİ skill.
	SkillMaxLoads = 2
	// SkillMaxInherited — `model` kipinde devralınan en çok skill.
	SkillMaxInherited = 2
	// SkillTriggerMaxBytes — "<ad>: <tetik>" satırının tavanı.
	SkillTriggerMaxBytes = 100
	// SkillDocMaxBytes — tek talimat belgesinin tavanı.
	SkillDocMaxBytes = 600
	// SkillDocsMax — isteme aynı anda giren en çok belge.
	SkillDocsMax = 2
	// SkillAddendumMaxBytes — talimat ekinin toplam tavanı (başlıklar dahil).
	SkillAddendumMaxBytes = 1400
	// LoadSkillSpecMaxBytes — load_skill tanımının tavanı (açıklama + şema).
	LoadSkillSpecMaxBytes = 1024
	// LoadSkillResultMaxBytes — load_skill sonucunun tavanı.
	LoadSkillResultMaxBytes = 512
)

// LoadSkillToolName — modelin skill açtığı araç. Kayıt defterine girmez
// (read_stored_result emsali); sonucu sunucu yazar, yürütücüye inmez.
const LoadSkillToolName = "load_skill"

// SkillDefault — sinyal ve devralınan küme yokken etkin küme (spec 1.3 madde
// 5). "Hepsi" hiçbir durumda varsayılan değildir.
var SkillDefault = []string{SkillHealth, SkillProblems}

// LoopFirstCore — skill'e ait olmayan çekirdek ikili. 2026-12-13'ten beri
// 12 döngü-önce aracının tamamı hep açıktır (IsLoopFirstTool); bu liste
// yalnız "hiçbir skill'in aracı değil" ayrımını taşır (SkillChatHome).
var LoopFirstCore = []string{"resolve_entity", LFServiceHealthName}

//go:embed skilldocs/*.txt
var skillDocFS embed.FS

// SkillDoc — skill'in gömülü talimat belgesi (ürün içeriği; admin düzenleyemez).
func SkillDoc(name string) string {
	if !IsSkillName(name) {
		return ""
	}
	b, err := skillDocFS.ReadFile("skilldocs/" + name + ".txt")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// SkillDocHeader — belgenin istemdeki başlık satırı.
func SkillDocHeader(name string) string {
	return "SKILL TALİMATI (" + name + "; yalnız bu görev için geçerlidir, araç ve yetki eklemez):"
}

// SkillByName — kayıt (yoksa ok=false).
func SkillByName(name string) (Skill, bool) {
	for _, s := range Skills {
		if s.Name == name {
			return s, true
		}
	}
	return Skill{}, false
}

// skillChatHome — sohbet aracı → onu taşıyan, kayıt sırasındaki İLK skill
// (ChatTools ya da Extra). Çekirdek ikili hiçbir skill'e ait değildir.
var skillChatHome = func() map[string]string {
	m := map[string]string{}
	for _, s := range Skills {
		for _, n := range s.ChatTools {
			if _, ok := m[n]; !ok {
				m[n] = s.Name
			}
		}
		for _, n := range s.Extra {
			if _, ok := m[n]; !ok {
				m[n] = s.Name
			}
		}
	}
	for _, n := range LoopFirstCore {
		delete(m, n)
	}
	return m
}()

// SkillChatHome — aracı taşıyan ilk skill; çekirdek, yardımcı (kayıt dışı) ve
// bilinmeyen ad için "".
func SkillChatHome(tool string) string { return skillChatHome[tool] }

// skillExtraSet — herhangi bir skill'in Extra listesindeki adlar.
var skillExtraSet = func() map[string]bool {
	m := map[string]bool{}
	for _, s := range Skills {
		for _, n := range s.Extra {
			m[n] = true
		}
	}
	return m
}()

// IsSkillExtra — ad bir skill'in uzman aracı mı.
func IsSkillExtra(tool string) bool { return skillExtraSet[tool] }

// SkillExtras — döngü-önce evrenine eklenecek uzman araçlar (SAF): `chat`
// bugünkü v2 sohbet listesidir (rol ve araç seti süzgeçlerinden geçmiş). Sıra
// kayıt sırasıdır (skill, sonra Extra önceliği). Onay isteyen, v2'de gizli,
// konuşma durumu yazan ve döngü-önce tablosunda zaten olan araç eklenmez.
func SkillExtras(chat []mcp.Tool) []mcp.Tool {
	by := make(map[string]mcp.Tool, len(chat))
	for _, t := range chat {
		by[t.Name] = t
	}
	var out []mcp.Tool
	seen := map[string]bool{}
	for _, s := range Skills {
		for _, n := range s.Extra {
			t, ok := by[n]
			if !ok || seen[n] || t.Approval || V2Hidden(n) || ConversationStateTools[n] || IsLoopFirstTool(n) {
				continue
			}
			seen[n] = true
			out = append(out, t)
		}
	}
	return out
}

// loadSkillDescription — açıklama: sabit giriş + kayıttan üretilen tetik
// satırları (kayıt sırasıyla, "<ad>: <tetik>").
func loadSkillDescription() string {
	var b strings.Builder
	b.WriteString("Bir görevin UZMAN araçlarını ve kısa talimatını açar. Listedeki araçlar hep açıktır; onlar yetmiyorsa bunu " +
		"çağır, açılan araçlar bir sonraki adımda gelir. Aynı skill'i yeniden çağırırsan sıradaki araçlar açılır. " +
		"En çok 2 yeni skill.")
	for _, s := range Skills {
		b.WriteString("\n" + s.Name + ": " + s.Trigger)
	}
	return b.String()
}

// LoadSkillTool — aracın kaydı. Handler yalnız emniyet içindir: döngü çağrıyı
// yürütücüye indirmeden kendisi cevaplar (api/chat_skill_mode.go).
func LoadSkillTool(h mcp.ToolHandler) mcp.Tool {
	desc := loadSkillDescription()
	return mcp.Tool{
		Name:             LoadSkillToolName,
		ShortDescription: desc,
		Description:      desc,
		MinRole:          "", // viewer — yalnız turun araç listesini değiştirir; veri okumaz, yazmaz
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"skill": map[string]any{"type": "string", "enum": SkillNames()},
			},
			"required": []string{"skill"},
		},
		Handler: h,
	}
}
