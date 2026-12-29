import { describe, expect, it } from 'vitest';
import {
  findCoverageRow, instrumentationYaml, parseCollector, parseWorkloadId, patchCommand, podTemplateFragment, resolveTarget, shellQuote,
  undoCommand, yamlFragment, type InstrumentKind, type InstrumentLang,
} from './instrumentGuide';

const REF = 'opentelemetry/coremetry';
const SVC = 'resource.opentelemetry.io/service.name';
const at = (kind: InstrumentKind) => ({ kind, namespace: 'shop', name: 'web' });
/** Komuttaki tek tırnaklı JSON gövdesi. */
const body = (cmd: string) => JSON.parse(cmd.slice(cmd.indexOf("-p '") + 4, -1)) as unknown;

describe('instrumentGuide', () => {
  it.each<[InstrumentKind, string, string]>([
    ['Deployment', 'kubectl patch deployment web -n shop --type=merge -p ', 'apps/v1'],
    ['StatefulSet', 'kubectl patch statefulset web -n shop --type=merge -p ', 'apps/v1'],
    ['DaemonSet', 'kubectl patch daemonset web -n shop --type=merge -p ', 'apps/v1'],
    ['DeploymentConfig', 'oc patch deploymentconfig web -n shop --type=merge -p ', 'apps.openshift.io/v1'],
    ['CronJob', 'kubectl patch cronjob web -n shop --type=merge -p ', 'batch/v1'],
  ])('%s: komut, geri alma ve YAML aynı yola yazar', (kind, prefix, api) => {
    const ann: Record<string, string> = { 'instrumentation.opentelemetry.io/inject-java': REF };
    if (kind === 'DeploymentConfig') ann[SVC] = 'web';
    const wrap = (a: unknown) => {
      const tpl = { spec: { template: { metadata: { annotations: a } } } };
      return kind === 'CronJob' ? { spec: { jobTemplate: tpl } } : tpl;
    };
    const cmd = patchCommand(at(kind), 'java');
    expect(cmd.startsWith(prefix)).toBe(true);
    expect(body(cmd)).toEqual(wrap(ann));
    expect(body(undoCommand(at(kind), 'java'))).toEqual(wrap(Object.fromEntries(Object.keys(ann).map(k => [k, null]))));

    const yaml = yamlFragment(at(kind), 'java').split('\n');
    expect(yaml.slice(0, 5)).toEqual([`apiVersion: ${api}`, `kind: ${kind}`, 'metadata:', '  name: "web"', '  namespace: "shop"']);
    const depth = kind === 'CronJob' ? 6 : 4;
    expect(yaml).toContain(`${'  '.repeat(depth)}instrumentation.opentelemetry.io/inject-java: "${REF}"`);
    expect(yaml.filter(l => l.trim() === 'jobTemplate:')).toHaveLength(kind === 'CronJob' ? 1 : 0);
  });

  it.each<[InstrumentLang, string]>([
    ['java', 'inject-java'], ['dotnet', 'inject-dotnet'], ['nodejs', 'inject-nodejs'], ['python', 'inject-python'],
  ])('%s işareti', (lang, key) => {
    expect(patchCommand(at('Deployment'), lang)).toContain(`"instrumentation.opentelemetry.io/${key}":"${REF}"`);
  });

  it('kabuk ve YAML kaçışı: ad komuttan çıkamaz', () => {
    expect(shellQuote('web-1.api')).toBe('web-1.api');
    expect(shellQuote('-rf')).toBe("'-rf'");
    expect(shellQuote('')).toBe("''");
    expect(shellQuote("a'; rm x #")).toBe(`'a'\\''; rm x #'`);
    const evil = { kind: 'DeploymentConfig' as const, namespace: 'a b', name: 'x\'"$(id)\ny' };
    const cmd = patchCommand(evil, 'java');
    expect(cmd).toContain(`oc patch deploymentconfig 'x'\\''"$(id)\ny' -n 'a b' `);
    expect(cmd).toContain(`"${SVC}":"x'\\''\\"$(id)\\ny"`);
    expect(yamlFragment(evil, 'java')).toContain('  name: "x\'\\"$(id)\\ny"');
    expect(yamlFragment({ ...at('Deployment'), name: '123' }, 'java')).toContain('  name: "123"');
  });

  it('hedef: tür uydurulmaz', () => {
    expect(resolveTarget('Deployment', 'web')).toEqual({ mode: 'ready', kind: 'Deployment', name: 'web' });
    expect(resolveTarget('ReplicationController', 'web-12')).toEqual({ mode: 'ready', kind: 'DeploymentConfig', name: 'web', fromRC: true });
    expect(resolveTarget('ReplicationController', 'web')).toEqual({ mode: 'manual', name: 'web' });
    expect(resolveTarget('Derived', 'web')).toEqual({ mode: 'ask', name: 'web' });
    expect(resolveTarget('Rollout', 'web')).toEqual({ mode: 'manual', name: 'web' });
    expect(podTemplateFragment('web', 'python')).toBe(
      `metadata:\n  annotations:\n    instrumentation.opentelemetry.io/inject-python: "${REF}"\n    ${SVC}: "web"`);
  });

  it('DeploymentConfig: yeni sürüm açılınca aynı iş yükünün satırı bulunur', () => {
    const r = (name: string, over: Partial<{ kind: string; namespace: string; clusterId: string }> = {}) => {
      const x = { clusterId: 'c-1', namespace: 'shop', kind: 'ReplicationController', ...over };
      return { ...x, name, id: `wl:${x.clusterId}/${x.namespace}/${x.kind}/${name}` };
    };
    const id = r('web-12').id;
    const others = [r('web-api-99'), r('web-99', { namespace: 'ops' }), r('web-99', { clusterId: 'c-2' }), r('web-99', { kind: 'Deployment' })];
    expect(findCoverageRow([...others, r('web-13')], id)?.name).toBe('web-13');
    expect(findCoverageRow([r('web-9'), r('web-12'), r('web-10')], id)?.name).toBe('web-12');
    expect(findCoverageRow(others, id)).toBeUndefined();
    // Sürümsüz türde yalnız tam id.
    expect(findCoverageRow([r('web-13', { kind: 'Deployment' })], r('web-12', { kind: 'Deployment' }).id)).toBeUndefined();
  });

  it('iş yükü id biçimi', () => {
    expect(parseWorkloadId('wl:c-1/shop/Deployment/web')).toEqual({ clusterId: 'c-1', namespace: 'shop', kind: 'Deployment', name: 'web' });
    expect(parseWorkloadId('pod:c-1/shop/web')).toBeNull();
    expect(parseWorkloadId('wl:c-1/shop/web')).toBeNull();
  });

  it('Collector adresi: port ve yol atılır, geçersiz reddedilir', () => {
    expect(parseCollector('collector.example.internal')).toEqual({ scheme: 'http', host: 'collector.example.internal' });
    expect(parseCollector(' https://otel.example.internal:4317/ ')).toEqual({ scheme: 'https', host: 'otel.example.internal' });
    for (const bad of ['', 'a b', 'a"b', 'http://', 'ftp://x', 'a/b']) expect(parseCollector(bad)).toBeNull();
  });

  it('Instrumentation: bilinmeyen değer yer tutucu, portlar dile göre', () => {
    const x = { collectorPlaceholder: '<C>', clusterPlaceholder: '<K>', logsComment: 'log', nodeComment: 'node' };
    const empty = instrumentationYaml({ collector: null }, x);
    expect(empty).toContain('endpoint: "http://<C>:4318"');
    expect(empty).toContain('k8s.cluster.name: "<K>"');
    const full = instrumentationYaml({ collector: { scheme: 'https', host: 'c.example.internal' }, spanCluster: 'edge' }, x);
    expect(full).toBe(`apiVersion: opentelemetry.io/v1alpha1
kind: Instrumentation
metadata:
  name: coremetry
  namespace: opentelemetry
spec:
  exporter:
    endpoint: "https://c.example.internal:4318"
  propagators:
    - tracecontext
    - baggage
  resource:
    resourceAttributes:
      k8s.cluster.name: "edge"
  # log
  env:
    - name: OTEL_LOGS_EXPORTER
      value: "none"
  # node
  nodejs:
    env:
      - name: OTEL_EXPORTER_OTLP_ENDPOINT
        value: "https://c.example.internal:4317"`);
  });
});
