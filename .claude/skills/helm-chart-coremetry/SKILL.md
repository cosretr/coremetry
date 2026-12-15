---
name: helm-chart-coremetry
description: 'Helm chart guardrails: OpenShift SCC, imageRegistry, external CH/Redis, deployment.mode, affinity, maxUnavailable. WHEN: any change under charts/coremetry/ or examples/openshift/. WHEN NOT: minikube deploys (kubectl set image).'
---

# /helm-chart-coremetry — Coremetry chart guardrails

The chart is the canonical Coremetry install path for production
(`charts/coremetry/`). Banks running OpenShift restricted-v2 SCC,
air-gapped registries, external ClickHouse + Redis, and either
monolithic-pod OR distributed scale-out all deploy from the same
chart. Generic Helm advice misses what makes this chart work
across that matrix.

**Read this before any change to `charts/coremetry/`.**

## When to use

- Adding / modifying a template under `charts/coremetry/templates/`
- Changing `values.yaml` defaults or structure
- Touching `Chart.yaml` version
- Adding an OpenShift-specific manifest
- Wiring a new external dependency (CH cluster, Redis Sentinel, etc.)
- Cutting a chart release (`helm package` + OCI push to GHCR)
- Reviewing a "chart broke on OpenShift" / "chart broke air-gapped"
  bug report

## Steps

### 1. OpenShift restricted-v2 SCC compatibility

OpenShift's `restricted-v2` SCC is the default for unprivileged
projects. The chart MUST render manifests that the SCC will admit
without warnings.

**Required:**

- `podSecurityContext: {}` — leave EMPTY by default. OpenShift's
  SCC injects the UID + fsGroup at admission time from the
  project's allocated range. Pinning `runAsUser` forces an SCC
  binding the operator probably doesn't have.
- `securityContext` (container-level) — set these EXACTLY:
  ```yaml
  securityContext:
    runAsNonRoot: true
    readOnlyRootFilesystem: true
    allowPrivilegeEscalation: false
    capabilities: { drop: ["ALL"] }
    seccompProfile:
      type: RuntimeDefault
  ```
- **Don't** add `runAsUser: <number>`. Don't `runAsGroup`.
  Don't `fsGroup` at the pod level. SCC picks them.
- **Don't** add `hostNetwork`, `hostPID`, `privileged: true`,
  `allowPrivilegeEscalation: true`, or any capability ADD —
  restricted-v2 rejects all of these.

The Coremetry binary mounts `tmp` as `emptyDir` so `readOnlyRoot`
works (the static binary writes only to /tmp). If a future change
needs a writable extra path, add another `emptyDir` volume — never
flip `readOnlyRootFilesystem` to false.

### 2. global.imageRegistry — air-gapped rewrite rule

Banks running air-gapped clusters mirror upstream images into an
internal registry. The chart MUST support a single env-var-style
rewrite that flips EVERY image reference to the internal registry.

The pattern (already implemented in `_helpers.tpl::coremetry.image`):

```yaml
global:
  imageRegistry: ""       # default: empty → docker.io / GHCR
  imagePullSecrets: []
```

Resolution order: `global.imageRegistry` (when set) → wins for
EVERY image. Per-component `.image.registry` falls back to it.
Tags fall back to `.Chart.AppVersion`.

**When adding a new chart-managed image:**
- Use `{{ include "coremetry.image" (dict "imageRoot" .Values.<component>.image "global" .Values.global "defaultTag" "<pin>") }}` — never `image: <registry>/<repo>:<tag>` hardcoded.
- Document the mirror path in values.yaml comments (banks have
  to mirror upstream before deploying).

`imagePullSecrets` follows the same pattern via
`coremetry.imagePullSecrets` — merges global + per-image.

### 3. deployment.mode — monolithic vs distributed (v0.6.2)

Coremetry binary supports four roles via `COREMETRY_MODE` env
var (v0.6.0). The chart picks the topology via:

```yaml
deployment:
  mode: monolithic    # OR "distributed"
  roles:
    ingest:  { replicas: 2, resources: {} }
    api:     { replicas: 2, resources: {} }
    worker:  { replicas: 1, resources: {} }   # MUST stay 1
    agent:   { enabled: false, … }            # runbook agent (opt-in)
    sre:     { enabled: true, replicas: 1, idleExitSec: 0, resources: … }  # v0.10.1282
```

