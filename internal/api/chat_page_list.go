package api

// chat_page_list.go — açık LİSTE sayfası (v2 sohbet). Süzgeçsiz liste
// sayfasında sayfa bağlamı boş sayılıp yazılmıyordu: Problemler sayfasında
// "hangisine önce bakayım?" sorusuna model "hangi servis ya da takım?" dedi.

import (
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
	return "AÇIK LİSTE: ekranda " + what + " var. \"Hangisi\", \"hangisine\", \"bunlar\", \"bu liste\" bunları kasteder: servis ya da takım sormadan kapsamsız oku.\n\n"
}
