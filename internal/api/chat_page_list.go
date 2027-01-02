package api

// chat_page_list.go — açık LİSTE sayfası (v2 sohbet). Süzgeçsiz liste
// sayfasında sayfa bağlamı boş sayılıp yazılmıyordu: Problemler sayfasında
// "hangisine önce bakayım?" sorusuna model "hangi servis ya da takım?" dedi.

import (
	"strings"

	agentctx "github.com/cilcenk/coremetry/internal/ai/agent/context"
)

// chatListPages — liste sayfası → ekranda ne listeleniyor.
var chatListPages = map[string]string{
	"problems":     "bütün servislerin açık Problemleri",
	"inbox":        "bütün servislerin hata (exception) grupları",
	"exceptions":   "bütün servislerin hata (exception) grupları",
	"services":     "bütün servisler",
	"endpoints":    "bütün servislerin endpoint'leri",
	"databases":    "bütün veritabanları",
	"slow-queries": "bütün veritabanlarının yavaş sorguları",
	"messaging":    "bütün kuyruk ve topic'ler",
	"external":     "bütün dış API'ler",
	"hosts":        "bütün sunucular",
	"rollouts":     "bütün servislerin deploy'ları",
	"clusters":     "bütün cluster'lar",
	"slos":         "bütün SLO'lar",
}

// chatListPageTR — SAF: seçili öznesi olmayan liste sayfasının olgusal satırı
// ("" = liste değil, özne seçili ya da sohbete sabitlenmiş bağlam var).
func chatListPageTR(page, pinned *agentctx.PageContext) string {
	if page == nil || pinned != nil || page.Service != "" || page.ProblemID != "" || page.ExceptionID != "" ||
		page.Database != "" || page.Topic != "" || page.Operation != "" {
		return ""
	}
	what, ok := chatListPages[page.Page]
	if !ok {
		return ""
	}
	tool := "önce bu listenin kendi aracını çağır."
	if t := chatListTools[page.Page]; t != "" {
		tool = "önce " + t + " çağır."
	}
	if page.Page == "exceptions" || page.Page == "inbox" {
		tool += " Bu sayfada \"hata\" exception grubudur, Problem değil."
	}
	if page.Search != "" || page.Env != "" || page.Cluster != "" || page.Namespace != "" || len(page.Filters) > 0 {
		return "AÇIK LİSTE (SÜZÜLMÜŞ): ekranda " + strings.Replace(what, "bütün ", "", 1) + " var, ama yalnız sayfadaki süzgece uyanlar. \"Hangisi\", \"bunlar\", \"bu liste\" bunları kasteder: " + tool + " Sayfadaki arama, ortam, cluster ve süzgeci araca taşı; araç almıyorsa cevabın süzgeçsiz olduğunu yaz.\n\n"
	}
	return "AÇIK LİSTE: ekranda " + what + " var. \"Hangisi\", \"hangisine\", \"bunlar\", \"bu liste\" bunları kasteder: servis ya da takım sormadan kapsamsız oku; cevap bu listedekilerden biridir, " + tool + "\n\n"
}

// chatListTools — liste sayfası → o listeyi okuyan araç ("" = tek araç yok).
// Hatalar sayfasında "bugün yeni hata var mı" Problem listesinden cevaplandı.
var chatListTools = map[string]string{
	"problems":     "problems",
	"inbox":        "list_exception_groups",
	"exceptions":   "list_exception_groups",
	"services":     "list_services",
	"endpoints":    "get_operation_health",
	"databases":    "get_db_health",
	"slow-queries": "get_db_health",
	"messaging":    "get_messaging_health",
	"hosts":        "list_hosts",
	"rollouts":     "list_deploys",
	"slos":         "list_slo_status",
}

// chatListAskStems — ekrandaki listeyi gösteren sözler (token öneki).
var chatListAskStems = []string{"hangisi", "hangiler", "bunlar", "şunlar", "sunlar", "ekrandaki", "listede", "which"}

// chatListAsk — SAF: özne seçilmemiş liste sayfasında "hangisinde sorun var"
// biçimi. Sayfanın araç grubu o zaman ÖNE geçer: "sorun" sözcüğü Mesajlaşma
// sayfasında Problem araçlarını seçtiriyor, kuyruk aracı hiç sunulmuyordu.
func chatListAsk(question string, page *agentctx.PageContext) bool {
	return chatListPageTR(page, nil) != "" && tokenHasPrefix(guidedTokens(normalizeGuidedMsg(strings.TrimSpace(question))), chatListAskStems...)
}