**Monolithic** — `charts/coremetry/templates/deployment.yaml`
renders one Deployment, `COREMETRY_MODE` unset (= "all"). This
is unchanged from v0.5.x; in-place upgrades work.

**Distributed** —
`charts/coremetry/templates/deployment-distributed.yaml` renders
three Deployments (ingest / api / worker). Worker replicas locked
at 1 (leader-elected jobs). The stable `<release>` Service is
ALIASED to the api role in distributed mode so existing
ingress/route references keep working.

**sre role (v0.10.1282, AI SRE Faz 0a)** — `deployment.roles.sre.enabled`
(default **true**) appends a fourth Deployment `<fullname>-sre`
(`COREMETRY_MODE=sre`, `COREMETRY_SRE_IDLE_EXIT=idleExitSec`, default 0 =
never exit). It is always-on, leader-free (per-item Redis lock → replicas >1
are HA-safe), has **no Service** and **no OTLP ports**, and its readiness is
`/readyz` (the sre-only pod serves only `/livez`, `/readyz`, `/api/version` —
never `/api/health`). Same securityContext / SA / extras as the other roles.
api + worker get `COREMETRY_SRE_LAUNCHER=deployment|none` for the status
endpoint's banner. Both `COREMETRY_SRE_*` names are reserved for extraEnv in
distributed mode. Monolithic ignores the block (the all-pod drains
in-process). Why default on: the worker enqueues P1/P2 problems by default;
without a consumer the queue fills and the Problem page says "SRE rolü yok".

**opamp role (OpAMP dilim 1c)** — `deployment.roles.opamp.enabled` (default
false). Distributed: `<fullname>-opamp` Deployment (`COREMETRY_MODE=opamp`,
port 4320, no OTLP ports, readiness `/readyz`). Monolithic: the all-pod runs :4320
only with `COREMETRY_OPAMP_ENABLED=true` (opt-in, operator 2026-12-15); enabling
sets it and adds the containerPort + env. Both modes: `<fullname>-opamp`
Service (Route / Ingress target), `COREMETRY_POD_NAME` from the Downward API,
`terminationGracePeriodSeconds` (render fails unless ≥ `drainSpreadSeconds` + 20),
PDB `maxUnavailable: 1` when replicas > 1, own Route (`timeout`, `timeout-tunnel`
unverified until measured, no default host) or Ingress, never both. Service
affinity default None (ClientIP + NAT pins a fleet to one pod and defeats the
503 cap bounce). CI step "helm template (opamp)".

**When adding a chart resource that needs the api fleet:**
- Service / Ingress / Route → target `<release>` (alias). Works
  in both modes.
- HPA / NetworkPolicy → target `<release>-api` directly in
  distributed mode (already handled by hpa.yaml v0.6.2).
- Background-job depends-on → use `<release>-worker` (singleton).

### 4. Session affinity for MCP + SSE (v0.6.21)

MCP sessions and SSE streams hold pod-local in-memory state. A
re-routed reconnect loses the session.

`values.yaml`:
```yaml
service:
  sessionAffinity: ClientIP       # ClientIP | None
  sessionAffinityTimeoutSeconds: 10800   # 3h
```

`service.yaml` emits the affinity block on the stable + per-role
Services when not "None". When changing the chart to add a new
Service that serves MCP / SSE — mirror the same affinity block.

For external clients behind NAT (which collapses ClientIP), point
operators at the nginx-ingress sticky-cookie annotation block in
NOTES.txt (cookie-based stickiness survives NAT).

### 5. External ClickHouse / Redis — opt-out the bundled sub-chart

The chart bundles a single-pod ClickHouse + Redis for evaluation
installs. Banks point at their own clusters:

```yaml
clickhouse:
  enabled: false                              # disable bundled CH
  external:
    addr: "ch1:9000,ch2:9000,ch3:9000"        # seed list — driver round-robins
    database: "coremetry"
    username: "coremetry"

secrets:
  clickhousePassword: "..."                   # via Secret or existingSecret

redis:
  enabled: false
  external:
    url: "redis://redis.bank.internal:6379/0"
```

**When adding a new external-dep knob:**
- Mirror the `<dep>.enabled + <dep>.external.<addr/url/etc.>`
  pattern. Defaults match the bundled sub-chart's coordinates so
  flipping `enabled: false` and not setting external feels
  broken (intentional — surfaces misconfig at deploy time).
