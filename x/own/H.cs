using System; using System.Diagnostics; using System.Text; using System.Web; using OpenTelemetry; using OpenTelemetry.Trace;
public class Count : BaseProcessor<Activity> { public static int N; public override void OnEnd(Activity a) { N++; } }
public class H : IHttpHandler {
  static readonly ActivitySource S = new ActivitySource("app");
  static readonly TracerProvider P = Sdk.CreateTracerProviderBuilder().AddSource("app").AddProcessor(new Count()).Build();
  public bool IsReusable => true;
  public void ProcessRequest(HttpContext c) {
    bool made; using (var a = S.StartActivity("work")) made = a != null;
    var o = typeof(Sdk).Assembly; var d = typeof(Activity).Assembly;
    c.Response.Write($"ok pid={Process.GetCurrentProcess().Id} made={made} counted={Count.N} provider={P != null} otel={FileVersionInfo.GetVersionInfo(o.Location).FileVersion} gac={o.GlobalAssemblyCache} ds={d.GetName().Version} dsgac={d.GlobalAssemblyCache}");
  }
}
