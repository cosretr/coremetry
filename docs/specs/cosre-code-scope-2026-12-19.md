# CoSRE kod kapsamı: referans depolar + derin okuma (2026-12-19)

Operatör onayı 2026-12-19 ("both"). Kod: `internal/api/chat_code_scope_ext.go`,
`internal/devops/referenced_repos.go`.

## What

Açık kod turunda (composer "Kod" hapı ya da kod teklifinin kabulü) iki
genişleme, YALNIZ kullanıcı o turda açıkça isterse:

1. **Referans depo** — servisin derleme dosyasının işaret ettiği ortak /
   bağımlı kütüphane deposu (ya da soruda adıyla anılan depo) aranır ve okunur.
2. **Derin okuma** — turun kod bütçesi yükselir (varsayılan 6 → 15 dosya,
   10 000 → 30 000 karakter).

İstek yoksa katalog, prompt, kapsam, döngü bütçesi ve audit satırı bayt bayt
eskisidir (`codeExt` nil).

## Tetikler (SAF, tablo-testli: `TestCodeScopeExtTriggers`)

Metin küçük harfe ve ASCII'ye katlanır (ı→i, ş→s …). Olumsuz istek ikisini
de kapatır: `bak|oku|incele|göster|aç` + `-ma/-me` (+ `yın`, `yalım`, `dan`,
`na` …: bakma, bakmayalım, bakmadan, bakmana), `gerek yok`, `gerekmez`,
`istemiyorum`, `demedim`; EN `don't`, `do not`, `no need`, `without`.
Eylemler AÇIK biçim listesidir (kök + sayılı ek, tam sözcük): `bak, bakın,
bakar, bakabilir…, bakalım, bakıp, baksana`; `oku, okur, okuyabilir…`;
`incele, inceler, inceleyebilir…`; `göster…`; `aç…`; EN `look, check, read,
inspect, open, review, examine, dig`. Gevşek kök yok: "bakiye", "okul",
"acil", "access", "actually", "digital" eylem değildir (testte).

- **Referans** = ifade + eylem:
  `ortak|paylaşılan|shared|common` + `kütüphane|library|modül|module|repo|depo`;
  `referans (verilen)? repo|depo|kütüphane|modül`; `bağımlı repo|depo|…`;
  `bağımlılık repo|depo|kod`; `çağrıyı (yapan)? modül|kütüphane … kod…`;
  `referenced|dependency|dependent|upstream repo|library|module`.