- Sensitive fields (passwords, API keys) MUST go through the
  Secret indirection — never inline in values.yaml.
- Use `secrets.existingSecret` so banks can manage credentials
  in their own secret management system without forking the
  chart.

### 6. Reset-schema hook — DESTRUCTIVE, pre-install only

```yaml
clickhouse:
  resetSchema: true
```

Triggers a pre-install Hook Job (`reset-schema-job.yaml`) that
runs `coremetry --reset-schema` against the configured CH database
+ exits. Drops the database + lets `chstore.New()` recreate it
at next boot. ALL ingested data is lost.

**Rules:**
- `resetSchema: false` MUST be the default. Always.
- Only useful on FIRST install. Document this in values.yaml
  AND on the hook job (already done — see existing comment).
- Banks using the chart for upgrades MUST set `resetSchema: false`
  explicitly to avoid an "operator typo wipes prod" scenario.
- NEVER add a similar "drop everything" hook for any other dep —
  CH is uniquely safe because the bundled CH is a fresh-install
  affordance, not a long-lived data store.

### 7. Route vs Ingress — pick one, not both

- **Ingress** (`ingress.enabled: true`) — vanilla k8s, NGINX-class
  controllers, optional TLS via cert-manager.
- **Route** (`route.enabled: true`) — OpenShift only, leverages
  cluster cert + the OpenShift router. Preferred on OCP because
  the router handles edge TLS automatically.

The chart MUST treat them as mutually exclusive. Both `enabled:
true` produces two paths competing for the same hostname. Add a
chart-render-time assertion if a future contributor mixes them.

**When extending the chart's external surface:**
- Add to BOTH the Ingress template AND the Route template (they
  expose the same Service).
- Test the rendered manifest with `helm template charts/coremetry
  --set ingress.enabled=true` and `--set route.enabled=true`.

### 8. Chart.yaml version vs appVersion

