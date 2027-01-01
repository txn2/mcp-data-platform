---
description: Deploy mcp-data-platform in development and production environments using Docker Compose or plain Kubernetes manifests.
---

# Deployment Guide

This guide covers deploying mcp-data-platform in various environments, from local development to production Kubernetes clusters.

---

## Deployment Options

| Environment | Best For | Complexity |
|-------------|----------|------------|
| **Docker Compose** | Development, small teams, testing | Low |
| **Kubernetes (plain manifests)** | Production, multi-user, enterprise | Medium |

---

## Docker Compose (Development/Small Teams)

A complete full-stack deployment including Trino, mcp-data-platform, Keycloak, and PostgreSQL. The platform keeps its own data catalog in PostgreSQL, so no separate metadata service is deployed.

### Prerequisites

- Docker 24.0+
- Docker Compose 2.20+
- 8GB RAM minimum
- 20GB free disk space

### Full-Stack Example

Create a `docker-compose.yml`:

```yaml
services:
  # PostgreSQL for metadata storage, with pgvector (the platform's migrations
  # create the vector extension)
  postgres:
    image: pgvector/pgvector:pg16@sha256:7b822b0aac60967beb1ea5e576b8602c94c300a157d187f385ae3e0da199b90a
    environment:
      POSTGRES_USER: postgres
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD:-postgres}
      POSTGRES_MULTIPLE_DATABASES: keycloak,audit
    volumes:
      - postgres_data:/var/lib/postgresql/data
      - ./init-multiple-dbs.sh:/docker-entrypoint-initdb.d/init-multiple-dbs.sh
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U postgres"]
      interval: 10s
      timeout: 5s
      retries: 5

  # Keycloak for authentication
  keycloak:
    image: quay.io/keycloak/keycloak:26.7.5@sha256:37dbaf6f0722c9ec246335f36e1ef8b2e6cb960f7c27e0d8c615121a3d475a85
    command: start-dev --import-realm
    environment:
      KC_DB: postgres
      KC_DB_URL: jdbc:postgresql://postgres:5432/keycloak
      KC_DB_USERNAME: postgres
      KC_DB_PASSWORD: ${POSTGRES_PASSWORD:-postgres}
      KC_BOOTSTRAP_ADMIN_USERNAME: admin
      KC_BOOTSTRAP_ADMIN_PASSWORD: ${KEYCLOAK_ADMIN_PASSWORD:-admin}
    volumes:
      - ./keycloak-realm.json:/opt/keycloak/data/import/realm.json
    ports:
      - "8180:8080"
    depends_on:
      postgres:
        condition: service_healthy

  # Trino for SQL queries
  trino:
    image: trinodb/trino:453@sha256:86f7a156aeeca1dda3a1ba1e97474913d10c75f8fb7cda0da1d29a52b5731e0c
    ports:
      - "8081:8080"
    volumes:
      - ./trino-catalog:/etc/trino/catalog
    healthcheck:
      test: ["CMD", "curl", "-f", "http://localhost:8080/v1/info"]
      interval: 10s
      timeout: 5s
      retries: 10

  # MCP Data Platform
  mcp-data-platform:
    image: ghcr.io/txn2/mcp-data-platform:latest
    environment:
      DATABASE_URL: postgres://postgres:${POSTGRES_PASSWORD:-postgres}@postgres:5432/audit
      OAUTH_SIGNING_KEY: ${OAUTH_SIGNING_KEY}
      KEYCLOAK_CLIENT_SECRET: ${KEYCLOAK_CLIENT_SECRET}
    volumes:
      - ./platform.yaml:/etc/mcp/platform.yaml:ro
    command: ["--config", "/etc/mcp/platform.yaml", "--transport", "http", "--address", ":8080"]
    ports:
      - "8080:8080"
    depends_on:
      postgres:
        condition: service_healthy
      trino:
        condition: service_healthy
      keycloak:
        condition: service_started

volumes:
  postgres_data:
```

### Platform Configuration

Create `platform.yaml`:

```yaml
server:
  name: mcp-data-platform
  transport: http
  address: ":8080"

toolkits:
  trino:
    enabled: true
    instances:
      primary:
        host: trino
        port: 8080
        user: trino
        catalog: memory
        ssl: false
    default: primary

oauth:
  enabled: true
  issuer: "http://localhost:8080"
  signing_key: ${OAUTH_SIGNING_KEY}
  clients:
    - id: "claude-desktop"
      secret: "claude-secret"
      redirect_uris:
        - "http://localhost"
        - "http://127.0.0.1"
  upstream:
    issuer: "http://keycloak:8080/realms/mcp"
    client_id: "mcp-data-platform"
    client_secret: ${KEYCLOAK_CLIENT_SECRET}
    redirect_uri: "http://localhost:8080/oauth/callback"

personas:
  analyst:
    display_name: "Data Analyst"
    roles: ["analyst"]
    tools:
      allow: ["*"]
      deny: ["*_delete_*"]
    connections:
      allow: ["*"]
  admin:
    display_name: "Administrator"
    roles: ["admin"]
    tools:
      allow: ["*"]
    connections:
      allow: ["*"]

enrichment:
  trino_semantic_enrichment: true
  column_context_filtering: true   # Only enrich columns referenced in SQL (default: true)

audit:
  enabled: true
  log_tool_calls: true

database:
  dsn: ${DATABASE_URL}
```

