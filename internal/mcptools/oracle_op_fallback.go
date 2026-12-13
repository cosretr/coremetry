package mcptools

// oracle_op_fallback.go — haftalık AI dışa aktarımı 2026-12-13 (prod
// v0.10.2621): büyük harfli + alt çizgili Oracle OPERASYON adıyla sorulan
// sorular çıkmaza giriyordu. Kullanıcı "…_SELECT_REST servisinde alınan
// hatalar" yazdı; model resolve_entity'yi üç kez çağırdı, üçü de "Katalogda
// yakın ad yok — operatörden tam adı iste" döndü ve tur "bulamadım" ile bitti.
// Başka bir turda aynı ailenin adı resolve_business_code'a gitti, o da boş
// döndü; oysa ad Oracle hata satırlarında vardı.
//
// Kök neden: Oracle operasyon adı span'lerde ve servis kataloğunda YOK; onu
// yalnız resolve_oracle_operation çözer. Modelin ad görünce ilk gittiği iki
// araç (resolve_entity — tarifi "operasyon adları için resolve_business_code"
// der — ve resolve_business_code) bu çözümleyiciye hiç sormuyor, boş sonuçla
// birlikte çıkmaz bir ipucu veriyordu.
//
// Çözüm araçların KENDİSİNDE, deterministik (operation_search.go ile aynı
// yaklaşım): metin Oracle operasyon adı ŞEKLİNDEYSE ve aracın kendi araması
// kesin sonuç vermediyse aynı çözümleyiciye bir kez sorulur; cevap
// `oracle_operation` alanına girer (resolve_oracle_operation gövdesiyle aynı)
// ve ipucu ona göre yazılır. Şekil tutmuyorsa, Oracle kaynağı kapalıysa ya da
// çözümleyici hata verdiyse gövde bayt bayt eski hâlinde kalır.

import (
	"context"
	"strings"
)

// oracleOpFallbackKey — araç gövdesindeki alan adı.
const oracleOpFallbackKey = "oracle_operation"

// oracleOpFallbackHint — SAF: çözüme göre ipucu.
func oracleOpFallbackHint(r OracleOpResolution) string {
	switch {
	case len(r.Matches) > 0:
		return "Bu ad servis ya da span adı değil, Oracle OPERASYON adı: oracle_operation.codes fonksiyon kod(lar)ıyla devam et (yol oracle_operation.hint'te); kullanıcıya ad sorma."
	case len(r.NearNames) > 0:
		return "Ad Oracle operasyon adı biçiminde ama tam eşleşme yok: oracle_operation.near_names'i \"bunu mu demek istediniz\" diye sun; onlarla kendiliğinden arama YAPMA."
	default:
		return "Ad Oracle operasyon adı biçiminde; burada da son 7 günün Oracle hata satırlarında da yok — bunu söyle, aynı adı başka çözümleyicide yeniden arama, ad UYDURMA."
	}
}

// applyOracleOpFallback — aracın gövdesine (res) Oracle çözümünü işler.
// `empty`: aracın kendi araması hiç aday bulamadı mı. Aday varken (birden çok
// zayıf aday) Oracle tarafı da boşsa gövdeye dokunulmaz: mevcut "hangisi?"
// ipucu doğru olandır. İşlediyse true.
func applyOracleOpFallback(ctx context.Context, src OracleOpSource, res map[string]any, text string, empty bool) bool {
	name := strings.TrimSpace(text)
	if src == nil || !LooksLikeOracleOperation(name) || len(name) > oracleOpNameMax || !src.Enabled() {
		return false
	}
	r, err := src.ResolveOracleOperation(ctx, name)
	if err != nil {
		return false
	}
	if !empty && len(r.Matches) == 0 && len(r.NearNames) == 0 {
		return false
	}
	res[oracleOpFallbackKey] = renderToolsetFields(ctx, oracleOperationResult(name, r), "hint")
	res["hint"] = oracleOpFallbackHint(r)
	return true
}