CI owns the published chart version: on every tag push,
`.github/workflows/release.yml` (job `helm`, step "Sync Chart
appVersion to git tag") rewrites both `version` and `appVersion` to
the tag, then `helm package` + `helm push` to
`oci://ghcr.io/<owner>/charts`. Every release therefore publishes a
chart whose version equals the app tag — don't hand-bump per chart
change, and don't decouple the two (docs/RELEASE-1.0.md).

The values committed in `Chart.yaml` only matter to a local
`helm install`/`helm template` from a checkout; keep the two fields
equal to each other and, when you touch them, equal to the latest
tag, so a checkout install doesn't pull a stale image.

### 9. Migration / upgrade safety

The Deployment selector changed in chart 0.1.3 (added
`app.kubernetes.io/component`) — selectors are IMMUTABLE post-
create. NOTES.txt + README document the `helm uninstall +
reinstall` path; PVC stays so CH data survives.

**When adding to selectors:**
- Don't. Use labels for new metadata. The selector is locked.
- If a future change ABSOLUTELY needs a new selector dimension,
  bump the chart MAJOR version AND document the uninstall +
  reinstall path in NOTES.txt the same way 0.1.3 did.

### 10. Helm-render smoke test before tagging

```
helm lint charts/coremetry
helm template charts/coremetry > /tmp/mono.yaml
helm template charts/coremetry --set deployment.mode=distributed --set secrets.jwtSecret=render-smoke-only > /tmp/dist.yaml
helm template charts/coremetry --set clickhouse.resetSchema=true | grep -A 5 "kind: Job"
helm template charts/coremetry --set global.imageRegistry=my.registry.internal | grep "image:"
```

All five should exit 0. The distributed render needs
`secrets.jwtSecret` (or `secrets.existingSecret`): distributed mode,
`replicaCount>1` and `autoscaling.enabled` all trip the chart's
shared-JWT-key guard (`templates/secret.yaml`, v0.8.343), so
`helm template` fails without it. `render-smoke-only` is a throwaway
value for the render — never a real key.
Spot-check that:
- Distributed mode produces the role Deployments
  (`<fullname>-ingest` / `-api` / `-worker`, plus `-sre` while
  `deployment.roles.sre.enabled` — v0.10.1282; re-render with
  `--set deployment.roles.sre.enabled=false` and confirm `-sre` is gone and
  api/worker carry `COREMETRY_SRE_LAUNCHER=none`) + 5 coremetry Services
  (no Service for sre)
  (the stable alias→api, one per role, and the always-rendered
  `-ingest-headless` from v0.8.171). The raw totals are higher
  because the bundled OTel Collector, Redis and ClickHouse render too
  (charts/coremetry/docs/openshift-distributed.md §9).
- Reset-schema hook only renders when explicitly set.
- Air-gapped registry override rewrites EVERY image reference.

## Anti-patterns

- **Hardcoded `runAsUser: 1000` (or any specific UID).** Breaks
  restricted-v2 SCC. The container is non-root by design (USER
  65532 in Dockerfile), but the SCC picks its own range. Let it.
- **Adding a `hostNetwork`, `hostPath`, `hostPID`, or
  `privileged` field.** Restricted-v2 rejects all four.
- **Inlining secrets in values.yaml.** Always go through
  `secrets.<name>` + the Secret template OR
  `secrets.existingSecret` (bank-managed). README's "production
  install" example sets `secrets.jwtSecret="$(openssl rand -hex
  32)"` as the demo path — that's a CLI override, not the
  default.
- **`securityContext.runAsNonRoot: false`.** SCC rejects on
  OpenShift; not needed elsewhere either (the binary doesn't
  need root).
- **Adding `priorityClassName` without a fallback.** Banks
  running custom PriorityClass schemes will fail admission if
  the chart pins a name that doesn't exist in their cluster.
  Make it `priorityClassName: "{{ .Values.priorityClassName }}"`
  with a `default: ""` (empty → no priority class).
- **Reading from `.Capabilities.KubeVersion` for feature gating.**
  Operators run k8s 1.19+ for OpenShift 4.x compatibility; new-
  feature dependencies should fall back to working manifests on
  the floor version, not error out via Capabilities checks.
- **Cluster-scoped resources (ClusterRole / ClusterRoleBinding /
  PSP) without an explicit opt-out.** Some banks deploy multiple
  Coremetry instances per cluster; cluster-scoped resources
  collide. Use `Role` + `RoleBinding` per namespace; gate any
  truly-cluster-scoped resource on a value `cluster.enabled:
  false` default.

## Hard-constraint reminders

- **Single-binary contract.** Even in distributed mode, all three
  Deployments run the SAME image. Don't fork the chart to deploy
  different images per role.
- **No multi-tenant.** Coremetry stays single-tenant per install.
  Don't add chart values that look like multi-tenancy
  (`tenants:` lists, per-tenant CH databases). The pitch
  depends on this.
- **Audit-verify-context.** When a chart bug report comes in,
  read ±10 lines around the suspected template fragment before
  recommending a fix. External Helm-chart linters frequently
  flag intentional patterns as warnings.

## Historical incidents — read these before guessing

- **chart 0.1.3** — Deployment selector adopted ClickHouse /
  Redis pods because the selector lacked `app.kubernetes.io/
  component`. Service routed traffic to the wrong pods, traces
  silently dropped. Selector is immutable post-create — fix
  required uninstall + reinstall + new chart-major.
- **v0.5.388 / v0.5.424** — cluster topology probe timed out
  on busy CH at the 3s default; misconfig banner false-fired.
  Bumped to 8s in the chart's connection probe config.
- **v0.5.428 / v0.5.439** — added cluster-probe cache + stale
  fallback so a transient timeout doesn't blink the topology
  banner red.
- **v0.6.2** — Helm chart `deployment.mode: monolithic |
  distributed` toggle shipped. Stable Service aliases the api
  role in distributed mode so ingress/route don't change shape.
- **v0.6.21** — `service.sessionAffinity: ClientIP` default
  added because MCP/SSE sessions are pod-local. NOTES.txt
  cookie-based ingress example for NAT'd external clients.

## Don't

- **Don't add `Chart.lock` to `.gitignore`.** Chart deps lock
  reproducibility — commit it.
- **Don't `helm package` from a dirty working tree.** The chart
  push to GHCR is the canonical artifact; an uncommitted change
  becomes invisible after the tag.
- **Don't introduce sub-charts via the dependencies path.**
  Banks must mirror EVERY image; sub-chart dependencies obscure
  this and break air-gapped installs. Bundle the manifests
  inline.

## Pitfall rule (CLAUDE.md'den taşındı, 2026-11-05)

- Coremetry Deployment keeps `maxUnavailable: 0` or the OTel collector wedges on rollout ("zero addresses"); pre-fix: restart collector.
