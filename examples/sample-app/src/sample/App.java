package sample;

import com.sun.net.httpserver.HttpExchange;
import com.sun.net.httpserver.HttpServer;
import java.io.IOException;
import java.net.InetSocketAddress;
import java.net.Socket;
import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.time.Duration;
import java.util.ArrayList;
import java.util.HexFormat;
import java.util.List;
import java.util.concurrent.Executors;
import java.util.concurrent.ThreadLocalRandom;

/**
 * coremetry-sample-app: profil sayfasını ve trace ile profil bağını denemek için küçük servis.
 * Her uç tek bir davranış üretir, böylece profilde ne görünmesi gerektiği önceden bellidir:
 *
 *   /orders   CPU: PriceCalculator.digest; ardından /stock'a HTTP çağrısı (aynı trace'te ikinci servis adımı)
 *   /report   bellek: ReportBuilder.build
 *   /transfer kilit: Ledger.post, bütün istekler aynı kilidi bekler
 *   /wait     bekleme: süre uzun ama CPU yok; CPU profilinde neredeyse hiç görünmez
 *   /fail     HTTP 500 ve span'de exception; bilerek hata verir
 *
 * Bağımlılık yok. Trace'i OpenTelemetry ajanı, profili onun Pyroscope uzantısı üretir.
 */
public final class App {
    public static void main(String[] args) throws Exception {
        int port = (int) number("PORT", 8080);
        String backend = env("SAMPLE_BACKEND_URL", "http://127.0.0.1:" + port);

        HttpServer server = HttpServer.create(new InetSocketAddress(port), 64);
        server.setExecutor(Executors.newFixedThreadPool(16));
        Endpoints.backend = backend;
        route(server, "/orders", Endpoints::orders);
        route(server, "/stock", Endpoints::stock);
        route(server, "/report", Endpoints::report);
        route(server, "/transfer", Endpoints::transfer);
        route(server, "/wait", Endpoints::sleep);
        route(server, "/fail", Endpoints::fail);
        server.createContext("/healthz", x -> reply(x, 200, "ok"));
        server.start();
        System.out.println("coremetry-sample-app listening on " + port);

        double rps = number("SAMPLE_RPS", 3);
        if (rps > 0) load(port, rps);
    }

    interface Work { String run() throws Exception; }

    private static void route(HttpServer server, String path, Work work) {
        server.createContext(path, x -> {
            try {
                reply(x, 200, work.run());
            } catch (Exception e) {
                System.err.println(path + " failed: " + e);
                reply(x, 500, String.valueOf(e.getMessage()));
                // Cevap gitti; hata ajana kadar çıksın ki span'e exception olarak yazılsın.
                if (e instanceof RuntimeException r) throw r;
                throw new IOException(e);
            }
        });
    }

    private static void reply(HttpExchange x, int status, String body) throws IOException {
        byte[] b = body.getBytes(StandardCharsets.UTF_8);
        try (x) {
            x.sendResponseHeaders(status, b.length);
            x.getResponseBody().write(b);
        }
    }

    /** Kendi kendine yük. Düz soket: ajan istemci span'i üretmez, trace'in kökü gelen istek olur. */
    private static void load(int port, double rps) {
        String[] mix = {"/orders", "/orders", "/orders", "/report", "/wait", "/transfer", "/orders", "/report", "/orders", "/fail"};
        var pool = Executors.newFixedThreadPool(8);
        Thread t = new Thread(() -> {
            for (int i = 0; ; i++) {
                String path = mix[i % mix.length];
                int copies = path.equals("/transfer") ? 4 : 1; // kilit için aynı anda birkaç istek
                for (int c = 0; c < copies; c++) pool.execute(() -> get(port, path));
                try {
                    Thread.sleep((long) (1000 / rps));
                } catch (InterruptedException e) {
                    return;
                }
            }
        }, "sample-load");
        t.setDaemon(true);
        t.start();
    }

    private static void get(int port, String path) {
        try (Socket s = new Socket("127.0.0.1", port)) {
            s.setSoTimeout(10_000);
            s.getOutputStream().write(("GET " + path + " HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n").getBytes(StandardCharsets.US_ASCII));
            s.getInputStream().readAllBytes();
        } catch (IOException e) {
            System.err.println("load " + path + ": " + e);
        }
    }

    private static String env(String key, String dflt) {
        String v = System.getenv(key);
        return v == null || v.isBlank() ? dflt : v;
    }

    private static double number(String key, double dflt) {
        return Double.parseDouble(env(key, String.valueOf(dflt)));
    }
}

/** Uç başına bir metot: profilde okunur ad, Datadog kipinde de iz adı (start.sh DD_TRACE_METHODS). */
final class Endpoints {
    private static final HttpClient HTTP = HttpClient.newBuilder().version(HttpClient.Version.HTTP_1_1)
            .connectTimeout(Duration.ofSeconds(2)).build();
    static volatile String backend;

    static String orders() throws Exception {
        String receipt = PriceCalculator.digest(ThreadLocalRandom.current().nextInt(), 150);
        HttpResponse<String> stock = HTTP.send(HttpRequest.newBuilder(URI.create(backend + "/stock"))
                .timeout(Duration.ofSeconds(5)).build(), HttpResponse.BodyHandlers.ofString());
        return "order " + receipt + ", stock " + stock.body();
    }

    static String stock() {
        return String.valueOf(StockCounter.count(60));
    }

    static String report() {
        return ReportBuilder.build(300_000) + " chars";
    }

    static String transfer() throws InterruptedException {
        return String.valueOf(Ledger.post(1));
    }

    static String sleep() throws InterruptedException {
        Thread.sleep(400);
        return "waited";
    }

    static String fail() {
        throw new IllegalStateException("sample failure");
    }
}

final class PriceCalculator {
    /** Verilen süre kadar SHA-256 hesaplar: CPU profilinde en üstte görünmesi beklenen metot. */
    static String digest(int seed, int millis) throws Exception {
        MessageDigest sha = MessageDigest.getInstance("SHA-256");
        byte[] block = ("order-" + seed).getBytes(StandardCharsets.UTF_8);
        long end = System.nanoTime() + millis * 1_000_000L;
        while (System.nanoTime() < end) for (int i = 0; i < 1_000; i++) block = sha.digest(block);
        return HexFormat.of().formatHex(block, 0, 4);
    }
}

final class StockCounter {
    static long count(int millis) {
        long end = System.nanoTime() + millis * 1_000_000L, primes = 0;
        for (int n = 2; System.nanoTime() < end; n++) if (isPrime(n)) primes++;
        return primes;
    }

    static boolean isPrime(int n) {
        for (int i = 2; (long) i * i <= n; i++) if (n % i == 0) return false;
        return true;
    }
}

final class ReportBuilder {
    static int build(int rows) {
        List<String> lines = new ArrayList<>();
        for (int i = 0; i < rows; i++) lines.add("row-" + i + "," + ThreadLocalRandom.current().nextLong());
        lines.sort(null);
        return String.join("\n", lines).length();
    }
}

final class Ledger {
    private static final Object LOCK = new Object();
    private static long total;

    static long post(long amount) throws InterruptedException {
        synchronized (LOCK) {
            Thread.sleep(60);
            return total += amount;
        }
    }
}
