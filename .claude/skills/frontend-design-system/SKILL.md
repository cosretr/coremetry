---
name: frontend-design-system
description: 'Coremetry UI contract + house rules (ex /frontend-conventions): primitives, buttons, tables, pickers, URL state, tokens, polling, uPlot. WHEN: adding/restructuring anything in frontend/src/. WHEN NOT: backend, pure copy, slow page (/perf-triage).'
---

# /frontend-design-system — önce ara, sonra yaz

Ölçüm tabanı: **679 non-test `.tsx`** (v0.10.2400; skill yazılırken 288). Aşağıdaki
sayılar bu skill yazılırken ölçüldü ve doğrulandı; bileşen adları + dosya yolları gerçek.

**Tek cümlelik teşhis:** atom disiplini iyi (`Button.variant` 451/451 sitede
yazılı, 89 tabloda `storageKey` 0 çakışma), ama **atomların bir kısmı
barrel'da yok** ve kopyaların çoğu bu yüzden doğdu.

## 1. ARAMA ZORUNLULUĞU

> **Adım 0: barrel YETMEZ.** `components/ui/index.ts` `Spinner`, `Empty`,
> `Pager`, `Skeleton*`, `CopyButton`, `PageLoader` **export etmiyor**
> (hepsi `components/` altında). Barrel'a bakıp "yok" demek, bu
> dökümdeki kopyaların yarısının doğum sebebi.

```bash
cd frontend/src

# ADIM 0 — İKİ envantere birden bak
cat components/ui/index.ts
ls components/ui/*.tsx components/*.tsx | grep -v '\.test\.'

# ADIM 1 — isim çakışması (Stat/Field/Chip vakalarının üçünü de yakalar)
grep -rnE "(export )?(function|const) (Stat|Field|Chip|Badge|Empty|Section|Row|Pill|Card|Toggle|Pager|Tooltip)\b" \
  --include="*.tsx" . | grep -v '\.test\.'

# ADIM 2 — JSX kullanımını SAY (generic-farkında: <X<T> ve <X{…} kaçmasın)
python3 - <<'PY'
import os, re
TAG = 'Stat'                                    # ← aradığın bileşen
pat = re.compile(r'<' + TAG + r'(?=[\s/>{<])')
for dp, _, fs in os.walk('.'):
    for f in fs:
        if not f.endswith('.tsx') or '.test.' in f: continue
        p = os.path.join(dp, f); n = len(pat.findall(open(p).read()))
        if n: print(f'{n:4}  {p}')
PY

# ADIM 3 — CSS adı sahipli mi (Chip bu yüzden .btn-chip'e kaçmak zorunda kaldı)
grep -nE "^\.(chip|pill|stat|badge|sec|facet)" styles/globals.css

# ADIM 4 — görsel iş kopyalanmış mı (isim farklı olabilir → İMZA ara)
grep -rn "padding: '8px 10px'" --include="*.tsx" . | head
grep -rn 'className="sec"'     --include="*.tsx" . | head

# ADIM 5 — hangisi kanonik: RAPOR değil, git söyler
git log -S"function Stat" --format="%ad %h" --date=short --reverse -- <dosya> | head -1
```

**Arama sırası:** ① `ui/index.ts` → ② `components/ui/*.tsx` →
③ `components/*.tsx` → ④ Adım 1 çakışma taraması → ⑤ `globals.css`
sınıf sahipliği.

**Bulamazsan:** (1) yaz — **`components/coremetry/` altına** (shadcn üzerine),
sayfanın yanına değil (`Stat`'ın 6'ya çıkma sebebi `features/dependencies/panels/`
altında saklanmasıydı); `ui/` donuk, yeni dosya almaz; (2) **barrel'a ekle**;
(3) CSS adını sahiplen.

## 2. Kanonik envanter

**`ui/` barrel içi (kullan):** `Button` · `Field`/`SelectField`/
`TextareaField` · `Stack`/`Row` · `Card` · `IconButton` · `Chip` ·
`Modal` · `Drawer` · `Badge` · `MenuItem` · `PageControls` ·
`DisclosureButton` · `LinkButton` · `SearchField` · `ActionRow` ·
`ConfirmProvider`/`useConfirm` · `FacetMultiSelect` · `VirtualList` ·
`VirtualTable` · `RouteSkeleton` · `PageShell` · `Popover` (çapaya bağlı
menü/diyalog, odağı içine alır) · **`PickerPopover`** (v0.10.1089 — seçici
açılır listesi: body portalı, kenarda çevrilir, "N sonuç" + durumlar, "Son
kullanılan", `aria-activedescendant`; odak GİRDİDE kalır). Seçici yazarken
`Combobox`'ı kullan — liste ondan gelir; yeni açılır liste YAZMA. Sunucu
araması `components/usePickerSearch.ts` (180 ms debounce, durum, sıra bekçisi).

**Kanonik ama barrel DIŞINDA** (aramayı ıskalatan grup):
`Spinner` (202) · `Empty` (204) · `Pager` (7) · `Skeleton*` ·
`CopyButton` · `PageLoader` — hepsi `components/` altında.

**🟡 `Stat`:** `ui/StatTile.tsx` (barrel'da; `statTileGate` 3 detay yüzeyini
pinliyor) kanonik karo — 3 yerel `Stat` tanımı kaldı
(`features/dependencies/panels/shared.tsx`, `components/DBQueriesPanel.tsx`,
`components/topology/FocusedNeighborhood.tsx`); yeni karo yazmadan önce
StatTile'a bak, farklıysa StatTile'ı genişlet.

**🔴 Atom BOŞLUĞU (kanonik yok):**
~~`Tooltip`~~ → **`ui/Tooltip.tsx` (v0.10.919)**; **IconButton `tooltip=`
prop'u (v0.10.926)** — glif-only düğmede `title=` yerine bu (50 → 7, mandal
`buttonUnityRatchet`). Kalan göç: diğer butonlardaki `title=`. Kullanmadan
önce Tooltip başlığındaki sınırlar: filter/transform/contain/tablo-dışı
content-visibility atası, opaklığı < 1 ata (soluklaştırmayı çocuklara ver:
`.qr-off`, `.gt-off`), `:last-child` kardeş seçicisi (`:last-of-type` kullan),
devre dışı SEBEBİ `title`da kalır · **`ui/ButtonGroup.tsx` (v0.10.919)** eş
eylem kümesi (tek seçim → SegmentedControl, commit → ActionRow) ·
gezinme butonu (`Button` polimorfik değil, 36 sahipsiz site) ·
`Section` (5 tanım).

