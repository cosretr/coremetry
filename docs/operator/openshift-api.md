# OpenShift / Kubernetes API erişimi (salt okunur)

Coremetry Kubernetes olaylarını ("imaj çekilemedi", "yer bulunamadı", "prob başarısız") her cluster'ın kendi API sunucusundan okur.
Bunun için cluster başına bir ServiceAccount ve token'ı gerekir. Cluster'a Collector ya da ajan kurulmaz.

Token **yalnız olayları** (`events`) listeleyip izleyebilir; Coremetry bugün cluster'dan başka bir şey okumaz. Secret, ConfigMap, pod ve
Deployment tanımları bu token'la okunamaz, hiçbir şey değiştirilemez. Olay metinleri bütün namespace'lerden gelir ve Coremetry'ye girebilen
herkes pod sayfasında görür: bir uygulama olay metnine gizli bilgi yazıyorsa o da görünür.

Bütün adlar örnektir. Adımları cluster'da yetkili bir kişi, her cluster için bir kez uygular.

## 1. Cluster'da hesabı oluştur

Dosyayı `coremetry-reader.yaml` adıyla kaydedip uygulayın:

```yaml
apiVersion: v1
kind: Namespace
metadata:
  name: coremetry-reader
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: coremetry-reader
  namespace: coremetry-reader
automountServiceAccountToken: false
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: coremetry-reader
rules:
  - apiGroups: [""]
    resources: ["events"]
    verbs: ["list", "watch"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: coremetry-reader
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: coremetry-reader
subjects:
  - kind: ServiceAccount
    name: coremetry-reader
    namespace: coremetry-reader
---
# Süresi dolmayan token. Cluster bu Secret'ı kendisi doldurur.
apiVersion: v1
kind: Secret
metadata:
  name: coremetry-reader-token
  namespace: coremetry-reader
  annotations:
    kubernetes.io/service-account.name: coremetry-reader
type: kubernetes.io/service-account-token
```

```bash
oc apply -f coremetry-reader.yaml
```

Düz Kubernetes'te `oc` yerine `kubectl` yazın; komutların geri kalanı aynıdır.

Yetkiyi denetleyin; ilki `yes`, öbür ikisi `no` demeli:

```bash
oc auth can-i list events -A --as=system:serviceaccount:coremetry-reader:coremetry-reader
oc auth can-i list secrets -A --as=system:serviceaccount:coremetry-reader:coremetry-reader
oc auth can-i list deployments -A --as=system:serviceaccount:coremetry-reader:coremetry-reader
```

## 2. Adresi, token'ı ve CA'yı oku

```bash
# API sunucusunun adresi
oc whoami --show-server

# Token (gizlidir: sohbete, bilete ya da e-postaya yapıştırmayın)
oc get secret coremetry-reader-token -n coremetry-reader -o jsonpath='{.data.token}' | base64 -d

# CA sertifikası (gizli değildir)
oc get secret coremetry-reader-token -n coremetry-reader -o jsonpath='{.data.ca\.crt}' | base64 -d
```

`oc whoami --show-server` düz Kubernetes'te yoktur; yerine:

```bash
kubectl config view --minify -o jsonpath='{.clusters[0].cluster.server}'
```

API sunucusunun sertifikası kurum CA'sıyla değiştirildiyse buradaki `ca.crt` yetmeyebilir; o durumda kurumun CA sertifikasını kullanın.

## 3. Ağ

Coremetry'nin **işçi (worker) ve API podlarından** her cluster'ın API sunucusuna TCP **6443** açık olmalı (adreste başka port yazıyorsa o
port). Olayları işçi okur; "Dene" düğmesi isteği API podundan atar. Ters yönde bir izin gerekmez.

## 4. Coremetry'de aç

**Önce sürüm geçişi bitsin.** Erişimi, bütün Coremetry podları bu özelliği taşıyan sürüme geçtikten sonra açın. Geçiş sürerken cluster
ayarını eski sürümdeki bir pod kaydederse OpenShift API alanları ve kayıtlı token uyarısız silinir. Eski sürüme dönüp cluster ayarını
kaydetmek de aynı sonucu verir; o durumda token'ı yeniden girin.

Ayarlar → Uzak cluster'lar, ilgili cluster:

1. **API server URLs** alanının ilk satırına adresi yazın (`https://…:6443`; web konsolunun adresi değil). Erişim açıkken adres
   `https://` olmak zorundadır: token şifresiz bağlantıyla gönderilmez.
2. **OpenShift API** bölümünde "Bu cluster'ın API'sinden oku" kutusunu işaretleyin, token'ı ve gerekiyorsa CA'yı yapıştırın.
3. **Dene**: olayların okunabildiği görünmeli. Her deneme denetim kaydına (audit) yazılır: adres, kimliğin türü ve sonuç; token yazılmaz.
4. **Kaydedin.** Okuma en geç bir iki dakika içinde başlar; aynı sayfadaki "Kubernetes olayları" kartı cluster başına durumu gösterir.

Token'ı ayarlara yazmak istemiyorsanız token referansı alanını kullanın; referans işçi podunda da çözülebilmelidir.

