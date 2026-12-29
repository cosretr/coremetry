// instrumentGuide — kapsama haritası "Nasıl izlenir": OpenTelemetry Operator'ın
// pod şablonu işareti için kopyalanacak metinler. SAF; Coremetry cluster'a
// yazmaz, komutu operatör çalıştırır.
//
// Resmi kaynaktan doğrulandı (2026-12-29):
//  - işaret adları: opentelemetry-operator internal/instrumentation/annotation.go
//  - işaret pod şablonunda olmalı; değer "namespace/ad" olabilir:
//    opentelemetry.io/docs/platforms/kubernetes/operator/automatic
//  - alan adları (exporter.endpoint, resource.resourceAttributes, env,
//    <dil>.env): apis/v1alpha1/instrumentation_types.go
//  - Node.js 4317 (gRPC), diğerleri 4318 (HTTP): aynı belge sayfası
//  - operatör DeploymentConfig sahibini tanımaz, servis adı pod adına düşer:
//    internal/instrumentation/sdk.go → adı açıkça yazılır

export const INSTRUMENT_LANGS = ['java', 'dotnet', 'nodejs', 'python'] as const;
export type InstrumentLang = typeof INSTRUMENT_LANGS[number];

export const INSTRUMENT_KINDS = ['Deployment', 'StatefulSet', 'DaemonSet', 'DeploymentConfig', 'CronJob'] as const;
export type InstrumentKind = typeof INSTRUMENT_KINDS[number];

export interface InstrumentTarget {
  kind: InstrumentKind;
  namespace: string;
  name: string;
}

/** Örnek kaynağın yeri; işaretin değeri buraya bakar. */
export const INSTRUMENTATION_NAMESPACE = 'opentelemetry';
export const INSTRUMENTATION_NAME = 'coremetry';
const INSTRUMENTATION_REF = `${INSTRUMENTATION_NAMESPACE}/${INSTRUMENTATION_NAME}`;

const SERVICE_NAME_KEY = 'resource.opentelemetry.io/service.name';

/**
 * Kapsama satırından hedef. `ask`: tür pod adından türetilmiş, kullanıcı seçer.
 * `manual`: hazır komut yok (Job'un şablonu değiştirilemez, CRD'nin yolu bilinmez).
 * DeploymentConfig kapsamada ReplicationController "<ad>-<sürüm>" olarak görünür.
 */
export function resolveTarget(kind: string, name: string): { mode: 'ready' | 'ask' | 'manual'; kind?: InstrumentKind; name: string; fromRC?: boolean } {
  if ((INSTRUMENT_KINDS as readonly string[]).includes(kind)) return { mode: 'ready', kind: kind as InstrumentKind, name };
  if (kind === 'ReplicationController') {
    const m = /^(.+)-\d+$/.exec(name);
    if (m) return { mode: 'ready', kind: 'DeploymentConfig', name: m[1], fromRC: true };
  }
  return { mode: kind === 'Derived' ? 'ask' : 'manual', name };
}

/** wl:<cluster>/<namespace>/<tür>/<ad> (entity.ParseID ile aynı biçim). */
export function parseWorkloadId(id: string): { clusterId: string; namespace: string; kind: string; name: string } | null {
  const m = /^wl:([^/]+)\/([^/]+)\/([^/]+)\/(.+)$/.exec(id);
  return m ? { clusterId: m[1], namespace: m[2], kind: m[3], name: m[4] } : null;
}

/**
 * Paneldeki iş yükünün kapsama satırı. ReplicationController'da pod şablonu
 * değişince OpenShift yeni sürüm açar (web-12 → web-13) ve eskisi pod'suz kalıp
 * okumadan düşer: aynı DeploymentConfig'in en yüksek sürümlü satırı alınır.
 */
export function findCoverageRow<R extends { id: string; clusterId: string; namespace: string; kind: string; name: string }>(
  rows: readonly R[], id: string,
): R | undefined {
  const ref = parseWorkloadId(id);
  const target = ref && resolveTarget(ref.kind, ref.name);
  if (!ref || !target?.fromRC) return rows.find(r => r.id === id);
  const revision = (r: R) => Number(r.name.slice(target.name.length + 1));
  return rows
    .filter(r => r.clusterId === ref.clusterId && r.namespace === ref.namespace && r.kind === ref.kind
      && resolveTarget(r.kind, r.name).fromRC && resolveTarget(r.kind, r.name).name === target.name)
    .reduce<R | undefined>((best, r) => (best && revision(best) >= revision(r) ? best : r), undefined);
}

