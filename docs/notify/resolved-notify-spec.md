# ÇÖZÜLDÜ bildirimi — spec (v0.10.2578)

Operatör kararı 2026-12-05: ÇÖZÜLDÜ YALNIZ açılış bildirimi gerçekten gitmiş Problem'e; kanal destekliyorsa açılışın
konuşmasına yanıt, desteklemiyorsa açılışa atıf yapan normal mesaj; P3'e asla. Önce spec.

## 1. Bugünkü akışlar

| Akış | Nerede | Not |
|---|---|---|
| Açılış | dedektör `UpsertProblem` → `go notifier.SendProblemAlert(p)` (~30 çağıran) | huni: öncelik (`withPriority`) → SSE → bakım → ack → sustur → "problem değil" → açılış bekletmesi → gölge → enforce → konu (`prepareAlertView`) → ekip maili (yalnız open) → kanallar |
| Güncelleme / yükselme | aynı kimlik, ciddiyet ya da öncelik arttı → aynı çağrı | konu açıkken etiket `GÜNCELLEME` |
| Kapanış | `chstore.MarkResolved` + `UpsertProblem` (~37 yer: dedektörler, bayat süpürme, toplu "çözüldü") | **hiçbiri bildirimciyi çağırmıyor** |
| Emekli olay (incident) | `incident_alert.go` | bugün ÇÖZÜLDÜ giden tek yol |
| Gönderim kaydı | `notification_log` (kanal başına satır; `related_kind='problem'`, `related_id` = problem kimliği, `ok`, konu "AÇILDI · [P2] …") | politika / gölge satırları `channel_kind='policy'`, gönderim sayılmaz |
| Konu (thread) | `lifecycle.go` `nextLifecycle`, kayıt `saved_views page='notify-thread'`, anahtar = imza (kural + özne) | çözülme → ÇÖZÜLDÜ; konu ≤ 24 sa önce çözülmüş → YENİDEN BAŞLADI; daha eski → AÇILDI (yeni konu); açık konu → GÜNCELLEME |

Kanal başına konu: **e-posta** gerçek konuşma (sabit Konu + `Message-ID` / `In-Reply-To` / `References` kökü) —
ÇÖZÜLDÜ açılışın konuşmasına düşer. **Slack / Mattermost / Teams** gelen webhook: konu yok, normal mesaj.
**Zoom Chat**: API konuya yanıtı destekliyor (`reply_main_message_id`) ama açılış mesajının kimliği yalnız CoSRE
takip künyesi için saklanıyor; genel saklama yok → bu dilimde normal mesaj. **Webhook / WhatsApp**: normal mesaj.
Mevcut ÇÖZÜLDÜ şablonu (yeşil şerit, "ÇÖZÜLDÜ · [Pn]" + açılışın manşeti + "Ne zamandan beri") açılışa zaten atıf yapar.

Sonuç: kapanış hiç bildirilmediği için konu kaydı açık kalır; aynı imzanın sonraki her açılışı — haftalar sonra bile —
`GÜNCELLEME` etiketi alır.

## 2. Kanca noktası

Dedektörlere 37 ayrı çağrı EKLENMEZ. Tek kanca: lider kilitli döngü `notify/resolved_notify.go`
(`coremetry:lock:notify-resolved`, dakikada bir), `problems FINAL` içinde `[şimdi − flap − 30 dk, şimdi − flap)`
aralığında kapanmış satırları okur. Böylece her kapanış yolu (dedektör, bayat süpürme, insan) aynı kurala girer ve flap
beklemesi kendiliğinden uygulanır. Okumalar: kapananlar (LIMIT 2000), işaretler, gönderim özeti (`related_id IN`),
aynı kuralların açık / yeni satırları — hepsi zaman sınırlı + LIMIT + `max_execution_time 10`.

## 3. Kural (SAF `chstore.ResolvedNotifyVerdict`, tablo testli)

Karar anı = kapanış + N dk.

