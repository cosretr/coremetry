using System; using System.Collections.Generic; using System.Diagnostics; using System.Linq; using System.Web; using Microsoft.Extensions.Logging; using Google.Protobuf; using Google.Protobuf.WellKnownTypes;
public class Mem : ILoggerProvider, ILogger {
  public static int N; public ILogger CreateLogger(string n) => this; public void Dispose() { }
  public IDisposable BeginScope<T>(T s) => this; public bool IsEnabled(LogLevel l) => true;
  public void Log<T>(LogLevel l, EventId e, T s, Exception x, Func<T, Exception, string> f) { f(s, x); N++; }
}
public class Dto { public string Name { get; set; } public List<int> Xs { get; set; } }
public class H : IHttpHandler {
  static readonly ActivitySource S = new ActivitySource("app"); static int ended; static readonly ILoggerFactory F = Make();
  static ILoggerFactory Make() {
    ActivitySource.AddActivityListener(new ActivityListener { ShouldListenTo = x => x.Name == "app", Sample = (ref ActivityCreationOptions<ActivityContext> o) => ActivitySamplingResult.AllData, ActivityStopped = a => ended++ });
    var f = new LoggerFactory(); f.AddProvider(new Mem()); return f;
  }
  public bool IsReusable => true;
  public void ProcessRequest(HttpContext c) {
    using (var a = S.StartActivity("work")) { }
    var j = System.Text.Json.JsonSerializer.Serialize(new Dto { Name = "a", Xs = new List<int> { 1, 2 } });
    var back = System.Text.Json.JsonSerializer.Deserialize<Dto>(j);
    F.CreateLogger("x").LogInformation("hello {n}", back.Xs.Count);
    var t = Timestamp.Parser.ParseFrom(new Timestamp { Seconds = 5 }.ToByteArray());
    var loaded = AppDomain.CurrentDomain.GetAssemblies().Where(x => { var n = x.GetName().Name; return n == "System.Diagnostics.DiagnosticSource" || n == "System.Text.Json" || n == "Microsoft.Extensions.Logging" || n == "Google.Protobuf" || n == "OpenTelemetry"; }).Select(x => x.GetName().Name + "/" + x.GetName().Version + (x.GlobalAssemblyCache ? "/gac" : "/bin"));
    c.Response.Write($"ok pid={Process.GetCurrentProcess().Id} ended={ended} json={j.Length} logs={Mem.N} pb={t.Seconds} :: {string.Join(" ", loaded)}");
  }
}