/** POSIX kabuk sözcüğü: güvenli karakter dışında her şey tek tırnağa girer. */
export function shellQuote(s: string): string {
  return /^[A-Za-z0-9_./][A-Za-z0-9_./-]*$/.test(s) ? s : `'${s.replace(/'/g, `'\\''`)}'`;
}

/** YAML çift tırnaklı değer; JSON dizgisi geçerli YAML'dır. */
const yq = (s: string) => JSON.stringify(s);

export function injectKey(lang: InstrumentLang): string {
  return `instrumentation.opentelemetry.io/inject-${lang}`;
}

function annotations(t: Pick<InstrumentTarget, 'name'> & { kind?: InstrumentKind }, lang: InstrumentLang): Record<string, string> {
  const out: Record<string, string> = { [injectKey(lang)]: INSTRUMENTATION_REF };
  // Operatörün tanımadığı sahipte (DeploymentConfig, Rollout …) ad pod ya da
  // ReplicaSet adına düşer, her yayında yeni servis doğar.
  if (!t.kind || t.kind === 'DeploymentConfig') out[SERVICE_NAME_KEY] = t.name;
  return out;
}

/** Pod şablonunun iş yükü içindeki yolu. */
const templatePath = (kind: InstrumentKind) => (kind === 'CronJob' ? ['spec', 'jobTemplate', 'spec', 'template'] : ['spec', 'template']);

function patch(t: InstrumentTarget, ann: Record<string, string | null>): string {
  const body = [...templatePath(t.kind), 'metadata', 'annotations'].reduceRight<unknown>((acc, k) => ({ [k]: acc }), ann);
  const cli = t.kind === 'DeploymentConfig' ? 'oc' : 'kubectl';
  return `${cli} patch ${t.kind.toLowerCase()} ${shellQuote(t.name)} -n ${shellQuote(t.namespace)} --type=merge -p ${shellQuote(JSON.stringify(body))}`;
}

export function patchCommand(t: InstrumentTarget, lang: InstrumentLang): string {
  return patch(t, annotations(t, lang));
}

/** Geri alma: birleştirme yamasında null anahtarı siler. */
export function undoCommand(t: InstrumentTarget, lang: InstrumentLang): string {
  return patch(t, Object.fromEntries(Object.keys(annotations(t, lang)).map(k => [k, null])));
}

const API_VERSION: Record<InstrumentKind, string> = {
  Deployment: 'apps/v1', StatefulSet: 'apps/v1', DaemonSet: 'apps/v1',
  DeploymentConfig: 'apps.openshift.io/v1', CronJob: 'batch/v1',
};

/** Git'teki tanıma eklenecek parça. */
export function yamlFragment(t: InstrumentTarget, lang: InstrumentLang): string {
  const lines = [`apiVersion: ${API_VERSION[t.kind]}`, `kind: ${t.kind}`, 'metadata:', `  name: ${yq(t.name)}`, `  namespace: ${yq(t.namespace)}`];
  const path = [...templatePath(t.kind), 'metadata', 'annotations'];
  path.forEach((k, i) => lines.push(`${'  '.repeat(i)}${k}:`));
  for (const [k, v] of Object.entries(annotations(t, lang))) lines.push(`${'  '.repeat(path.length)}${k}: ${yq(v)}`);
  return lines.join('\n');
}

/** Türü bilinmeyen kaynak için yalnız pod şablonunun işareti. */
export function podTemplateFragment(name: string, lang: InstrumentLang): string {
  return ['metadata:', '  annotations:', ...Object.entries(annotations({ name }, lang)).map(([k, v]) => `    ${k}: ${yq(v)}`)].join('\n');
}

export interface CollectorAddress { scheme: 'http' | 'https'; host: string }

/** Kullanıcının yazdığı adres → şema + sunucu; port ve yol atılır. Geçersiz → null. */
export function parseCollector(input: string): CollectorAddress | null {
  const m = /^(?:(https?):\/\/)?([A-Za-z0-9](?:[A-Za-z0-9.-]*[A-Za-z0-9])?)(?::\d{1,5})?\/?$/i.exec(input.trim());
  return m ? { scheme: m[1]?.toLowerCase() === 'https' ? 'https' : 'http', host: m[2] } : null;
}

export interface InstrumentationText {
  collectorPlaceholder: string;
  clusterPlaceholder: string;
  logsComment: string;
  nodeComment: string;
}

/** Cluster'a bir kez kurulan kaynak. Bilinmeyen değer uydurulmaz, yer tutucu kalır. */
export function instrumentationYaml(o: { collector: CollectorAddress | null; spanCluster?: string }, x: InstrumentationText): string {
  const base = `${o.collector?.scheme ?? 'http'}://${o.collector?.host ?? x.collectorPlaceholder}`;
  return [
    'apiVersion: opentelemetry.io/v1alpha1',
    'kind: Instrumentation',
    'metadata:',
    `  name: ${INSTRUMENTATION_NAME}`,
    `  namespace: ${INSTRUMENTATION_NAMESPACE}`,
    'spec:',
    '  exporter:',
    `    endpoint: ${yq(`${base}:4318`)}`,
    '  propagators:',
    '    - tracecontext',
    '    - baggage',
    '  resource:',
    '    resourceAttributes:',
    `      k8s.cluster.name: ${yq(o.spanCluster || x.clusterPlaceholder)}`,
    `  # ${x.logsComment}`,
    '  env:',
    '    - name: OTEL_LOGS_EXPORTER',
    '      value: "none"',
    `  # ${x.nodeComment}`,
    '  nodejs:',
    '    env:',
    '      - name: OTEL_EXPORTER_OTLP_ENDPOINT',
    `        value: ${yq(`${base}:4317`)}`,
  ].join('\n');
}