1. kapanmamış / kapanış anı yok / notify-only (incident, exception) → uygulanmaz
2. karar anı gelmedi → bekle
3. Problem için başarılı gönderim yok (`ok=1`, policy/none/ignore hariç) → `not_opened` (işaret yazılmaz, hacim)
4. gönderilen EN YÜKSEK öncelik (konu etiketi `[Pn]`; etiketsizse açılış anı öncelik merdiveni) P3 → `p3`
   (P3 açılıp P1'e yükselmiş ve bildirilmiş Problem ÇÖZÜLDÜ alır)
5. aynı imza kapanış ile karar anı arasında yeniden açıldı → `flap`
6. aynı imzanın başka bir Problem'i karar anında açık → `sibling_open` (konuyu kapatmak yanıltır)
7. aksi → gönder

**Önerilen N = 15 dk** (`notify_policy.resolvedNotifyFlapMin`, 0–120). Gerekçe: kapanış beklemeleri (gecikme kuralı
3 tik + 15 dk, anomali bölüm aralığı 22,5 dk) bu boyda; replay'in "30 dk içinde yeniden açılma" sayacı ile aynı
büyüklükte; ÇÖZÜLDÜ'nün 15 dk gecikmesi operasyonel olarak zararsız. Replay `skips.flap` sayısı N'yi ayarlamak için.

## 4. Kip — `notify_policy.resolvedNotify` = off | shadow | enforce (varsayılan **shadow**)

- **off:** döngü okuma yapmaz.
- **shadow:** HİÇBİR ŞEY gönderilmez, konu kaydı değişmez. Karar `notification_log`'a işaret olarak
  (`channel_kind='policy'`, `resolved_notify:would_send | skip_p3 | skip_flap | skip_sibling`) + log satırı.
  `GET /api/admin/notify-policy/replay` → `resolved` bölümü okuma anında: `resolved`, `wouldSend`, `skips`,
  `byPriority`, `byFamily`, `relabelReopened` / `relabelOpened`, `items` (≤ 200). Canlı işaret sayıları mevcut
  `shadow` haritasında.
- **enforce:** ÇÖZÜLDÜ mevcut huniden gider (`SendProblemAlert`, status=resolved): bakım, sustur, "problem değil",
  `mode=enforce`'ta `resolve:not_opened`, konu, kanallar aynen; sonra `resolved_notify:sent`. Tekrar önleme: süreç
  defteri + kalıcı işaret; gönderim işaretten önce (çökme → nadir yinelenen ÇÖZÜLDÜ, kayıp yok).
- Sabitleyen test: `TestResolvedNotifyDefaultSendsUnchanged` (varsayılanda gönderim yok; `notify.go` hunisi bu
  özelliği bilmez).

## 4a. Ekip maili (operatör kararı 2027-01-01: "Çözüldü mailleri ekiplere de gitsin")

Yalnız `enforce` kipinde, aynı döngüden ve aynı huniden (`notify/team_close.go`, kural `chstore.TeamMailClosingOf`).

- **Kim alır:** açılış maili başarıyla giden adresler (`notification_log.target`); o günkü ekip kaydı değil. Flap ve açık
  kardeş kuralı aynen geçerli. Öncelik (P3) ve kanalların açılışı alıp almadığı ekibi elemez.
- **O anki ayar:** ekip mailinin açma/kapama ve tür süzgeci uygulanır; en düşük önem uygulanmaz.
- **30 dk içinde yeniden açılan Problem aynı arızadır:** ilk mailin ÇÖZÜLDÜ'sü henüz gitmediyse son kapanışta bir kez gider;
  gittiyse, bekletilip düşen açılış için ikinci mail gitmez.
- **Kayıt:** `channel_name='team-routing-resolved'`. Açılışın adı (`team-routing`) kullanılmaz: sonraki açılış "gönderilmiş"
  sayılırdı.
- **Hata:** ekip maili düşerse 10 dk arayla yalnız ekibe, yalnız alamayan adrese yeniden denenir (kapanış anı + flap + 30 dk'ya
  kadar). Kanallara ikinci kez gitmez.
- Incident ve exception grupları ekibe ÇÖZÜLDÜ maili göndermez.

## 5. "GÜNCELLEME" etiketi

enforce'ta ÇÖZÜLDÜ gidince konu R4 kuralıyla "çözüldü" olur; aynı imzanın sonraki açılışı ≤ 24 sa ise
**YENİDEN BAŞLADI** (aynı konuşma), daha geç ise **AÇILDI** (yeni konuşma) alır. Yeni metin yok — R4'te onaylı
etiketler. Replay `relabelReopened` / `relabelOpened` bugün GÜNCELLEME alan kaç açılışın değişeceğini sayar.
ÇÖZÜLDÜ gitmeyen kapanışta (P3, flap, kardeş açık, açılışı gitmemiş) konu açık kalır → sonraki açılış bugünkü gibi
GÜNCELLEME (bkz. soru 2).

## 6. Açık sorular (operatör kararı — kodda YOK)

1. **Etiket değişimi onayı:** enforce açılınca ÇÖZÜLDÜ'den sonraki açılış "GÜNCELLEME" yerine "YENİDEN BAŞLADI"
   (≤ 24 sa) / "AÇILDI" (yeni konuşma) gösterecek. Bu mevcut R4 davranışı; enforce'a geçiş bu değişimi de onaylamak
   demek. Onay?
2. **Sessiz konu kapatma:** ÇÖZÜLDÜ gitmeyen kapanışta konu açık kalıyor; P3 olarak açılan imza aylar sonra P1
   açılınca "GÜNCELLEME" der. Öneri: mesaj göndermeden konuyu "çözüldü" işaretle (sonraki açılış AÇILDI /
   YENİDEN BAŞLADI). Canlı etiketi değiştirdiği için gönderilmedi.
3. **Atıf satırı (konusuz kanallar):** Slack / Teams / Mattermost / Zoom / WhatsApp'ta ÇÖZÜLDÜ mesajı manşet + "Ne
   zamandan beri" ile açılışa dolaylı atıf yapıyor. Açık atıf istenirse önerilen ek satır:
   `Açılış bildirimi: <gg.aa ss:dd> · süre <trDuration>` — yeni metin, gönderilmedi.
4. **Zoom Chat konuya yanıt:** açılış mesaj kimliğini Problem başına saklayıp ÇÖZÜLDÜ'yü `reply_main_message_id` ile
   göndermek ayrı dilim (yeni kayıt). İstenir mi?
5. **İnsan kapanışı:** toplu / elle "çözüldü" de ÇÖZÜLDÜ gönderir (kural kapanış kaynağına bakmıyor). İnsan
   kapanışında gönderilmesin mi?
6. **Kanal kümesi:** ÇÖZÜLDÜ, açılışın gittiği kanallara değil kapanış anında eşleşen kanallara gider (öncelik /
   küme süzgeci aynı). Çoğunlukla aynı; fark kabul mü?

## 7. Doğrulanmayan

Gerçek ClickHouse (FINAL + `resolved_at` aralığı maliyeti prod `problems` boyunda), çok pod lider değişimi, gerçek
kanal teslimi. enforce'a geçmeden önce replay `resolved` bölümü ve canlı `resolved_notify:*` işaretleri ≥ 7 gün
gözlenmeli.
