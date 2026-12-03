// podIdentity — v0.10.2529: metrikte pod kimliğinin TEK tanımı (önyüz).
//
// Go internal/runtimesig/read.go PodGroupBy ile AYNI SIRA (podIdentity.pin.test.ts pinler):
// prod VM serileri pod adını host_name'de taşır (operatör, Grafana Explore 2026-12-03:
// http_server_request_duration_seconds_count{service_name, http_route, http_request_method,
// host_name=<pod>}); k8s_pod_name yalnız collector k8sattributes ile gelir; son çare
// service.instance.id. Runtime kartları (pages/pod/podRuntimeCards) ve yeni görünümün pod
// RED şeridi (features/entityTrio/data usePodRed) aynı listeden okur.

/** OTel kaynak anahtarları (metricQuery süzgeci / groupBy yazımı). */
export const POD_RESOURCE_KEYS = ['resource.host.name', 'resource.k8s.pod.name', 'resource.service.instance.id'] as const;

/** Aynı anahtarların Prometheus / VictoriaMetrics etiket adı (promLabel: nokta → alt çizgi). */
export const POD_METRIC_LABELS = POD_RESOURCE_KEYS.map(k => k.slice('resource.'.length).replace(/\./g, '_'));