### Start the Stack

```bash
# Generate secrets
export POSTGRES_PASSWORD=$(openssl rand -base64 32)
export OAUTH_SIGNING_KEY=$(openssl rand -base64 32)
export KEYCLOAK_CLIENT_SECRET=$(openssl rand -base64 32)

# Start all services
docker compose up -d

# Wait for services to be healthy
docker compose ps

# View logs
docker compose logs -f mcp-data-platform
```

### Local Development Workflow

For rapid iteration during development:

```bash
# Start dependencies only
docker compose up -d postgres trino keycloak

# Run mcp-data-platform locally
go run ./cmd/mcp-data-platform --config platform.yaml --transport http --address :8080
```

---

## Kubernetes (Production)

Production deployment is plain Kubernetes manifests applied with `kubectl`.
This repository ships no Helm chart and no operator, and the observability
manifests under
[`deployments/observability/`](https://github.com/txn2/mcp-data-platform/tree/main/deployments/observability)
follow the same shape. The manifests below are complete as written: save them
into a directory, change the image tag, host names, and resource figures, and
apply the directory.

### Prerequisites

- Kubernetes 1.28+
- `kubectl` configured for the target cluster
- TLS certificates for the ingress (cert-manager recommended)
- PostgreSQL 16 or 17 reachable from the cluster, with the `pgvector`
  extension available. It backs audit, portal, knowledge, memory, and the
  OAuth/PKCE state that multi-replica deployments share. Both majors are
  covered by the migration gate on every change (`make migrate-check` applies
  the full set to each), so an upgrade between them needs nothing from this
  platform beyond the usual PostgreSQL upgrade procedure

### Namespace and secrets

```bash
kubectl create namespace mcp-data-platform

# Use external-secrets, sealed-secrets, or a secrets manager in production.
kubectl create secret generic mcp-data-platform-secrets \
  --namespace mcp-data-platform \
  --from-literal=oauth-signing-key="$OAUTH_SIGNING_KEY" \
  --from-literal=keycloak-client-secret="$KEYCLOAK_CLIENT_SECRET" \
  --from-literal=encryption-key="$ENCRYPTION_KEY" \
  --from-literal=database-url="$DATABASE_URL"
```

`ENCRYPTION_KEY` is 32 bytes of key material (64 hex characters, 44-character
base64, or 32 raw bytes) and encrypts stored connection credentials, gateway
OAuth tokens, PKCE state and a form's sensitive fields at rest. Without it the
platform logs a warning at startup and stores those values in plaintext, and a
form that declares a sensitive field is not shown.

To rotate it, make the new key `ENCRYPTION_KEY` and set the old one in
`ENCRYPTION_KEY_PREVIOUS` (comma-separated for more than one). Every value is
written with the current key; a stored value the current key does not open is
opened with each previous key in turn, so nothing written before the rotation
becomes unreadable. Keep a previous key for as long as values written under it
are stored.

### ServiceAccount

```yaml
apiVersion: v1
kind: ServiceAccount
metadata:
  name: mcp-data-platform
  namespace: mcp-data-platform
  labels:
    app.kubernetes.io/name: mcp-data-platform
# The platform never calls the Kubernetes API; do not mount a token for it.
automountServiceAccountToken: false
```

### ConfigMap

The platform reads its YAML from a file and expands `${VAR}` from the process
environment, so credentials stay in the Secret and never enter the ConfigMap.
The full schema is in the [Configuration reference](configuration.md).

```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: mcp-data-platform-config
  namespace: mcp-data-platform
  labels:
    app.kubernetes.io/name: mcp-data-platform
data:
  platform.yaml: |
    server:
      name: mcp-data-platform
      transport: http
      address: ":8080"
      tls:
        enabled: false   # TLS terminates at the ingress

    database:
      dsn: ${DATABASE_URL}

    toolkits:
      trino:
        enabled: true
        instances:
          primary:
            host: trino.trino
            port: 8080
            user: mcp-platform
            catalog: hive
            ssl: false
        default: primary

    enrichment:
      trino_semantic_enrichment: true
      column_context_filtering: true   # Only enrich columns referenced in SQL (default: true)

    oauth:
      enabled: true
      issuer: "https://mcp.example.com"
      signing_key: ${OAUTH_SIGNING_KEY}
      # MCP clients either pre-register under `clients:` or register
      # themselves through DCR; a deployment with neither admits no client.
      # Constrain the redirect URIs a self-registering client may claim.
      dcr:
        enabled: true
        allowed_redirect_patterns:
          - "https://claude\\.ai/api/mcp/auth_callback"
          - "http://localhost:[0-9]+/callback"
          - "http://127\\.0\\.0\\.1:[0-9]+/callback"
      upstream:
        issuer: "https://auth.example.com/realms/mcp"
        client_id: "mcp-data-platform"
        client_secret: ${KEYCLOAK_CLIENT_SECRET}
        redirect_uri: "https://mcp.example.com/oauth/callback"

    personas:
      analyst:
        display_name: "Data Analyst"
        roles: ["analyst"]
        tools:
          allow: ["*"]
          deny: ["*_delete_*"]
        connections:
          allow: ["*"]
      admin:
        display_name: "Administrator"
        roles: ["admin"]
        tools:
          allow: ["*"]
        connections:
          allow: ["*"]

    audit:
      enabled: true
      log_tool_calls: true
```

A ConfigMap change does not restart the pods on its own. Roll them after
editing it:

```bash
kubectl rollout restart deployment/mcp-data-platform -n mcp-data-platform
```

### Deployment

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: mcp-data-platform
  namespace: mcp-data-platform
  labels:
    app.kubernetes.io/name: mcp-data-platform
spec:
  replicas: 2
  strategy:
    type: RollingUpdate
    rollingUpdate:
      maxSurge: 1
      maxUnavailable: 0
  selector:
    matchLabels:
      app.kubernetes.io/name: mcp-data-platform
  template:
    metadata:
      labels:
        app.kubernetes.io/name: mcp-data-platform
      annotations:
        prometheus.io/scrape: "true"
        prometheus.io/port: "9090"
        prometheus.io/path: "/metrics"
    spec:
      serviceAccountName: mcp-data-platform
      automountServiceAccountToken: false
      # Defaults total ~40s (2s pre-shutdown + 25s drain + 10s lifecycle stop
      # + a few seconds of close). See the Tuning and Scaling guide.
      terminationGracePeriodSeconds: 60
      securityContext:
        runAsNonRoot: true
        runAsUser: 1000
        runAsGroup: 1000
        fsGroup: 1000
        seccompProfile:
          type: RuntimeDefault
      affinity:
        podAntiAffinity:
          preferredDuringSchedulingIgnoredDuringExecution:
            - weight: 100
              podAffinityTerm:
                labelSelector:
                  matchLabels:
                    app.kubernetes.io/name: mcp-data-platform
                topologyKey: kubernetes.io/hostname
      containers:
        - name: mcp-data-platform
          image: ghcr.io/txn2/mcp-data-platform:v1.120.0
          imagePullPolicy: IfNotPresent
          args:
            - --config
            - /etc/mcp-data-platform/platform.yaml
            - --transport
            - http
            - --address
            - :8080
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop:
                - ALL
          ports:
            - name: http
              containerPort: 8080
              protocol: TCP
            - name: metrics
              containerPort: 9090
              protocol: TCP
          env:
            # The Go runtime is not cgroup-aware; match it to the limits below.
            - name: GOMEMLIMIT
              value: "450MiB"   # ~90% of limits.memory
            - name: GOMAXPROCS
              value: "1"        # limits.cpu rounded up
            - name: LOG_LEVEL
              value: "info"
            - name: OTEL_METRICS_ENABLED
              value: "true"
            - name: OTEL_METRICS_ADDR
              value: ":9090"
            - name: OAUTH_SIGNING_KEY
              valueFrom:
                secretKeyRef:
                  name: mcp-data-platform-secrets
                  key: oauth-signing-key
            - name: KEYCLOAK_CLIENT_SECRET
              valueFrom:
                secretKeyRef:
                  name: mcp-data-platform-secrets
                  key: keycloak-client-secret
            - name: ENCRYPTION_KEY
              valueFrom:
                secretKeyRef:
                  name: mcp-data-platform-secrets
                  key: encryption-key
            - name: DATABASE_URL
              valueFrom:
                secretKeyRef:
                  name: mcp-data-platform-secrets
                  key: database-url
          # A new release changes the database before it answers, for minutes on a
          # large one. The other probes begin once this one has passed.
          startupProbe:
            httpGet:
              path: /healthz
              port: http
            periodSeconds: 10
            timeoutSeconds: 3
            failureThreshold: 360
          readinessProbe:
            httpGet:
              path: /readyz
              port: http
            initialDelaySeconds: 5
            periodSeconds: 10
            timeoutSeconds: 3
          livenessProbe:
            httpGet:
              path: /healthz
              port: http
            initialDelaySeconds: 10
            periodSeconds: 30
            timeoutSeconds: 3
          resources:
            requests:
              cpu: 100m
              memory: 128Mi
            limits:
              cpu: 1000m
              memory: 512Mi
          volumeMounts:
            - name: config
              mountPath: /etc/mcp-data-platform
              readOnly: true
            - name: tmp
              mountPath: /tmp
        # The headless Chrome every thumbnail is drawn in. See "Thumbnail
        # renderer" below.
        - name: renderer
          image: chromedp/headless-shell@sha256:2d349b544a1ea6b5b5fd7c0fe99215ff662339c57407ee2e8c0a11af93516b04
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop:
                - ALL
          resources:
            requests:
              cpu: 100m
              memory: 256Mi
            limits:
              cpu: 1000m
              memory: 1Gi
          volumeMounts:
            - name: renderer-tmp
              mountPath: /tmp
            - name: renderer-shm
              mountPath: /dev/shm
      volumes:
        - name: config
          configMap:
            name: mcp-data-platform-config
        - name: tmp
          emptyDir: {}
        - name: renderer-tmp
          emptyDir: {}
        - name: renderer-shm
          emptyDir:
            medium: Memory
            sizeLimit: 256Mi
```

`/readyz` reports `draining` (503) as soon as SIGTERM arrives, so the load
balancer stops routing to a terminating pod before the drain begins, and
`database_pool_starved` (503) when the replica's database pool has handed out
no connection for 30 seconds
([Observability](observability.md#authentication-configuration-and-platform-state));
`/healthz` stays 200 for as long as the process is alive. Size the probe and
resource figures from the
[Tuning and Scaling guide](../reference/tuning-and-scaling.md), which covers
`GOMEMLIMIT`/`GOMAXPROCS` selection, the four-stage shutdown budget, and
measured per-replica throughput.

### Thumbnail renderer

The platform draws every asset, resource and collection thumbnail in a headless Chrome (`chromedp/headless-shell`) that runs as a second container in the platform's pod, shown in the manifest above. It needs no Service, no port and no configuration: the platform reaches it on `127.0.0.1:9222`, which is the default for [`thumbnails.renderer_url`](configuration.md#thumbnails).

The renderer never reaches the platform or anything else. The platform opens each tile's page over the DevTools protocol and answers every request the page makes itself: its own documents and the viewer's files in-process, and a public URL a document names (an image on a CDN, a module on esm.sh) by fetching it through the same guard the util connection uses, which refuses private, loopback and link-local addresses. Every page runs in its own browser context whose proxy is a dead address, and the constructors a page could open a socket with (WebSocket, WebTransport, WebRTC) are removed before the document runs. A document that names an address inside the cluster is drawn without it.

**Sizing.** The renderer's `1Gi` limit in the manifest holds for the documents people store, attachments included, because what reaches it is bounded: a raster image (PNG, JPEG, GIF, WebP, BMP) larger than a tile is decoded and reduced to the tile's size by the platform before the page is drawn, so Chrome never decodes a photograph at its natural size; a document is read only up to [`thumbnails.max_source_bytes`](configuration.md#thumbnails) (`large_source_bytes` for PDF, CSV and TSV, of which a PDF's first page and a table's first rows are drawn). The reduction is held by the platform's container, one image at a time per replica, and is at most 96 MiB decoded; an image whose header declares more than that (about 24 megapixels of 8-bit color) is recorded as not drawable with its size named, and keeps its icon. With the worker drawing one document at a time (`thumbnails.concurrency: 1`, the default), a document whose render takes the renderer down is recorded as not drawable on that attempt instead of being tried again, so one file cannot stop every tile on the replica repeatedly; with a higher concurrency the document cannot be told from the others in the renderer and is held and retried up to `max_attempts`.

Without the container the platform starts and serves normally; tiles keep their content-type icons, and the platform logs once that no renderer answers and again when one does. Set `thumbnails.enabled: false` to stop it looking. Chrome needs a writable `/tmp` and a shared-memory volume, which is why the manifest mounts both on a read-only root filesystem. The pod's `runAsUser: 1000` applies to it as well; the image runs unprivileged.

### Service

```yaml
apiVersion: v1
kind: Service
metadata:
  name: mcp-data-platform
  namespace: mcp-data-platform
  labels:
    app.kubernetes.io/name: mcp-data-platform
spec:
  type: ClusterIP
  selector:
    app.kubernetes.io/name: mcp-data-platform
  ports:
    - name: http
      port: 8080
      targetPort: http
      protocol: TCP
    - name: metrics
      port: 9090
      targetPort: metrics
      protocol: TCP
```

### Ingress

```yaml
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: mcp-data-platform
  namespace: mcp-data-platform
  labels:
    app.kubernetes.io/name: mcp-data-platform
  annotations:
    cert-manager.io/cluster-issuer: letsencrypt-prod
    nginx.ingress.kubernetes.io/proxy-body-size: "10m"
    # SSE and streamable HTTP hold the response open; a short read timeout
    # cuts live MCP sessions.
    nginx.ingress.kubernetes.io/proxy-read-timeout: "3600"
spec:
  ingressClassName: nginx
  tls:
    - secretName: mcp-data-platform-tls
      hosts:
        - mcp.example.com
  rules:
    - host: mcp.example.com
      http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: mcp-data-platform
                port:
                  name: http
```

The metrics port is deliberately not routed through the ingress. It carries no
authentication of its own, and keeping it cluster-internal is what makes that
acceptable; see [Observability](observability.md).

### HorizontalPodAutoscaler

```yaml
apiVersion: autoscaling/v2
kind: HorizontalPodAutoscaler
metadata:
  name: mcp-data-platform
  namespace: mcp-data-platform
spec:
  scaleTargetRef:
    apiVersion: apps/v1
    kind: Deployment
    name: mcp-data-platform
  minReplicas: 2
  maxReplicas: 10
  metrics:
    - type: Resource
      resource:
        name: cpu
        target:
          type: Utilization
          averageUtilization: 70
```

CPU-driven autoscaling is only meaningful once `GOMAXPROCS` matches the CPU
limit; without it the runtime sizes itself from the node's core count and the
utilization figure is not comparable across nodes.

### PodDisruptionBudget

```yaml
apiVersion: policy/v1
kind: PodDisruptionBudget
metadata:
  name: mcp-data-platform
  namespace: mcp-data-platform
spec:
  minAvailable: 1
  selector:
    matchLabels:
      app.kubernetes.io/name: mcp-data-platform
```

### Apply

```bash
kubectl apply -f ./manifests -n mcp-data-platform

kubectl rollout status deployment/mcp-data-platform -n mcp-data-platform
kubectl get pods,hpa -n mcp-data-platform
```

### Split deployment: portal and script workers

Every replica of the deployment above serves traffic, executes queued
[managed scripts](../scripts/running.md), and turns their due schedules into
runs. That is the right shape until scripts start doing real work: the Starlark interpreter has no hard per-script memory
cap, so a heavy script pushes on the memory of a pod that agents are
also talking to, and execution capacity is tied to serving capacity even though
the two scale on different signals.

Splitting them changes one configuration key and adds one Deployment. Both use
the same image and the same ConfigMap; nothing else about the platform differs
between them. Schedules follow the worker: the serving pods still accept a
schedule being set, and the worker pods are what fire it, so a split deployment
with no worker replicas running stores schedules that nothing materializes.

Make the switch an environment variable in the shared ConfigMap, so each
deployment sets its own value:

```yaml
# In the ConfigMap's platform.yaml, alongside the other blocks.
scripts:
  worker:
    # Serving pods set SCRIPTS_WORKER_ENABLED=false; worker pods set it true.
    # Unset means enabled, which keeps the single-binary deployment unchanged.
    enabled: ${SCRIPTS_WORKER_ENABLED:-true}
```

Then add the variable to the serving Deployment's container `env`:

```yaml
            - name: SCRIPTS_WORKER_ENABLED
              value: "false"
```

And apply a second Deployment for the workers. It is the serving manifest with
four changes: the name and labels, `SCRIPTS_WORKER_ENABLED=true`, more memory
(a run holds its result set in the interpreter's heap), and no HPA, Service, or
Ingress. It is the same binary and still starts the HTTP listener, so its
health and metrics endpoints work as they do everywhere else; it takes its work
from the database queue rather than from a request, so nothing needs to route
to it.

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: mcp-data-platform-scripts
  namespace: mcp-data-platform
  labels:
    app.kubernetes.io/name: mcp-data-platform
    app.kubernetes.io/component: script-worker
spec:
  # Each replica admits runs while its memory and CPU have headroom
  # (scripts.worker.concurrency: adaptive), so replicas add capacity and
  # availability rather than being the whole of either.
  replicas: 2
  strategy:
    type: RollingUpdate
    rollingUpdate:
      maxSurge: 1
      maxUnavailable: 0
  selector:
    matchLabels:
      app.kubernetes.io/name: mcp-data-platform
      app.kubernetes.io/component: script-worker
  template:
    metadata:
      labels:
        app.kubernetes.io/name: mcp-data-platform
        app.kubernetes.io/component: script-worker
      annotations:
        prometheus.io/scrape: "true"
        prometheus.io/port: "9090"
        prometheus.io/path: "/metrics"
    spec:
      serviceAccountName: mcp-data-platform
      automountServiceAccountToken: false
      terminationGracePeriodSeconds: 60
      securityContext:
        runAsNonRoot: true
        runAsUser: 1000
        runAsGroup: 1000
        fsGroup: 1000
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: mcp-data-platform
          image: ghcr.io/txn2/mcp-data-platform:v1.120.0
          imagePullPolicy: IfNotPresent
          args:
            - --config
            - /etc/mcp-data-platform/platform.yaml
            - --transport
            - http
            - --address
            - :8080
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop:
                - ALL
          ports:
            - name: http
              containerPort: 8080
              protocol: TCP
            - name: metrics
              containerPort: 9090
              protocol: TCP
          env:
            - name: SCRIPTS_WORKER_ENABLED
              value: "true"
            # A script's result set lives in the interpreter's heap, which has
            # no hard cap, so give the worker room and tell the Go runtime
            # where the ceiling is. GOMEMLIMIT is what makes the collector work
            # against the limit instead of discovering it.
            - name: GOMEMLIMIT
              value: "900MiB"   # ~90% of limits.memory
            - name: GOMAXPROCS
              value: "1"
            - name: LOG_LEVEL
              value: "info"
            - name: OTEL_METRICS_ENABLED
              value: "true"
            - name: OTEL_METRICS_ADDR
              value: ":9090"
            - name: OAUTH_SIGNING_KEY
              valueFrom:
                secretKeyRef:
                  name: mcp-data-platform-secrets
                  key: oauth-signing-key
            - name: KEYCLOAK_CLIENT_SECRET
              valueFrom:
                secretKeyRef:
                  name: mcp-data-platform-secrets
                  key: keycloak-client-secret
            - name: ENCRYPTION_KEY
              valueFrom:
                secretKeyRef:
                  name: mcp-data-platform-secrets
                  key: encryption-key
            - name: DATABASE_URL
              valueFrom:
                secretKeyRef:
                  name: mcp-data-platform-secrets
                  key: database-url
          # A new release changes the database before it answers, for minutes on a
          # large one. The other probes begin once this one has passed.
          startupProbe:
            httpGet:
              path: /healthz
              port: http
            periodSeconds: 10
            timeoutSeconds: 3
            failureThreshold: 360
          readinessProbe:
            httpGet:
              path: /readyz
              port: http
            initialDelaySeconds: 5
            periodSeconds: 10
            timeoutSeconds: 3
          livenessProbe:
            httpGet:
              path: /healthz
              port: http
            initialDelaySeconds: 10
            periodSeconds: 30
            timeoutSeconds: 3
          resources:
            requests:
              cpu: 200m
              memory: 256Mi
            limits:
              cpu: 1000m
              memory: 1Gi
          volumeMounts:
            - name: config
              mountPath: /etc/mcp-data-platform
              readOnly: true
            - name: tmp
              mountPath: /tmp
      volumes:
        - name: config
          configMap:
            name: mcp-data-platform-config
        - name: tmp
          emptyDir: {}
```

Capacity, briefly. A worker admits runs while its memory and CPU are under
their thresholds (`scripts.worker.concurrency: adaptive`, the default; see
[how many runs a replica executes](../scripts/running.md#how-many-runs-a-replica-executes-at-once)),
so a replica whose runs mostly wait on Trino and upstream APIs executes many at
once, and the container's memory limit and CPU request are what size it. The
signal to add replicas is `script_run_queue_wait_seconds` rising while
`script_run_admission_refusals_total` counts `memory` or `cpu`; refusals by
`ceiling` mean `max_concurrency` binds before the pod does. Memory is the figure
to set from measurement: give a worker room for the largest result sets its
scripts hold at once plus headroom, keep `GOMEMLIMIT` at about 90% of the
limit (the platform sets it there itself when the deployment does not, #1871),
and remember that the per-query result caps (`max_query_rows` and the
byte cap) are what bound one run's share of it.

The worker pods still expose `/healthz`, `/readyz`, and `/metrics`, which is what
the probes and the Prometheus scrape above use. Rolling them is safe at any
time: a draining worker stops claiming immediately, finishes the run it holds if
the grace period allows, and otherwise releases it back onto the queue for
another replica to pick up at once.

---

## Production Checklist

### Security

- [ ] TLS enabled for all external endpoints
- [ ] Secrets stored in external secrets manager (Vault, AWS Secrets Manager)
- [ ] Network policies restrict pod-to-pod communication
- [ ] Pod security context configured (non-root, read-only filesystem)
- [ ] Resource limits set for all containers
- [ ] OIDC configured with production identity provider
- [ ] API keys rotated regularly

### High Availability

- [ ] Multiple replicas deployed (minimum 2)
- [ ] PodDisruptionBudget configured
- [ ] Anti-affinity rules spread pods across nodes
- [ ] Health checks configured for liveness and readiness
- [ ] HPA configured for automatic scaling

### Monitoring

- [ ] Prometheus metrics enabled and scraped
- [ ] Grafana dashboards deployed
- [ ] Alerting rules configured
- [ ] Log aggregation set up (ELK, Loki)
- [ ] Distributed tracing enabled (Jaeger, Zipkin)

### Operations

- [ ] Backup strategy for PostgreSQL audit logs
- [ ] Disaster recovery plan documented
- [ ] Runbooks for common issues
- [ ] On-call rotation established

### MCP gateway (if enabled)

The [gateway toolkit](gateway.md) (kind `mcp`) has additional production
requirements:

- [ ] **`ENCRYPTION_KEY` is set** (32 bytes of key material; accepted
      as 64 hex characters, 44-character base64, or 32 raw bytes).
      Required for at-rest encryption of stored credentials, OAuth
      access and refresh tokens (`gateway_oauth_tokens`), and PKCE
      state (`oauth_pkce_states.code_verifier`). Without it the
      platform logs a warning and stores those values in plaintext —
      not acceptable in production.
- [ ] **PostgreSQL is reachable from every replica** and shared.
      Multi-replica deployments rely on the Postgres-backed PKCE state
      store so an `oauth-start` on replica A and the redirect callback
      on replica B can find each other. The platform automatically
      uses Postgres when `database.dsn` is set.
- [ ] **OAuth callback path** (`/api/v1/admin/oauth/callback`) is
      reachable on the public-facing URL of the platform. The upstream
      OAuth provider redirects the operator's browser here after
      sign-in; the path is intentionally public (state token
      authenticates the callback) and must be allowed through any
      reverse-proxy auth.
- [ ] **External Client App / OAuth client registration on each
      upstream** lists the platform's `/api/v1/admin/oauth/callback`
      URL as an allowed redirect URI. Required for `authorization_code`
      grants (e.g. Salesforce Hosted MCP).
- [ ] **`ENCRYPTION_KEY` rotation plan**. Rotating the key invalidates
      every encrypted value in `connection_instances`, `gateway_oauth_tokens`,
      and `oauth_pkce_states` — gateway connections will lose their
      stored credentials and authorization_code connections will need
      to be re-Connected through the portal. Plan accordingly.

---

## Upgrades and connected agents

The platform ships frequently, and each upgrade can change the tool contract (new
tools, new parameters, updated descriptions). How a connected agent picks up the new
contract depends on its client, because MCP delivers a changed tool list in-band only
on a live session; a binary upgrade is a new process, so the agent must reconnect to
re-handshake (`initialize` + `tools/list`) against the new build.

### What the server does on shutdown

On `SIGTERM` (a rolling deploy), the server:

1. Marks readiness draining so the load balancer stops routing new connections, then
   waits `server.shutdown.pre_shutdown_delay` for deregistration.
2. Ends the streams of open portal pages (#3601), so that they do not hold the drain.
   Each page connects to another replica by itself, at a moment of its own within 8
   seconds.
3. Drains in-flight HTTP requests and, beside them, the managed-script runs
   executing on this replica, which stops claiming new ones at the signal and lets
   those finish inside the same grace period (#2058). After a short settle it
   **closes live MCP sessions**. Long-lived SSE and streamable-HTTP streams never go idle on their own,
   so until the session is closed the agent stays on the old build. Closing it drops
   the stream so the client reconnects to a new pod and re-fetches the tool list. The
   close is graceful: an idle session drops immediately, a session with an in-flight
   tool call is allowed to finish, bounded by the grace period (after which process
   exit drops what remains). The in-process sessions a script run, the REST
   gateway shim and the admin console call tools through are left open: they have
   no client to reconnect, and closing one ends the work it is carrying.

Relevant settings under `server.shutdown` are `pre_shutdown_delay` and
`grace_period`; size them so the full sequence fits inside the pod's
`terminationGracePeriodSeconds`.

### Live updates of the portal

An open portal page holds one request, `GET /api/v1/portal/live`, on which the server
says that something is new (#3601): server-sent events, on the same port as the rest,
that carry a kind and an id and no text. The page then reads what changed through the
routes it always used. Several tabs of a browser share one stream. A change made on
one replica reaches the pages of the others through PostgreSQL `LISTEN`/`NOTIFY`, on
the channel `portal_live`, so nothing has to route a person to one replica.

What a proxy in front of the platform has to do:

- Pass a response on as it comes. The route answers with `X-Accel-Buffering: no`,
  which nginx follows; another proxy that buffers whole responses has to be told not
  to for this path.
- Keep a connection open for longer than 15 seconds without data, which is how often
  the stream sends a sign of life.

Where a stream does not get through, nothing breaks: the page says that live updates
are interrupted and reads what is new at its usual intervals, 20 seconds for a
discussion and 60 for the Inbox.

A stream ends when its session does: at a sign-out on any replica, when the session
or key it was opened with expires or is revoked, and within 30 seconds when the
person may no longer use the portal. Whether somebody is told of a change is decided
when it is sent, so a person taken off a project hears nothing about it from then on.
One person holds at most 12 streams on a replica; a further page reads at its
intervals.

### Per-client behavior

| Client | On upgrade |
| --- | --- |
| **Claude Code** | Automatic. It honors `notifications/tools/list_changed` and auto-reconnects HTTP/SSE servers (exponential backoff). When the old session is closed it reconnects to the new build and re-fetches the tool list with no user action. |
| **Claude Desktop** | Requires a full app restart to pick up a changed tool list; it has no in-session refresh or reconnect action today. |
| **claude.ai managed web connector** | Caches the tool schema at the connector level; a connector re-sync (remove and re-add, or the workspace refresh) is needed to pick up changes. |

### Keep upgrades safe

Because a client may still be running on a cached contract briefly after a deploy,
keep tool/schema changes **additive**: adding a new optional parameter or a new tool
is safe (a cached client simply does not see it until it refreshes). Renaming or
removing a parameter, or removing a tool, breaks a client mid-session; deprecate
across a release before removing.

### Migrations that rewrite a table

Most migrations change a schema in milliseconds. One that adds a stored column
computes it for every row, holding its table locked while it does, and the
platform's replicas wait for the migration before they serve.

Migration 000220 (#2292) stores the text each search ranks, on the resources,
resource folders, assets, collections, prompts, knowledge pages, scripts,
catalog datasets, memory records and call records tables. Its time is the time
to read each row's searchable text once: on a library of 30,000 files carrying
about 26 KiB of extracted text each, the resources table took 2 minutes 50
seconds, so allow about 6 seconds per 1,000 files with content, and well under
that for files indexed on their details alone. Searches and uploads wait for it;
plan the upgrade for a quiet window on a large library.

### An upgrade that is interrupted

A release changes the database before it answers any request. The log names the
migration that runs every 10 seconds (`a database migration is running`, with
`version`, `seconds` and `left_after_it`), and a replica that waits for another
one to finish says so (`waiting for another server that changes the database`).

Give the container a `startupProbe`, as in the manifest above: it allows an hour
here (`failureThreshold` times `periodSeconds`). Without one, the liveness probe
ends a container whose migrations take longer than about 100 seconds.

A start that ends in the middle of a migration, also one of an earlier release,
needs no repair. The next start waits until PostgreSQL is done with what the
ended one sent, finds out whether that migration is in the database, and goes on
from there. It logs `an earlier start ended during a database migration, and this
one goes on`. When the host of a server disappears without closing its
connection, PostgreSQL notices within about a minute, ends what that server ran,
and the next start goes on.

Run no `pg_dump` and no other long query on the platform's database during the
upgrade. A migration that needs a table somebody reads waits until that ends, and
the upgrade with it. It waits for a few seconds at a time, so the replicas of the
release before are still answered, with calls to that table up to 5 seconds
slower. The log says `a migration waits for somebody who uses a table for long`.

Three cases need a person, and the error of the start says which one it is:

| The error says | What to do |
|---|---|
| `failed at 3 starts and is not tried again`, with the kind of the error, the migration and the line | Nothing of that migration is in the database. The log of PostgreSQL has the full message, which can contain values of a row and is not logged by the platform. Repair the cause, run `UPDATE schema_migrations_run SET tries = 0`, and start again. |
| `a newer release began to change the database` | Start the newer release so that it can finish. |
| `changes data only, and nothing shows whether it ran` | Run the statement that the error gives for your case. |

### Restoring a backup of the database

`pg_restore` puts a dump into an empty database:

```bash
pg_dump -Fc -f platform.dump "$DATABASE_URL"
createdb --template=template0 restored
pg_restore -d restored --exit-on-error platform.dump
```

A dump taken from v1.197.0, v1.198.0-rc1 or v1.200.0-rc1 stops at the table `catalog_datasets`
with `function catalog_dataset_fts(text, text, text[], text) does not exist`.
Nothing is missing from such a dump. Restore it in three parts, and correct the
one function on the way:

```bash
pg_restore --section=pre-data -f - platform.dump \
  | sed -e 's/^    SELECT catalog_dataset_fts(/    SELECT public.catalog_dataset_fts(/' \
        -e 's/ fts_name_words(coalesce(column_text/ public.fts_name_words(coalesce(column_text/' \
  | psql -v ON_ERROR_STOP=1 -d restored
pg_restore -d restored --exit-on-error --section=data platform.dump
pg_restore -d restored --exit-on-error --section=post-data platform.dump
```

---

## Monitoring Setup

### Prometheus ServiceMonitor

```yaml
apiVersion: monitoring.coreos.com/v1
kind: ServiceMonitor
metadata:
  name: mcp-data-platform
  namespace: mcp-data-platform
spec:
  selector:
    matchLabels:
      app.kubernetes.io/name: mcp-data-platform
  endpoints:
    - port: metrics
      interval: 30s
      path: /metrics
```

### Grafana Dashboard

Key metrics to monitor:

- **Tool-call rate**: `sum(rate(mcp_tool_calls_total[5m]))`
- **Error rate**: `sum(rate(mcp_tool_calls_total{status_category!="ok"}[5m])) / sum(rate(mcp_tool_calls_total[5m]))`
- **Latency**: `histogram_quantile(0.99, sum by (le) (rate(mcp_tool_call_duration_seconds_bucket[5m])))`
- **Enrichment overhead**: `rate(mcp_enrichment_bytes_total[5m]) / rate(mcp_tool_calls_total[5m])`
- **In-flight tool calls**: `mcp_inflight_tool_calls`
- **Dropped audit events**: `rate(audit_events_dropped_total[5m])`

Starter recording and alert rules covering these, as ConfigMaps that load
without the Prometheus Operator, ship in
[`deployments/observability/`](https://github.com/txn2/mcp-data-platform/tree/main/deployments/observability).
The full metric and label reference is in [Observability](observability.md).

---

## Scaling Considerations

### Horizontal Scaling

mcp-data-platform is stateless and scales horizontally. Key considerations:

- **Connection pooling**: Each replica maintains its own connections to Trino and PostgreSQL
- **Load balancing**: Use sticky sessions for SSE connections

### Vertical Scaling

Increase resources for:

- **High query volume**: More CPU for request processing
- **Large result sets**: More memory for enrichment processing
- **Many concurrent connections**: More memory for connection state

### Bottleneck Analysis

Common bottlenecks and solutions:

| Bottleneck | Symptom | Solution |
|------------|---------|----------|
| PostgreSQL catalog reads | High enrichment latency | Check `db_client_operation_duration_seconds`; size the database |
| Trino queries | Timeout errors | Tune Trino cluster, add query limits |
| PostgreSQL audit | Write latency | Use async writes, add replicas |
| Network | Connection timeouts | Deploy closer to data sources |