**☠️ Ölü:** `ListSkeleton` (0 kullanım) · `ServiceMap.tsx` içindeki 5.
`Chip` tanımı · `ChartCard`→`OverviewChart` zinciri (117 satır, 0 JSX
tüketicisi) · 59 öksüz CSS sınıfı (globals.css'in ~%4,9'u) · `mobileHide`
kolon alanı (mekanizma kurulu, 0 tüketici).

## 3. Tutarsızlık raporu

| # | Aile | Kopya | Kullanım | Kanonik |
|---|---|---:|---:|---|
| K1 | **`Stat`** | 3 yerel tanım | — | `ui/StatTile.tsx` — genişlet, yeni atom açma |
| K2 | **`Field`** | **7 tanım** | 203 | **`ui/Field.tsx`** — tek a11y taşıyan sürüm |
| K3 | **İkincil buton** | **4 yazım** | 274 | `<Button variant="secondary">` (gezinme hariç) |
| K4 | **`Badge`** | atom vs elle sınıf | 14 vs **297** | `ui/Badge.tsx` (union eksik — AS-2) |
| K5 | Boş durum / yükleniyor | 29 + 9 elle | — | `Spinner`/`Empty` |
| K6 | Chart lejantı | 3 kopya | — | `chart/StatsLegend.tsx` |
| K7 | Tooltip | 7 DOM impl. | 1299 `title=` | **`ui/Tooltip.tsx`** (v0.10.919; ağaçta `position:fixed`, portal değil) |
| K8 | `Chip`/`Pill` | 5 tanım + 5 CSS pill | 25 | `ui/Chip.tsx` |
| K9 | **Sayfalama** | **1** ✅ | 7 | `components/Pager.tsx` — **şablon budur** |

**K2'nin bedeli somut:** altı `Field` kopyasının hiçbirinde `useId` /
`htmlFor` / `aria-describedby` / `error` yok → **171 form alanı (%84)
etiket-input bağı ve hata bildirimi olmadan** çiziliyor. Ayarlar, Alerts,
Runbook, PanelEditor — operatörün **veri girdiği** her yüzey.

