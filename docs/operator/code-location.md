# Kod yeri: span'i hangi kod üretti

Trace'te bir span açılınca, bilgi varsa tek satır görünür:

- **Kod yeri:** span'in `code.*` özniteliklerinden. Örnek: `OrderService.place() · OrderService.java:130`
- **Hatanın çıktığı yer:** `code.*` yoksa, span'deki son hatanın stack izinden ilk uygulama satırı. Çerçeve ve kitaplık satırları atlanır.
  Yalnız Java ve .NET izi okunur; Node.js izinde satır çizilmez. Ayarlardaki uygulama öneki hiçbir satırı tutmuyorsa "olası" yazar.
- İkisi de yoksa satır çizilmez.

**Kodu aç**, Ayarlar › Kod entegrasyonu kuruluysa görünür ve yalnız tıklanınca DevOps'a sorar. Çalışan sürüm (konteyner imaj
etiketi) bir commit ile eşleşirse o commit açılır; eşleşmezse dalın son hâli açılır ve bu yazılır.
Java'da paket yolunun tamamı tutmalı, yoksa dosya açılmaz. .NET ve Kotlin'de yolun yalnız sonu tutuyorsa dosya açılır ve doğrulanamadığı
yazılır. Kod metni Coremetry'de gösterilmez.

## Okunan öznitelikler

| Bilgi | Yeni ad | Eski ad |
|---|---|---|
| Sınıf ve metot | `code.function.name` | `code.namespace` + `code.function` |
| Dosya | `code.file.path` | `code.filepath` |
| Satır | `code.line.number` | `code.lineno` |

Yeni adlar kararlı, eskiler kaldırılmak üzere işaretli ([kaynak][registry]).
Kitaplık ve çerçeve sınıfı (`org.springframework.`, `com.ibm.` gibi) gösterilmez, stack izine bakılır: o sınıf servisin kodu değildir.

## Java (OpenTelemetry Java ajanı)

| Ne | Ayar | Satır numarası |
|---|---|---|
| Controller metotları (Spring MVC, JAX-RS) | `OTEL_INSTRUMENTATION_COMMON_EXPERIMENTAL_CONTROLLER_TELEMETRY_ENABLED=true` (varsayılan `false`) [kaynak][disable] | Yok |
| Seçtiğiniz metotlar | `OTEL_INSTRUMENTATION_METHODS_INCLUDE=paket.Sinif[metot1,metot2]` [kaynak][methods] | Yok |
| Hatalı span'ler | Ayar gerekmez, stack izi yeter | Var (derleme satır bilgisini içeriyorsa) |

- Ajan span'e yalnız sınıf ve metot adını yazar; dosya ve satır yazmaz ([kaynak kod][extractor], ana dal, 2026-12-30). Bu durumda
  **Kodu aç** dosyayı açar, satıra inmez.
- Controller ayarının adı değişiyor: yeni ad `otel.instrumentation.common.controller-telemetry.enabled`, eski ad 3.0'da kalkacak
  ([kaynak][jaxrs]). Hangi ajan sürümünün hangi adı tanıdığını kendi sürümünüzde deneyin.
- İki ayar da yeni span üretir, trace hacmi artar. Önce tek serviste açın.
- Yayınlanmamış sürüm notuna göre ajan yakında yalnız yeni adları yazacak ([kaynak][changelog]). Coremetry ikisini de okur.

## .NET

- **Doğrulanamadı:** OpenTelemetry .NET otomatik izlemesinin `code.*` yazdığını söyleyen bir resmi belge bulunamadı. [Yapılandırma
  sayfasında][dotnet] böyle bir ayar yok.
- Hatalı span'lerde satır, stack izinden gelir. ASP.NET ve ASP.NET Core için `RecordException` seçeneği hatayı span'e ekler
  ([kaynak][aspnetcore]). .NET, dosya ve satırı ancak `.pdb` dosyası uygulamayla birlikteyse yazar; yoksa yalnız sınıf ve metot görünür.
- Kod yerini kendiniz yazabilirsiniz: `activity?.SetTag("code.function.name", "Ad.Alani.Sinif.Metot")`, ayrıca `code.file.path` ve
  `code.line.number`.

## Doğrulanmayanlar

- Ayarlar resmi belgeden ve kaynak koddan okundu, çalışan bir Java ya da .NET servisinde denenmedi.
- `.pdb` notu .NET'in bilinen davranışıdır, bu çalışmada resmi belgeden ayrıca doğrulanmadı.
- `methods.include` span'inin `code.*` taşıdığı bu depodaki örnek veriden (`internal/otlp/testdata/span_mainframe_ctg_mq.json`) biliniyor;
  ayarın resmi sayfası bunu yazmıyor.

[registry]: https://opentelemetry.io/docs/specs/semconv/registry/attributes/code/
[disable]: https://opentelemetry.io/docs/zero-code/java/agent/disable/
[methods]: https://opentelemetry.io/docs/zero-code/java/agent/annotations/
[extractor]: https://github.com/open-telemetry/opentelemetry-java-instrumentation/blob/main/instrumentation-api/src/main/java/io/opentelemetry/instrumentation/api/semconv/code/CodeAttributesExtractor.java
[jaxrs]: https://explorer.opentelemetry.io/java-agent/instrumentation/jaxrs-3.0-annotations
[changelog]: https://github.com/open-telemetry/opentelemetry-java-instrumentation/blob/main/CHANGELOG.md
[dotnet]: https://opentelemetry.io/docs/zero-code/dotnet/configuration/
[aspnetcore]: https://github.com/open-telemetry/opentelemetry-dotnet-contrib/blob/main/src/OpenTelemetry.Instrumentation.AspNetCore/README.md