Olaylar pod sayfasının "Kubernetes olayları" bölümünde çıkar. Kubernetes olayları kısa süre tutar (varsayılan 1 saat); okuma açılmadan
öncekiler eksik olabilir, sayfa hangi andan beri kesintisiz dinlendiğini söyler. Bir saatten uzun kopuklukta bu an ileri alınır; kopukluk
ve dakikalık sınır yüzünden olay yazılamayan aralıklar sayfada ayrıca belirtilir. Coremetry olayları varsayılan olarak 14 gün saklar
(Ayarlar → Data retention); sayfa bu süreden eskisini göstermez.

## 5. Sorun olursa

Kart ve "Dene" aynı nedeni yazar. Sunucu bir yanıt kodu verdiyse sonuna eklenir, örneğin `(HTTP 401)`.

| Kartta yazan | Ne yapmalı |
|---|---|
| token geçersiz ya da süresi dolmuş (HTTP 401) | Token yanlış ya da silinmiş. 2. adımdaki token'ı yeniden girin. |
| token'ın olayları okuma yetkisi yok (HTTP 403) | ClusterRole ya da ClusterRoleBinding eksik. 1. adımı yeniden uygulayın. |
| token yok ya da olayları okuma yetkisi yok | Cluster kaydında token yok. 2. adımdaki token'ı girin. |
| token boşluk ya da geçersiz karakter içeriyor, başına Bearer yazmadan yalnız token'ı girin | Token'ı tek satır hâlinde yeniden kopyalayın; referans kullanıyorsanız gösterdiği değeri düzeltin. |
| token ya da token referansı kullanılamıyor | Token girilmemiş, kayıtlı token başka bir adrese ait ya da referansın gösterdiği ortam değişkeni veya dosya podda yok. |
| API sunucusunun adı çözülemedi (DNS) | Adresteki ad yanlış ya da Coremetry podlarının DNS'i bu adı bilmiyor. Adı denetleyin, gerekiyorsa DNS kaydını ekletin. |
| API sunucusu zamanında yanıt vermedi | Çoğunlukla güvenlik duvarı paketi sessizce düşürüyor: 3. adım. Ağ açıksa API sunucusunun yüküne bakın. |
| API sunucusunun adresi bağlantıyı reddetti | O adreste bu portu dinleyen yok ya da güvenlik duvarı reddediyor. Adresteki portu, sonra 3. adımı denetleyin. |
| API sunucusuna bağlanılamadı ya da bağlantı kesildi | Ağ yolunu (3. adım) ve varsa aradaki proxy'yi ya da yük dengeleyiciyi denetleyin. |
| bu port TLS konuşmuyor, adresteki portu denetleyin | Ağ açık, port yanlış. 2. adımdaki adresi portuyla birlikte yazın. |
| sunucu sertifikası bu adı ya da IP'yi kapsamıyor, adrese sertifikadaki host adını yazın | Ağ açık. IP ya da takma ad yerine 2. adımdaki adresi yazın; o da kapsanmıyorsa API sunucusunun sertifikasına bu ad eklenmeli. |
| sunucu sertifikasının süresi dolmuş ya da henüz başlamamış | Ağ açık. Cluster yöneticisi sertifikayı yenilemeli; sertifika geçerliyse Coremetry sunucularının saatini denetleyin. |
| sunucu sertifikası tanınmıyor, CA sertifikasını ekleyin | Ağ açık. CA sertifikasını ekleyin (2. adım). |
| girilen CA geçerli bir PEM sertifikası değil | `-----BEGIN CERTIFICATE-----` ile başlayan metnin tamamını yapıştırın (en çok 64 KiB). Özel anahtar yapıştırmayın. |
| API sunucusu adresi yok ya da geçersiz, https:// ile başlamalı | 4. bölümün 1. maddesindeki biçimde yazın. |
| adres başka bir yere yönlendiriyor, API sunucusunun kendi adresini girin | Web konsolunun ya da bir proxy'nin adresi girilmiş. 2. adımdaki adresi yazın. |
| API sunucusu hata döndürdü | Sunucuya ulaşılıyor ama yanıtı hata. HTTP 404 ya da kodsuzsa adres API sunucusunun değildir (2. adım); 429, 500 ve 503'te API sunucusunun kendisi denetlenmeli. |
| okunmuyor: cluster kaydı kapalı | API erişimi işaretli ama cluster'ın kendisi etkin değil. Kaydı etkinleştirin. |
| ClickHouse okunamıyor ya da yazılamıyor | Sorun cluster'da değil, Coremetry'nin ClickHouse'unda. Olaylar yazım düzelene dek bekletilir. |
| dakikada 10.000 olay sınırı aşıldı | Cluster'da bir şey sürekli olay üretiyor; fazlası yazılmaz. |

Yetki hatasında Coremetry 5 dakikada bir yeniden dener. Token'ı, adresi ya da CA'yı değiştirip kaydetmek beklemeden yeniden denetir.

## 6. Erişimi kaldır

Önce Coremetry'de: OpenShift API bölümünde okuma kutusunu kaldırın, "Kayıtlı token'ı sil" deyip kaydedin. Yazılmış olaylar süresi dolana
dek kalır.

Sonra cluster'da (token o anda geçersiz olur):

```bash
oc delete clusterrolebinding coremetry-reader
oc delete clusterrole coremetry-reader
oc delete namespace coremetry-reader
```

Yalnız token'ı yenilemek için Secret'ı silip 1. adımdaki dosyayı yeniden uygulayın, yeni token'ı Coremetry'ye girin:

```bash
oc delete secret coremetry-reader-token -n coremetry-reader
oc apply -f coremetry-reader.yaml
```