**K3'ün 36 sitesi disiplinsizlik değil, atom boşluğu:** `Button` polimorfik
değil (`as`/`href` yok), `LinkButton` bilinçli olarak gezinmiyor ("looks
like a link, IS a button"). Karar bekliyor (AS-1).

**K9 neden şablon:** `Pager` v0.9.1014'te 6 yüzeyi 1'e indirdi ve **iki
prop'u tip düzeyinde zorunlu** tuttu (`mode`, `count`) — `Button.variant`
hilesinin aynısı. `count: exact|capped|approx|skip` ES'in
`track_total_hits` tavanının yalan söylemesini **tipe** çeviriyor.
K1-K8'in kapatılma yolu birebir budur.

**Kopya OLMAYAN üç aile (dokunma):** tablolar (23 ham `<table>`, **1 gerçek
kaçak**) · Modal/Drawer (4 elle `role="dialog"`, hepsi popover sınır
vakası) · pickerlar.

## 4. Buton karar tablosu

| Durum | Kullan |
|---|---|
| Birincil eylem | `<Button variant="primary">` |
| İkincil eylem | `<Button variant="secondary">` |
| Yıkıcı | `variant="danger"` / `ghost-danger` |
| Vurgulu ama birincil değil | `variant="accent"` |
| Yalnız ikon | `<IconButton aria-label>` — **`aria-label` zorunlu** |
| Link görünümlü, gezinme YAPMAYAN | `<LinkButton>` |
| **Gerçek gezinme** | `<Link>` — **atom yok**, AS-1 |
| Onay isteyen | `useConfirm()` — native `confirm()` testle yasak |

`variant` **zorunlu prop** (451/451 sitede yazılı) — bu aileyi bozma.
**Ham `<button>` / `role="button"` `ui/` dışında YASAK** (v0.10.919, ESLint
`ui/no-raw-element`). v0.10.924'ten beri tavan **0 ham + 0 role**, bastırma
yok; atoma sığmayan 9 yer (v0.10.927'de 17'den indi) gerekçeli satır
istisnası taşır ve istisna sayısının da tavanı var (`buttonUnityRatchet`,
yalnız azalır). Seçim listesi satırı → `OptionRow`; tıklanabilir karo →
`TileButton` ya da `StatTile onClick`; girdi-güdümlü liste seçeneği →
`div role=option` (Combobox deseni).
Ham eleman gerektiren primitif `components/shadcn/` altındadır; yeni bileşik
`components/coremetry/` altına yazılır (`ui/` donuk); tek seçim → `SegmentedControl`,
eş eylemler → `ButtonGroup`, aç/kapa → `DisclosureButton`, sekme →
`TabStrip`. Gerçekten gerekiyorsa satır istisnası gerekçeyle:
`eslint-disable-next-line ui/no-raw-element -- <neden>` — liste seçeneği
(`role=option`), graf düğümü, `<td>`/`<tr>` hedefi, düğme İÇEREN başlık.

## 5. Tablo karar tablosu

| Durum | Mod |
|---|---|
| İstemci verisi, tam liste elde | `useDataTable` — sort + resize |
| Server-paged (Services/Traces/Logs) | resize-only; **client sort YASAK** — bir sayfalık server-ordered küme üzerinde sıralama yanıltır |
| >100 satır | + `contentVisibility:'auto'` |
| Çok büyük liste | `VirtualTable` (`Traces.tsx` emsali) |
| Sabit ≤10 satır, sıralanmayacak | ham `<table>` meşru (gerekçe listesiyle) |
| Düzenlenebilir liste / seçici | ham `<table>` meşru (gerekçe listesiyle) |
| Öznitelik (anahtar/değer) | `KeyValue` atomu — tablo değil |
| Grafik lejantı, sohbet markdown/kanıt tablosu | muaf, kendi kapsamlı sınıfı |

**Tablo standardı (operatör onayı 2026-09-26, mockup "Coremetry Tablo
Standardı"; T1–T12):** satırın 4 hâli (durağan --divider, hover + el imleci
YALNIZ tıklanabilir satırda, tek seçili görünüm, tek soluk opaklık); sessiz
başlık (ok yalnız sıralı sütunda, sıralı etiket --text); sayılar arayüz
fontunda sağa yaslı + tabular-nums, birim başlıkta, eksik değer soluk "—";
tek yazı boyu (hiyerarşi renkle), monospace yalnız kimlik/kodda; tek satır
ritmi `--row-h`; bir satır = bir eylem (gezinen satır gerçek bağlantı,
yeni sekme çalışır); eylemler tek sağ sütunda (en çok bir ikon + ⋯, silme
menüde onaylı); renk yalnız sapan değerde (`.cell-err` / `.cell-warn`,
dolgu yok); tek çerçeve (kart/çekmece içinde çerçevesiz, iç kaydırma
`is-scroll` = yapışkan başlık); hücre tek satır (kimlikte ortadan kırp,
tam değer ipucunda); boş/yükleniyor/hata tablonun İÇİNDE, başlık kalır.
Yoğunluk 3 basamak. Göç dilim dilim; `tableUnityRatchet` sayılar yalnız
azalır.

**Tablo primitifleri (v0.10.939, dilim 2 — sayfalar dilim 3'te benimser):**
ColumnDef `mono` / `tone(row)` / `truncate: 'end'|'middle'|'wrap'` / `kind: 'actions'`;
`dt.cellProps(row, colId, value?)` ya da `<DataTableCell>` (boş değer soluk "—");
`<MiddleEllipsis>` (kimlik; LogTable `truncMid` buna taşınacak); `dt.tableProps`
(satır içi `tableLayout` yerine `.dt`); `getRowHref` + `dt.rowLink(row, colId)`
(gerçek bağlantı, yeni sekme); `<DataTableState kind>` (boş/eşleşme yok/yükleniyor/
hata, tablonun İÇİNDE); `<BulkBar>` (`selection` ile); `coremetry/KeyValue` (öznitelik
panelleri). "Kolonları sıfırla" başlığın ⋯ menüsünde, ayrı düğme yok.

`storageKey` **zorunlu ve benzersiz** — 89 tablo, 0 çakışma. Kolon tanımı
`COLS` dizisi: `id`/`label`/`width`/`sortValue`/`numeric`. Başlık
özelleştirmesi `DataTableHead`'in `renderLabel` hook'u ile; pure core'un
`label: string` sözleşmesi korunur.

## 6. @grafana/ui sınırı

**Fiili sınır: 2 paket, 2 dosya, 3 iş.** Prod kodda `@grafana/*` import
eden dosya sayısı **2** (doğrulandı):

| Dosya | Ne alıyor |
|---|---|
| `components/chart/CorePanel.tsx` | 9 sembol, hepsi chart primitifi (`UPlotChart`, `UPlotConfigBuilder`, enum'lar) |
| `lib/chart/dataFrame.ts` | `getDisplayProcessor`, `createTheme`, `ThresholdsMode`, `FieldType` |

| Grafana'dan | Bizim |
|---|---|
| uPlot config kurulumu + canvas render | Panel iskeleti, lejant, tooltip, overlay, zoom geçmişi, eksen ölçüsü |
| Veri modeli + **birim/eşik/ondalık çözümü** | **TEMA** (`data-theme` + `resolveVar` + `useThemeTick`) |

**K1 — `@grafana/*` yalnız bu iki dosyadan.** Tercih değil, **CI'da kırmızı
olan kapı**: `corePanelContracts.test.ts` tüm `src` ağacını tarar,
`dataFrame.test.ts` köprü tekelini pinler. `@grafana/schema` importu ve
`GraphDrawStyle` adı **yasak** (hayalet bağımlılık, prod build'de patlar).

**K2 — Yeni bir UI parçası için Grafana'ya BAKILMAZ.** `@grafana/ui`'den
tek bir genel UI bileşeni import edilmiyor: `Button`, `Select`, `Table`,
`Tooltip`, `Modal`, `Icon` — hiçbiri. Gerekçe: tema modelleri uyuşmuyor
(DOM-push vs React-context-pull; **provider'sız kullanım sessizce Grafana
dark ile çizer** = v0.9.398 bug sınıfı), emotion ikinci CSS-in-JS
runtime'ı, `Icon` SVG'yi runtime'da fetch ediyor, react-router major
çakışması.

**K3 — Grafana'dan bir şey almak, onu TEK DOSYAYA hapsetmeyi göze
almaktır.** Alınan semboller `@internal -- not a public API`; tazminat tek
tüketim noktası olması: kırılırsa değişecek dosya sayısı **bir**. Yeni bir
Grafana yüzeyi alan, aynı anda tekel kapısını da yazar.

**Sınır durumu:** ihtiyaç *birim/format/ondalık* ise → `dataFrame.ts`
köprüsüne ek; elle yazmak yasak (*"bizim yazdığımız her satır, oradaki
davranışın kopyası ve gelecekteki uyumsuzluğudur"*). İhtiyaç
*etkileşim/görsel davranış* ise → bizim saf çekirdek.

**Bundle:** grafana ayrı chunk (387 KB raw / 127 KB gzip, v0.10.2400), **lazy**. Bir
sayfa `@grafana/data`'ya **statik bağlanamaz** — ölçüldü: vendor 35 KB →
1 MB. Yalnız `import type` serbest.

## 7. uPlot

**Tek motor: `CorePanel`.** Yeni grafik = `CorePanelMulti` (lazy giriş
`corePanelEntry.tsx`). `MultiLineChart` bir adaptör — çizim yapmaz.

**Doğrudan uPlot yasağı fiilen tutuyor:** tüm repoda `new uPlot(` **1**
(`lib/chart/engine.ts`, doğrulandı), `<UPlotChart>` JSX **1**
(`CorePanel.tsx`). İskeleti atlayan sıfır kod var. Kalan borç mimari değil
**çokluk**: 2 çizim hattı, eski preset tarafında 6 canlı site.

> ⚠️ `viz/TimeSeriesPanel` hâlâ yaşıyor: `anomalies/MLRecordChart.tsx` (ML
> kaydı: zarf + bölge + sağ eksen) ve tip/yardımcı ithal edenler. Runtime
> kartları (v0.10.2436) ve HeapBaselineCard (v0.10.2443) CorePanelMulti'de.
> v0.10.2443'ten beri CorePanel'de **sağ eksen** (`rightAxis` /
> item `axis:'right'` + item `unit`, `rightAxisLabel`) ve **alt–üst bant**
> (`fillBetween` / item `band:'lo'|'hi'`) VAR. Hâlâ karşılığı OLMAYAN:
> seri başına `width`, `smooth` (spline + spanGaps), `stepped`. Bunlar
> taşınmadan ML grafiğinin sökümü görünüşü değiştirir.
>
> **Sarmalayıcı ratchet:** `components/chart/chartWrapperRatchet.test.ts`
> — adı Chart/Spark/Histogram/Heatmap ile biten dışa açık bileşen +
> motorlar; taban yalnız aşağı. Ölü `ChartCard` + `OverviewChart`
> 2026-11-21'de silindi (hat B artık yalnız `TimeChart`).

**Tema/renk — iki kanal, bilinçli ayrı:**

| Kanal | Kaynak | Tema-canlı |
|---|---|---|
| Semantik rol | `lib/chart/seriesRole.ts` → `var(--err)`/`var(--ok)` | ✅ |
| Veri serisi paleti | `lib/themeRegistry.ts` `SERIES_PALETTE_SETS` → `chartFmt.SERIES_PALETTES` — 8 yuva, FNV-1a hash yuvası | ✅ **tema başına** |
| Renk dışı ipucu | `chartFmt.seriesDash` / `seriesCueDashes` — 9. veri serisinden itibaren desen | — |

> **Karar tersine döndü (2026-11-21, operatör onaylı):** eski "palet
> bilinçli tema-bağımsız" kuralı geçersiz. Gerçekte v0.10.920 + v0.10.1847–
> 1851'den beri palet tema başına (dark/light/contrast/stone; slate→dark,
> redhat→light): her yuva `--bg0..--bg2`'ye ≥3:1 (contrast teması ≥4.5),
> durum renklerine OKLab ≥0.10 — çivi `styles/contrastTokens.test.ts` +
> `lib/seriesPalette.test.ts`. Ölçülen en düşük oran: dark 3.75, light
> 3.13, redhat 3.17, slate 3.42, stone 3.42, contrast 8.40. Ad→yuva ataması
> hash-kararlı kalır (tema değişince yuva aynı, yalnız ton değişir).
> 8 yuva tükenince renk tekrar eder: CorePanel 9–16. veri serisini
> `[8,3]`, 17–24'ü `[2,3]`, 25–32'yi `[8,3,2,3]` deseniyle çizer, lejant
> swatch'ı aynı deseni gösterir (rol serileri ve hayalet `[5,4]` sayılmaz).
> Paleti OKLCH'den üretmek ayrı bir iş: bugünkü el ayarlı hex'ler zaten
> doğrulanmış; üretim renkleri değiştirir.

`data-theme` flip'inde yeniden çözüm: `lib/useThemeTick.ts` — modül
düzeyinde **tek** `MutationObserver` + `useSyncExternalStore`; 4 tüketici,
hepsi uPlot. Canvas CSS değişkeni okuyamadığı için `resolveVar` şart;
fallback hex meşru (`|| '#hex'`).

**Rol etiketten TAHMİN EDİLMEZ** — `seriesRole.ts` tek karar noktası.

**Eksen:** birim `@grafana/data` display processor'ından;
`formatValue(v, decimals)` ikinci parametreyi **geçirmeli** (yutulunca
"0 req/s" oluyor, v0.9.799). UCUM→Grafana eşlemesi
`lib/chart/metricUnit.ts`. **Bilinmeyen birim → `undefined` → ham sayı ve
bunu SÖYLE** — *"sessizce 'ms' varsaymak yanlış sayıya güven üretir."*
Y oluğu genişliği kendi processor'ımızla ölçülür (Grafana sabit 'Inter'
ile ölçüyor, bizde Inter yok → kırpma).

**Tooltip:** saf çekirdekler paylaşılıyor (`tooltipModel.ts`,
`placeTooltip`, `tooltipPin.ts`) — bu iyi. HTML üretimi paylaşılmıyor:
`.ov-tt` şablonu 3 kez byte-benzer yazılmış. **Yeni tooltip yazma**,
çekirdeği kullan. Grafik DIŞI (buton/eleman ipucu) için tek atom
`ui/Tooltip.tsx` (v0.10.919) + saf yerleşim `lib/tipPlacement.ts`.
Buton ailesinin tüm varyant × boyut × durumu geliştirmede `/design`
sayfasında (yalnız `vite dev`; üretimde yok). Ham `<button>` /
`role="button"` ui/ dışında ESLint `ui/no-raw-element` ile yasak.

## 8. Token disiplini

**Envanter:** token değerleri `styles/globals.css`'te, shadcn/Tailwind adları `styles/tokens.css`'te;
temalar `lib/themeRegistry.ts`'te (dark varsayılan). Merdivenler: `--sp-1..8` (2-24px),
`--fs-3xs..xl` (9-18px), `--radius-xs..lg`, `--z-*` 18 katman.

**Inline style — ölçüm: 5010 blok / 250 dosya (%86,8 kirli).**

| Sınıf | Hüküm |
|---|---|
| Blokta **en az bir** hesaplanmış değer (`width: pct+'%'`, ternary, `${}`) | ✅ meşru |
| Spread (`...x`) · canvas'a verilecek çözümlenmiş string | ✅ |
| Blok **tamamen statik** | 🔴 **yasak** — sınıfa taşı |
| Yalnız layout (`display:flex`, `overflow:auto`) | ⚪ gri; tekrar ediyorsa sınıf |

Blokların **%91,6'sı %100 statik** — satır içi olmak için hiçbir
çalışma-zamanı gerekçesi yok. Dönüşüm sabit: `fontSize: 11` → `--fs-xs`,
`gap: 8` → `--sp-4`, `borderRadius: 6` → `--radius-sm`. `ui/` dışında
**4.480 ham geometri sayısı** var, **4.044'ü tam olarak bir rung'a eşit**.

**Hardcode renk:** `.tsx`'te yeni hex/rgba **yasak**. Tek istisna canvas
`getPropertyValue` fallback'i — ve **fallback token'ın GERÇEK değeriyle
eşleşmeli** (`var(--warn, #facc15)` reddedilir; yedek, :root'taki gerçek
`--warn` değeri olmalı — `styles/contrastTokens.test.ts` heatmapRamp ve
TraceMinimap yedeklerini :root'a karşı çiviliyor). Motor marka rengi ise
dosya-içi gerekçe yorumu şart.

**Butonlar "Öneri B" (v0.10.1888, operatör seçimi):** `shadcn/button` `outline`/`secondary` mavi TONLU (`--accent-bg` + `--accent2`), birincil dolu, seçim (`aria-pressed`, toggle açık, SegmentedControl) DOLU birincil. **Ekranda bunun üstüne yeni tasarım dili gelir (2026-12-29, tek görünüm): `styles/sadeControls.css` ikincil düğmeyi çerçeveli nötr, seçimi nötr dolgu, ana eylemi `--pri` yapar; yeni iş buna göre tasarlanır.** Seçimi elle `--accent-bg` tonuyla çizme — ton artık boşta görünüm.

**Renk rolleri (v0.10.920, sade palet):** `--accent` = DOLGU (birincil
buton, seçim rayı; üstünde `--on-accent`), `--accent2` = bağlantı/vurgu
METNİ, `--accent-hover` = dolgunun hover'ı, `--focus` = odak halkası ve
odaklı input kenarı, `--*-bg` = rozet/banner zemini (elle `color-mix`
yazma), `--err-solid` = beyaz yazılı dolu kırmızı (sayaç, tehlike butonu,
fatal hapı), `--text-faint` = yalnız devre dışı metin. Metinde
`var(--accent)` ve dolgu+beyaz yazıda `var(--accent2|--err|--ok)` kullanma.
Renk yalnız sapma, seçim, odak, bağlantı ve veri için; sağlıklı durum nötr.
🔴 **Aktif drift:** `#0d1117` 6 yerde — v0.9.167'de terk edilen eski dark
zemin; flame graph'lerde kontur+metin rengi olarak basılıyor, yani
light/redhat temada yazı neredeyse siyah.

**Tek kullanımlık CSS:** tek-dosya kullanımı **normal** (bileşen-yerel BEM
önekleri: `cb-*`, `ch-*`, `dash-*`). İhlal olan **öksüz** sınıf: 79 tane,
~59'u gerçek ölü kod. **Kural: bir bileşen silinirken CSS ailesi de
silinir** — 59 ölü sınıfın tamamı bu adımın atlanmasından.

**Kapılar ve kör noktaları:** `styles/` altında 15 test / 159 assertion.
Ama `colorLeaks` yalnız **15 dosyalık donmuş liste** tarıyor (bugün 53
dosya renk literali taşıyor, 52'si kapısız) · `geometryTokens` yalnız
`components/ui/*` (kirli 250 dosyanın 8'i) · `undefinedCssRefs` yalnız
TSX→CSS yönü (ölü sınıf görünmez) · **inline style'ın kendisi HİÇBİR
kapıda yok** — `fontSize:11` tsc/eslint/vitest/`make audit` dörtlüsünden
sessizce geçiyor.
Muafiyet anahtarı **gerekçe**, satır numarası değil (satıra bağlı muafiyet
import eklenince kayar, v0.9.887).

## 9. Review çıtası — reddedilecek 10 madde

1. **Yeni ham `<button>` / `role="button"`** (ESLint `ui/no-raw-element`; istisna yalnız `-- gerekçe` ile).
2. **Yeni `Field`/`Stat`/`Chip` tanımı** — kanonik varken 8./7./6. kopya.
3. **`coremetry/` dışına bileşik yazmak** — yeni primitif `components/coremetry/` altına (shadcn üzerine) + barrel'a; `ui/` DONDURULDU (yeni dosya/importçu yok).
4. **`aria-label`'sız `IconButton`**, `htmlFor`/`useId`'siz form alanı.
5. **Tamamen statik inline style bloğu.**
6. **`.tsx`'te yeni hex/rgba** (canvas fallback'i hariç, o da token
   değeriyle eşleşmeli).
7. **`@grafana/*` importu** `CorePanel.tsx`/`dataFrame.ts` dışında.
8. **Sayfanın `@grafana/data`'ya statik bağlanması** (vendor 35 KB → 1 MB).
9. **`useDataTable` atlayan yeni tablo**, `storageKey`'siz tablo, ya da
   server-paged tabloda client sort.
10. **Bileşen silinirken CSS ailesinin bırakılması.**

Bonus ret: native `confirm()` · `chartsV2` kelimesi (yorumda bile) ·
şablonla kurulan `className` (tip kapısı yok, sessiz kırılır).

## 10. Açık sorular

- **AS-1:** Gezinme butonu atomu — `Button`'a `as`/`href` mi, `NavButton`
  mu? 36 sahipsiz site bekliyor.
- **AS-2:** `Badge` union'ında `b-watcher` karşılığı yok; atom bugün 2
  siteyi karşılayamıyor → geçiş tamamlanamaz.
- ~~**AS-3:** `PageShell` barrel'a eklensin mi~~ — **KAPANDI** v0.9.1300 (`ui/index.ts`).
- **AS-4:** İki yarım birim haritası — `metricUnit.ts` (tam) vs
  `routeSeries.ts` (yalnız `s|ms`). Birleştirilsin mi?
- **AS-5:** Kapı genişletmeleri: `colorLeaks` donmuş listesi → tüm ağaç?
  `geometryTokens` → `ui/` dışına? Inline style kapısı kurulsun mu?

## CLAUDE.md'den taşınan kurallar (2026-11-05)

- `table-layout:fixed` + `nowrap` + small width silently clips; use min/max-width + ellipsis + title.
- **Buttons/fields — one design language:** `coremetry/*` + `shadcn/*` first; `ui/` atoms (`Button`, `IconButton`, `Field`, `Badge`, `.badge .b-*`, …) only on unmigrated pages. Raw `<button>/<input>/<select>/<textarea>` outside `shadcn/`/`ai-elements/` is blocked (ESLint `ui/no-raw-element` + `buttonUnityRatchet` / `rawElementRatchet`; existing input/select/textarea counted in `eslint-suppressions.json`, only down).
- **URL = source of truth** for every selection (drawer/focus/filters/tab/range) — write with `replace:true`; sig-guard URL→state imports (v0.8.253); one-way-read is a recurring bug class (256/265/267). New/edited params use `lib/urlSchema` (`urlSpec` + `zParam(schema, default)` + `useUrlParams`; zod/mini; invalid read → default, invalid value never written). Pattern pages: `EntityDetail`, `Pod` (`at`), `Endpoints` (`limit` rungs) — no hand-written `Number(sp.get(…)) || 0`.
- **Themes** are token-level CSS vars only (list in `lib/themeRegistry.ts`); chrome variants via scoped token remap; charts re-resolve on `data-theme`.
- **ES-cost UI:** fetch on expand/open only, no list prefetch, staleTime ≥ server TTL, cache-key params snapped to bounded rungs (v0.8.270).
- **Shapes:** `lib/types.ts` is the single source — never re-declare in components. PascalCase types, camelCase props, `?:` for `omitempty`.
- Range-keyed data refreshes through the ONE global clock (`lib/autoRefresh.ts` + Topbar `RefreshPicker`, default 5 min since v0.10.2264, closed route allowlist): never add `refetchInterval` to a `from/to`-keyed query (re-requests a frozen window); `since`-keyed queries opt in with `meta: LIVE_META`. New polling loops extend `lib/pollingBudget.pin.test.ts` (v0.10.1430).
- Live updates: ONE SSE bus — `/api/events` held by the shell's `useEventStream` (leader tab + BroadcastChannel); new event kind → `lib/queries/eventInvalidations.ts`. Components never open their own `EventSource` (HTTP/1.1 ~6-connection budget). Event-less data polls ≥10s.
  - **Allowed exception (2026-11-21, operator-approved): Logs live tail.** `pages/Logs.tsx` opens its own `EventSource('/api/logs/stream?…')` **only while tail is on** (`live && !scopeGate`; closed on tail-off, filter change and unmount). Reason: the tail is a per-filter, high-rate row stream, not an invalidation event — routing it through `/api/events` would push every operator's log rows to every tab. It costs one extra connection only for the duration of an explicit operator action. No other component may copy this; a new stream needs its own approval.

## Ev kuralları (eski /frontend-conventions)

> 2026-11-05: `/frontend-conventions` bu skill'e katıldı. Kod yorumlarındaki
> `frontend-conventions §N` atıfları aşağıdaki numaralı bölümlere karşılık gelir.

The operator-facing bar is Datadog/Dynatrace/Honeycomb for
BEHAVIOUR; the VISUAL language may lean Red Hat/PatternFly (see
§5). These are the concrete rules this codebase enforces — each
one exists because its violation shipped a bug or an incident.

### 1. One design language

- Buttons: `coremetry/*` + `shadcn/*` first; `ui/` atoms (`<Button variant size>`,
  `IconButton`, `SegmentedControl`, `ButtonGroup`, `DisclosureButton`,
  `OptionRow`, `TileButton`) only on unmigrated pages. Raw
  `<button>` / `role="button"` outside `ui/`, `shadcn/` and `ai-elements/` is blocked
  (`buttonUnityRatchet.test.ts` holds both at 0; ESLint
  `ui/no-raw-element`) — the 2px6px vs 3px7px drift class is what
  forced the atom (v0.7.54). Decision table: /frontend-design-system §4.
- Labelled inputs: `components/ui/Field.tsx`; badges `.badge
  .b-ok/.b-err/.b-warn/.b-info/.b-gray` or the typed `<Badge tone>`
  wrapper; cards/rows from `components/ui`.
- Tab strips: the `<TabStrip>` atom (`components/ui/TabStrip.tsx`); it
  owns the `.tab-strip` anatomy and `role="tablist"` — don't hand-write
  the class (the operator's eye expects one tab anatomy).
- Icons: lucide-react (already a dep) or inline SVG; no new icon
  packages.

### 2. Tables

- Record lists adopt `useDataTable`
  (`components/ui/DataTable/DataTable.tsx`, pure core `lib/dataTable.ts`):
  sortable + column-resizable, widths/sort persisted by
  `storageKey`. Template: `SlowQueries.tsx`. Other table kinds (static
  ≤10-row / picker lists with a reason, attributes = `KeyValue`,
  legends exempt) follow the four-kinds row in CLAUDE.md Hard
  constraints.
- Server-paged tables (Services, Traces, Logs) use serverSort /
  resize-only mode — client sort on one page of a server-ordered
  set is misleading (LOG_COLS comment, v0.7.54).
- Rows > 100 → `contentVisibility: 'auto'` +
  `containIntrinsicSize` (hard constraint). Don't virtualize when
  a deep-link needs the target row mounted (anomaly history).
- Header customisation goes through `DataTableHead`'s
  `renderLabel` hook — the pure core's `label: string` stays.
- **Fit contract (v0.10.1068, `lib/dataTable.ts` fitColumnWidths):** a
  record list never scrolls sideways while its priority-1 floors fit.
  Order: declared widths if they fit → unpinned columns shrink to their
  floors (the `flex` column — or, if none, the widest text column — keeps
  its floor and absorbs the rest) → dragged (pinned) widths shrink too
  (revises v0.10.1057: a drag wins only while it fits) → columns hide by
  `priority`, header shows "+N sütun" (re-show persists in the same
  storageKey) → only then horizontal scroll. Floor = `minWidth`, else 60%
  of `width`, flex 160.
- **Every column declaration gets a readable `minWidth` and a `priority`**
  (1 = never hide; higher hides first; ties hide rightmost first): key/text
  and status/prio 1, counts 2, times + owner/assignee 3. One `flex` text
  column per table. Unset priority = 1 for first/flex/actions, else 2.
- Hidden columns: `dt.shownColumns` drives `<col>`/`<th>`/state colSpan;
  pages still render EVERY `<td>` (the primitive hides the cell via CSS on
  full-length rows) — never skip a cell by hand. Flex rows inside a cell
  wrap their text in `.dt-trunc` (ellipsis); list timestamps use
  `tsCompact` with the full stamp in `title`.

### 3. Pickers & catalogues

- Server-debounced pickers ONLY: `ServicePicker`,
  `OperationPicker`, `MetricNamePicker`. Never feed a full
  catalogue into a datalist/Combobox — and never validate a pick
  against a SAMPLED subset (v0.8.265: /service-map picks silently
  no-opped for any service outside the 200-trace sample).
- Small fixed sets (≤ ~10 values: clusters, channel kinds) may use
  a plain `<select>`.

### 4. URL is the source of truth

- Every operator selection that changes what's on screen writes to
  the URL with `setSearchParams(prev => …, { replace: true })`:
  drawers (`?problem=`, `?event=`), focus (`?focus=`), filters
  (`?filters=`, `?cols=`), tabs (`?tab=`), range (`?range=` via
  `useUrlRange`). Copy link / SavedViewsBar must reproduce the
  exact view. The one-way-read bug class (seeded FROM the URL,
  never written BACK) shipped three times — v0.8.256 problems,
  v0.8.265 service-map, v0.8.267 anomalies.
- URL→state import effects must be SIG-GUARDED (hash only the
  params you own, skip when unchanged) or any unrelated URL write
  (a range change) wipes locally-applied state — see Logs.tsx
  `urlSig`/`lastUrlSigRef` (v0.8.253).
- Preserve foreign params: always copy `prev`, never rebuild the
  query string from scratch.

### 5. Theme tokens

- CSS variables are the ONLY colour/geometry source: values in
  `styles/globals.css`, shadcn/Tailwind names in `styles/tokens.css`
  BY REFERENCE (no new colours). Themes are listed in
  `lib/themeRegistry.ts` (dark default); `redhat` (PatternFly light +
  OpenShift-style dark sidebar) is the operator's stated visual direction.
- Theme work stays TOKEN-level. Chrome variants use the scoped
  token remap trick (`[data-theme="redhat"] #sidebar { --bg1: … }`)
  — components never branch on the theme.
- Charts re-resolve CSS vars on `data-theme` mutation
  (`useThemeTick`); never hardcode palette hex in components
  (chart-series tokens exist: --purple/--orange/--teal…).
- Global shadcn migration (DECISIONS 2026-10-30, plan
  `docs/frontend/shadcn-phase1-plan.md`): Tailwind v4 + generated
  `components/shadcn/` + `components/coremetry/` composites;
  `components/ui/` is FROZEN (no new file, no new importer). No
  PatternFly packages, no other UI kit; no external font fetches
  (font-family preferences with system fallbacks only).

### 6. Data fetching, polling, ES cost

- React Query via `lib/queries/*`; keys include EVERY input.
  `timeRangeToNs(range)` only inside `useMemo`/`useEffect`
  (v0.5.184 infinite refetch).
- Polling ≥ 10s (only /api/health at 5s); RQ `refetchInterval`
  pauses on hidden tabs by default — raw `setInterval` needs the
  explicit `document.hidden` guard.
- ES-cost UI discipline (operator constraint, twice-stated): fetch
  on EXPAND/OPEN only — fields-panel accordion (v0.8.255), anomaly
  drawer chart (v0.8.267). Never prefetch across a list, never
  poll an expensive endpoint, `staleTime` ≥ the server cache TTL,
  and any param that rides a server cache key must have BOUNDED
  cardinality (window snapped to rungs, v0.8.270).
- Cursor paging accumulates via keepPreviousData + Load more
  (v0.8.260); reset accumulation on any slice change (v0.7.81).

### 7. States & structure

- Never a blank panel: `<Spinner/>` loading, `<Empty icon title>`
  (with a helpful body) for empty/error; tri-state
  `undefined | null | data` convention throughout.
- Shared data shapes live in `lib/types.ts` ONLY. API methods in
  `lib/api.ts`. Routes in `App.tsx`, sidebar in `Sidebar.tsx`.
- Big pages split into `pages/<page>/` or `features/<domain>/`
  modules (v0.8.269 shape); don't force splits on cohesive
  stateful cores — a 700-line coherent file beats a shattered one.
- Charts: uPlot only (operator rule) — no Chart.js or other chart
  deps.

### Gates

`cd frontend && npx tsc --noEmit && npm run lint && npm run test
-- --run` — 0 type errors, 0 lint ERRORS (warnings reviewed), all
vitest green. New pure logic (filter compilers, URL codecs,
segmenters) ships with a vitest file next to it.