- **Adıyla depo** = eylem + `<ad> repo/depo/repository/kütüphane/library…`
  ("bank-common reposuna da bak"); genel sözcükler (ortak, shared, bu,
  servisin …) ad sayılmaz. Ad yalnız ADAYDIR: referans kipi ancak ad
  katalogda bulunur ve öznenin kendi deposu / servisi değilse açılır
  ("payment-service reposuna bak" katalogda yoksa, "ledger-service reposuna
  bak" öznenin kendisiyse hiçbir şey açılmaz).
- **Derin** = `derin*|detaylı*|ayrıntılı*|kapsamlı* (bir)? incele|bak|oku|analiz`;
  `tüm|bütün ilgili dosya* oku|incele|bak`; `deep|deeper|thorough|in-depth|detailed look|dive|review|analysis|read`;
  `look|dig|review|read deeper|thoroughly|in depth`; `read all relevant files`.
  EN ifadeleri (read all relevant files hariç) ancak soru koda değinirse
  (code, source, file, repo, class, method) sayılır: "detailed analysis",
  "deep dive into the latency" derin kod turu değildir.
- **Negatif örnekler** (testte): "kütüphane sürümü ne", "daha derin bir sorun
  var mı", "ortak kütüphane hangi sürümde", "ortak kütüphaneye bakma …",
  "detaylı bilgi ver", "bank-common reposu nerede", "kodu incele".

## Referans depo çözümü (bulanık eşleşme yok)

1. Koordinat → aday ad (`devops.RefRepoName`): Maven/Gradle `group:artifact` →
   artifact; Go modül yolu → son parça (`/vN` atlanır); npm `@scope/ad` → ad.
2. Koordinatlar `repo_overview`'un sunucuda ayrıştırdığı derleme dosyalarından
   (pom.xml, build.gradle, package.json, go.mod; en çok 3 dosya).
3. Aday, koleksiyonun depo listesinde (10 dk cache) AYNI adla aranır; yalnız
   harf büyüklüğü farkı tolere edilir (Azure DevOps depo adları harf
   duyarsız). Ayraç soyma / önek / benzerlik YOK.
4. Proje: temel deponun projesi; bilinmiyorsa koleksiyonda tek projede olmalı.
   Depo listesi tavanda kesikse step söyler. Temel deponun kendisi düşer; depo başına en çok 5, turda en çok 8 referans.
5. İki yol: model `repo_overview(servis)` çağırınca zarfa `referenced_repos`
   girer; model doğrudan depo adıyla `read_source_code` çağırırsa kapsam
   kapısı kapsamdaki servislerin (öznenin servisi önce, en çok 3) özetini
   tembel okur ve aynı kuralı uygular; özet hata / hız sınırıyla dönerse bir
   yeniden deneme hakkı kalır, yalnız başarılı özet "tamam" sayılır. Ayarlar'da elle eşleme haritası YOK (bu turda gerekmedi).

## Bütçe (derin tur)

`effectiveLookupLimit` × 2.5 (yukarı yuvarlama, tavan 30) dosya,
`effectiveCodeBudgetRunes` × 3 (tavan 60 000) karakter. Defter
`read_source_code`'u sarar: farklı repo/yol sayısı ve modele giden kod
karakteri. Toplam ASLA tavanı aşmaz: her çağrının kod tavanı kalan karakterdir
(`mcptools.WithSourceCodeRuneCap`, pencere merkez satır korunarak daraltılır).
Dosya tavanında yalnız okunmuş dosya (taban adı) yeniden okunur; yeni dosya
okuyucu çağrılmadan reddedilir ("bu çağrı okunmadı"); taban adı eşleşip farklı
yol çözülürse pencere modele verilmez. Döngünün çağrı
tavanı `max(taban, min(dosya+3, 24))`, tur tavanı `max(taban, min(taban+2, 8))`.
Referans-yalnız turda bütçe uygulanmaz (bugünkü gibi).

## Korumalar

- Kapılar aynen: oturum kullanıcısı, DevOps, devops-code toolset, localOnly
  profil (kod turu kararı değişmedi).
- Hız sınırı aynen: her özet / okuma kullanıcının `source-read` kovasından.
- Görünürlük: tur başında "Kod kapsamı: referans … açık" / "Kod bütçesi: derin
  … N dosya / R karakter" step'leri; her açılan depo "Referans depo açıldı:
  bank-common ← ledger-service (com.bank:bank-common) · proje demo"; her okunan
  dosya "Kod okundu: repo/yol:a-b · referans depo · derin bütçe x/y". Okuma
  çipinde `scope_basis`, özet çipinde "referans depolar: …".
- Audit: `copilot.code_turn` ayrıntısına `codeScopeExt {refRepos, deep, named,
  files, runes}`; tur sonunda ayrı `copilot.code_scope_ext` satırı (açılan
  referans depolar, okunan repo/yol listesi, okuma / karakter / ret sayısı —
  araç audit kancasından bağımsız); araç çağrıları bugünkü gibi `mcp.tool.call`.
- Kapsam TEK tur: step etiketleri "yalnız bu tur" der.
- İstenmeyen turda kapsam dışı depo `read_source_code` / `repo_overview` ile
  okunamaz (`TestCodeScopeRefEnforcement`); genişleme turlar arası taşınmaz.

## NOT done

- Panel trace / exception takibi (yalnız bağımsız kod turu).
- Ayarlar'da koordinat → depo eşleme haritası.
- Kod hapı kapalıyken tetik kod okumayı kendiliğinden açmaz (teklif akışı aynen).
- `search_code` bugün de servis adını kapsam denetimi olmadan konvansiyonla
  depoya çevirir (v0.10.1208'den beri; isabet dönerse servis kapsama girer).
  Bu spec onu değiştirmez — ayrı karar gerekir.

## Test planı

- `internal/api/chat_code_scope_ext_test.go`: tetik tablosu (pozitif +
  negatif), `deepCodeLimits`, nil = değişmez (bütçe, prompt, audit, sarmalayıcı),
  derin defter (dosya ve karakter tavanı, DevOps çağrılmaz), referans-yalnız
  turda listeleme, kapsam zorlaması + depo çözümü, prompt eki.
- `internal/devops/referenced_repos_test.go`: koordinat → ad, eşleşme (proje,
  belirsizlik, temel depo, harf farkı, ayraç farkı reddi).
- `internal/mcptools/code_scope_ext_test.go`: `scope_basis` ve
  `referenced_repos` görünürlüğü; alan yoksa zarf eski.
- Yerel sahte DevOps: `bank-common` deposu + ledger-service pom bağımlılığı.

## Risk

Orta — tembel özet okuması kapsam dışı ada ilk dokunuşta en çok 3 özet
(ağaç + 3 dosya) çeker; hız kovası sınırlar.
