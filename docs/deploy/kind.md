# A company-like cluster on one computer (kind)

This guide builds, on one computer, a Kubernetes cluster that behaves like a company's,
and installs Tabularia on it with the same Helm chart and the same settings you would
use there:
- three nodes, so pods are spread and images are pulled by more than one node;
- network policies and Pod Security that are enforced, not just written down, with
  Calico as the network plugin (or Cilium);
- a private image registry with TLS, signed by a certificate authority of your own (a
  "company CA"), and a password;
- nodes that trust that authority, as a platform team sets them up;
- the scripts and the Container nodes kept away from Tabularia's own services by
  network policies;
- PostgreSQL, Valkey and object storage inside the cluster, in a namespace of their own;
  or, as most companies do, the object storage of your cloud (step 7) and an external
  ClickHouse for the flows (step 12);
- Tabularia's images copied into the private registry, and Python and R scripts built
  and run through it;
- images of your own run as steps of a flow (the Container node), from that registry;
- if you like, the sample data of the Docker Compose stack, to play with (step 13), the
  statistical models and a tracking server for them (step 14), and a Git server of the
  cluster's own, to take flows from a draft to production through Git (step 15), and a
  semantic model on the sample data (step 16).

It is meant for people who know a terminal and want to try Tabularia as it will run in
production, or test a change of the chart before a customer does. To simply try
Tabularia, [the minikube guide](minikube.md) is shorter and needs no Kubernetes knowledge.

It was written by running every command below, in this order, with kind 0.33
(Kubernetes 1.37, containerd 2.3) and Calico 3.30.

**Systems:** Windows 10 or 11, Linux, macOS. What each needs before step 1 (set up in
[What you need](#what-you-need)):
- **Windows**: WSL 2 with Ubuntu, and Docker Engine and the tools installed *inside*
  Ubuntu. Every command of the guide then runs in the **Ubuntu terminal**, not in PowerShell.
- **Linux**: Docker Engine and the tools, in your usual terminal.
- **macOS**: Docker Desktop and the tools, in Terminal.

## What you need

- **A computer with 16 GB of memory at least** (32 GB to build R environments
  comfortably), 8 cores and 60 GB of free disk.
- [Docker](https://docs.docker.com/engine/install/), [kind](https://kind.sigs.k8s.io/docs/user/quick-start/#installation)
  0.27 or later, [kubectl](https://kubernetes.io/docs/tasks/tools/),
  [Helm](https://helm.sh/docs/intro/install/), `openssl` and `git`, installed as below
  for your system.

#### Windows

The guide runs in an Ubuntu inside Windows (WSL 2), where every command works as on
Linux. Two commands of the setup run in PowerShell, as each point says; everything else,
here and in the whole guide, runs in the **Ubuntu terminal** (Start menu → **Ubuntu**).
Set it up once:

1. **Install WSL 2 with Ubuntu.** In **PowerShell opened as administrator** (Start menu,
   type `PowerShell`, right-click → **Run as administrator**):
   `wsl --install -d Ubuntu`, then restart the computer. Ubuntu asks for a user name and
   a password the first time it opens.
2. **Give it memory and processors.** WSL takes half of the computer's memory by
   default. In a **normal PowerShell** (not as administrator, so the file goes in your
   own profile): `notepad "$env:USERPROFILE\.wslconfig"`, write

   ```ini
   [wsl2]
   memory=24GB
   processors=8
   ```

   (16 GB at least; on a 32 GB computer, 24 leaves Windows enough), save, run
   `wsl --shutdown` in the same PowerShell, and open Ubuntu again.
3. **Install Docker inside Ubuntu**, in the **Ubuntu terminal**: Docker Engine, following
   [Docker's guide for Ubuntu](https://docs.docker.com/engine/install/ubuntu/), then
   `sudo usermod -aG docker $USER` and open Ubuntu again. Docker Engine inside Ubuntu
   behaves as on Linux, ports and mounted folders included, which is what this guide
   was run on. Docker Desktop with its WSL integration can work too, but its ports
   pass through one more machine.
4. **Install the tools inside Ubuntu**, in the **Ubuntu terminal**, in their Linux
   versions: `sudo apt install -y openssl git`, then kind, kubectl and Helm from the
   links above (the Linux instructions).
5. **Work in Ubuntu's home** (`cd ~`), not in `/mnt/c/…`: the Windows disk is much
   slower from Ubuntu, and it does not keep the permissions that protect the files of
   passwords this guide writes.

Run the guide in the Ubuntu terminal, unchanged. The browser of Windows opens
Tabularia at **http://localhost:8080**: WSL 2 hands the ports it listens on over to
Windows.

#### Linux

1. **Install Docker Engine** following [Docker's guide](https://docs.docker.com/engine/install/)
   for your distribution, then `sudo usermod -aG docker $USER` and sign in again, so
   `docker` runs without `sudo`.
2. **Install the tools**: `openssl` and `git` from your distribution (on Ubuntu or
   Debian, `sudo apt install -y openssl git`), then kind, kubectl and Helm from the links
   above (the Linux instructions).

Run the guide in your usual terminal.

#### macOS

1. **Install Docker Desktop** from [docker.com](https://www.docker.com/products/docker-desktop/)
   and open it once. In **Settings → Resources**, give it 16 GB of memory at least
   (on a 32 GB computer, 24 leaves macOS enough) and 8 CPUs, then **Apply & restart**.
2. **Install the tools**, for example with [Homebrew](https://brew.sh):
   `brew install kind kubectl helm`. `openssl` and `git` come with macOS (`git` asks to
   install the command line developer tools the first time).

Run the guide in **Terminal** (Applications → Utilities).

#### All systems

Run every command in **the same terminal**: the steps keep values in shell variables
(`$WORK`, `$VERSION`, the passwords). If you open a new terminal, run
`source "$WORK/env"` (step 1 explains it) to get them back.

## 1. Get Tabularia and a working folder

```bash
git clone --branch v1.5.11 https://github.com/JumpAsAService/Tabularia.git
cd Tabularia
export VERSION=1.5.11 WORK="$HOME/tabularia-kind"
mkdir -p "$WORK"
```

> [!NOTE]
Every later command runs from the `Tabularia` folder. `$WORK` holds what the cluster
needs outside of it: certificates, passwords, the settings. Choose now the first
administrator of Tabularia:

```bash
export ADMIN_EMAIL='you@example.com' ADMIN_PASSWORD='choose-a-long-password'
```

and keep every value in a file only you can read, so a new terminal finds them:

```bash
umask 077
printf 'umask 077\nexport VERSION=%q WORK=%q ADMIN_EMAIL=%q ADMIN_PASSWORD=%q\n' \
  "$VERSION" "$WORK" "$ADMIN_EMAIL" "$ADMIN_PASSWORD" > "$WORK/env"
```

`umask 077` makes every file this terminal writes from now on readable by you alone: the
later steps write passwords in `$WORK` (`values.yaml` among them). The file sets it again
for a new terminal.

## 2. A certificate authority and the registry's certificate

The "company CA" signs the registry's certificate. In a company it already exists; here
you create one:

```bash
openssl req -x509 -newkey rsa:2048 -nodes -days 365 -subj "/CN=Example Internal CA" \
  -keyout "$WORK/ca.key" -out "$WORK/ca.crt"
openssl req -newkey rsa:2048 -nodes -subj "/CN=tabularia-registry" \
  -keyout "$WORK/registry.key" -out "$WORK/registry.csr"
printf 'subjectAltName=DNS:tabularia-registry\n' > "$WORK/san.ext"
openssl x509 -req -in "$WORK/registry.csr" -CA "$WORK/ca.crt" -CAkey "$WORK/ca.key" \
  -CAcreateserial -days 365 -extfile "$WORK/san.ext" -out "$WORK/registry.crt"
openssl verify -CAfile "$WORK/ca.crt" "$WORK/registry.crt"
```

The last command answers `registry.crt: OK`.

## 3. Nodes that trust the authority

The nodes' container runtime (containerd) downloads the images, so it must trust the
registry's certificate. A platform team installs the authority on its nodes; kind lets
you give the nodes a folder of containerd's settings:

```bash
mkdir -p "$WORK/certs.d/tabularia-registry:5000"
cp "$WORK/ca.crt" "$WORK/certs.d/tabularia-registry:5000/ca.crt"
cat > "$WORK/certs.d/tabularia-registry:5000/hosts.toml" <<'EOF'
server = "https://tabularia-registry:5000"

[host."https://tabularia-registry:5000"]
  capabilities = ["pull", "resolve", "push"]
  ca = "/etc/containerd/certs.d/tabularia-registry:5000/ca.crt"
EOF
```

## 4. The cluster

One control-plane node and two workers. The control plane also receives the browser's
traffic: port 8080 of your computer goes to it. kind's own network plugin enforces only
the rules on what comes into a pod, so the cluster starts without it, and Calico, a
network plugin many companies run, takes its place: it enforces the rules on what goes
out too.

```bash
cat > "$WORK/kind.yaml" <<EOF
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
name: tabularia
networking:
  disableDefaultCNI: true
  podSubnet: 10.244.0.0/16
nodes:
  - role: control-plane
    extraPortMappings:
      - { containerPort: 80, hostPort: 8080, listenAddress: "127.0.0.1" }
    extraMounts: [{ hostPath: "$WORK/certs.d", containerPath: /etc/containerd/certs.d }]
  - role: worker
    extraMounts: [{ hostPath: "$WORK/certs.d", containerPath: /etc/containerd/certs.d }]
  - role: worker
    extraMounts: [{ hostPath: "$WORK/certs.d", containerPath: /etc/containerd/certs.d }]
containerdConfigPatches:
  - |-
    [plugins."io.containerd.cri.v1.images".registry]
      config_path = "/etc/containerd/certs.d"
EOF
kind create cluster --config "$WORK/kind.yaml"
```

The nodes are `NotReady` until a network plugin runs. Calico, with the pods' addresses
of the cluster above:

```bash
curl -fsSL https://raw.githubusercontent.com/projectcalico/calico/v3.30.3/manifests/calico.yaml \
  | sed -e 's|# - name: CALICO_IPV4POOL_CIDR|- name: CALICO_IPV4POOL_CIDR|' \
        -e 's|#   value: "192.168.0.0/16"|  value: "10.244.0.0/16"|' > "$WORK/calico.yaml"
kubectl apply -f "$WORK/calico.yaml"
kubectl rollout status daemonset calico-node --namespace kube-system --timeout=10m
kubectl wait --for=condition=Ready nodes --all --timeout=5m
kubectl get nodes
```

Three nodes, `Ready`. Calico enforces the network policies, Kubernetes applies Pod
Security: nothing more to install for them.

> [!TIP]
> **Cilium instead of Calico**, if your company runs it. Install the
> [Cilium CLI](https://docs.cilium.io/en/stable/gettingstarted/k8s-install-default/#install-the-cilium-cli),
> then, in place of the Calico commands above:
>
> ```bash
> cilium install --version 1.20.3
> kubectl rollout status daemonset cilium --namespace kube-system --timeout=10m
> kubectl wait --for=condition=Ready nodes --all --timeout=5m
> ```
>
> Everything else in this guide stays the same: Tabularia's network policies are
> standard Kubernetes ones, and Cilium enforces them as Calico does.

The browser reaches Tabularia through an ingress controller on the control plane:

```bash
kubectl label node tabularia-control-plane ingress-ready=true
kubectl apply -f https://kind.sigs.k8s.io/examples/ingress/deploy-ingress-nginx.yaml
kubectl patch deployment ingress-nginx-controller --namespace ingress-nginx \
  -p '{"spec":{"template":{"spec":{"nodeSelector":{"ingress-ready":"true","kubernetes.io/os":"linux"}}}}}'
kubectl rollout status deployment ingress-nginx-controller --namespace ingress-nginx --timeout=5m
```

The `patch` keeps the controller on the control plane, the only node that receives port
8080: kind's manifest lets it start on any of the three nodes.

**Check:** `curl -s -o /dev/null -w '%{http_code}\n' http://localhost:8080/` answers `404`
(nothing is installed behind it yet), not `000`.

CPU and memory of the pods, for `kubectl top` and for Tabularia's **Administration →
Cluster**, come from metrics-server. kind's nodes have self-signed certificates, which
metrics-server is told to accept:

```bash
kubectl apply -f https://github.com/kubernetes-sigs/metrics-server/releases/download/v0.7.2/components.yaml
kubectl patch deployment metrics-server --namespace kube-system --type json \
  -p '[{"op":"add","path":"/spec/template/spec/containers/0/args/-","value":"--kubelet-insecure-tls"}]'
kubectl rollout status deployment metrics-server --namespace kube-system --timeout=5m
```

**Check:** after a minute, `kubectl top nodes` lists the three nodes with their CPU and
memory.

## 5. The private registry

A registry with TLS and a user, on the same Docker network as the nodes, so they reach
it as `tabularia-registry:5000`. Your computer reaches it at `127.0.0.1:5443`.

```bash
export REGISTRY_PASSWORD="$(openssl rand -hex 16)"
echo "export REGISTRY_PASSWORD=$REGISTRY_PASSWORD" >> "$WORK/env"
mkdir -p "$WORK/auth"
docker run --rm --entrypoint htpasswd httpd:2.4 -Bbn tabularia "$REGISTRY_PASSWORD" > "$WORK/auth/htpasswd"
docker run -d --name tabularia-registry --network kind --restart unless-stopped -p 127.0.0.1:5443:5000 \
  -v "$WORK/registry.crt:/certs/registry.crt:ro" -v "$WORK/registry.key:/certs/registry.key:ro" \
  -v "$WORK/auth:/auth:ro" \
  -e REGISTRY_HTTP_TLS_CERTIFICATE=/certs/registry.crt -e REGISTRY_HTTP_TLS_KEY=/certs/registry.key \
  -e REGISTRY_AUTH=htpasswd -e REGISTRY_AUTH_HTPASSWD_REALM=tabularia \
  -e REGISTRY_AUTH_HTPASSWD_PATH=/auth/htpasswd \
  registry:2.8.3
```

**Check:** without the password the registry refuses, with it it answers (the first
command waits a few seconds for the registry to start).

```bash
curl -s -o /dev/null -w '%{http_code}\n' --retry 10 --retry-all-errors --retry-delay 1 --cacert "$WORK/ca.crt" \
  --resolve tabularia-registry:5443:127.0.0.1 https://tabularia-registry:5443/v2/
curl -s -o /dev/null -w '%{http_code}\n' --cacert "$WORK/ca.crt" -u "tabularia:$REGISTRY_PASSWORD" \
  --resolve tabularia-registry:5443:127.0.0.1 https://tabularia-registry:5443/v2/
```

`401`, then `200`.

## 6. Tabularia's images in the private registry

A company copies the images it runs into its own registry. Do the same with the five
published ones: the engine (`backend`), the gateway (`gateway-go`), the AI service and
the database migrations (`gateway`), the interface (`frontend`) and the pods of the data
APIs (`data-api`). The login goes in a Docker settings folder of its own, not in your
`~/.docker`:

```bash
export DOCKER_CONFIG="$WORK/docker"
echo "$REGISTRY_PASSWORD" | docker login 127.0.0.1:5443 -u tabularia --password-stdin
for c in backend gateway gateway-go frontend data-api; do
  docker pull "jumpasaservice/tabularia-${c}:${VERSION}"
  docker tag "jumpasaservice/tabularia-${c}:${VERSION}" "127.0.0.1:5443/tabularia/tabularia-${c}:${VERSION}"
  docker push "127.0.0.1:5443/tabularia/tabularia-${c}:${VERSION}"
done
unset DOCKER_CONFIG
```

Docker trusts registries on `127.0.0.1` without checking their certificate, so your
computer needs no change. The nodes download from `tabularia-registry:5000` and check
it, with the authority of step 3.

> [!NOTE]
> **The code of a branch instead of a release** (to try a change before it is released):
> clone without `--branch`, take the version from the chart, and build the five images
> from the clone instead of pulling them. Then go on with step 7.
>
> ```bash
> export VERSION="$(sed -n 's/^appVersion: "\([^"]*\)".*/\1/p' infrastructure/helm/tabularia/Chart.yaml)"
> echo "export VERSION=$VERSION" >> "$WORK/env"
> export DOCKER_CONFIG="$WORK/docker"
> echo "$REGISTRY_PASSWORD" | docker login 127.0.0.1:5443 -u tabularia --password-stdin
> docker build -t "127.0.0.1:5443/tabularia/tabularia-backend:${VERSION}" backend/
> docker build -t "127.0.0.1:5443/tabularia/tabularia-gateway:${VERSION}" gateway/
> docker build -t "127.0.0.1:5443/tabularia/tabularia-gateway-go:${VERSION}" gateway-go/
> docker build -f gateway-go/dataapi/Dockerfile -t "127.0.0.1:5443/tabularia/tabularia-data-api:${VERSION}" gateway-go/
> docker build -f frontend/Dockerfile.prod -t "127.0.0.1:5443/tabularia/tabularia-frontend:${VERSION}" frontend/
> for c in backend gateway gateway-go frontend data-api; do docker push "127.0.0.1:5443/tabularia/tabularia-${c}:${VERSION}"; done
> unset DOCKER_CONFIG
> ```
>
> The builds take a while the first time (the backend image is about 800 MB).

## 7. PostgreSQL, Valkey and the object storage

PostgreSQL and Valkey run in the namespace `tabularia-deps`, with a password made now:

```bash
export DB_PASSWORD="$(openssl rand -hex 32)"
printf 'export DB_PASSWORD=%s\n' "$DB_PASSWORD" >> "$WORK/env"
kubectl create namespace tabularia-deps
kubectl create secret generic postgres --namespace tabularia-deps --from-literal=password="$DB_PASSWORD"
kubectl apply -f infrastructure/minikube/dependencies.yaml
```

The file also holds a network policy: only Tabularia's namespace (created in step 9)
reaches the database and the queue. The scripts and the Container nodes may reach this
namespace, for the scripts bucket when it is MinIO, so without that policy a script
could write into the workers' queue.

Tabularia keeps its datasets, uploads and results in an S3-compatible bucket, and the
Python and R scripts exchange their data through a second one. Choose **one** of the
two ways below: MinIO inside the cluster, to have everything on this computer, or the
object storage of your cloud, as a company runs it.

### Either: MinIO inside the cluster

```bash
export MINIO_PASSWORD="$(openssl rand -hex 24)" SCRIPTS_KEY="$(openssl rand -hex 24)"
kubectl create secret generic minio --namespace tabularia-deps \
  --from-literal=root-password="$MINIO_PASSWORD" --from-literal=scripts-key="$SCRIPTS_KEY"
kubectl apply -f infrastructure/kind/storage.yaml
kubectl wait --namespace tabularia-deps --for=condition=complete job/minio-setup --timeout=5m
export STORAGE_ENDPOINT="http://minio.tabularia-deps.svc.cluster.local:9000" STORAGE_REGION=us-east-1 \
  STORAGE_BUCKET=tabularia STORAGE_ACCESS_KEY=root STORAGE_SECRET_KEY="$MINIO_PASSWORD" \
  SCRIPTS_ENDPOINT="http://minio.tabularia-deps.svc.cluster.local:9000" SCRIPTS_REGION=us-east-1 \
  SCRIPTS_BUCKET=tabularia-scripts SCRIPTS_ACCESS_KEY=scripts SCRIPTS_SECRET_KEY="$SCRIPTS_KEY"
```

The Job creates the two buckets: `tabularia` for Tabularia's data, and
`tabularia-scripts` with a key of its own (`scripts`) for the scripts.

### Or: the object storage of your cloud

In your cloud provider's console:

1. **Create two private buckets** in the same region, for example
   `tabularia-yourcompany` for Tabularia's data and `tabularia-yourcompany-scripts` for
   the scripts. On the scripts bucket, add a rule that deletes its objects after one day.
2. **Create two access keys**: one that reads, writes, lists and deletes objects in the
   data bucket; one that reads, writes and deletes objects in the scripts bucket, without
   listing it. [The scripts bucket](../scripting.md#the-scripts-bucket) shows the policies
   for each provider.
3. **Note the endpoint and the region** of the buckets:

| Provider | Endpoint | Region, for example |
|---|---|---|
| Scaleway | `https://s3.fr-par.scw.cloud` (or `nl-ams`, `pl-waw`) | `fr-par` |
| AWS | `https://s3.eu-west-1.amazonaws.com` (your region) | `eu-west-1` |
| Other S3-compatible | the S3 address in your provider's documentation | its region |

> [!IMPORTANT]
> **Scaleway:** an API key works on its **preferred project** for Object Storage. When
> you create the key (IAM → API keys), choose the project that holds the buckets.

Then give the values to the terminal (replace every `<…>`; the quotes stay):

```bash
export STORAGE_ENDPOINT="<https://s3.fr-par.scw.cloud>" STORAGE_REGION="<fr-par>" \
  STORAGE_BUCKET="<tabularia-yourcompany>" \
  STORAGE_ACCESS_KEY="<access key of the data bucket>" STORAGE_SECRET_KEY="<its secret key>" \
  SCRIPTS_ENDPOINT="<https://s3.fr-par.scw.cloud>" SCRIPTS_REGION="<fr-par>" \
  SCRIPTS_BUCKET="<tabularia-yourcompany-scripts>" \
  SCRIPTS_ACCESS_KEY="<access key of the scripts bucket>" SCRIPTS_SECRET_KEY="<its secret key>"
```

Nothing about the bucket is in the cluster: the workers, the scripts and the Container
nodes reach it over the internet, which the network policies of step 8 allow.

### Both ways: keep the values

```bash
printf 'export STORAGE_ENDPOINT=%q STORAGE_REGION=%q STORAGE_BUCKET=%q STORAGE_ACCESS_KEY=%q STORAGE_SECRET_KEY=%q\n' \
  "$STORAGE_ENDPOINT" "$STORAGE_REGION" "$STORAGE_BUCKET" "$STORAGE_ACCESS_KEY" "$STORAGE_SECRET_KEY" >> "$WORK/env"
printf 'export SCRIPTS_ENDPOINT=%q SCRIPTS_REGION=%q SCRIPTS_BUCKET=%q SCRIPTS_ACCESS_KEY=%q SCRIPTS_SECRET_KEY=%q\n' \
  "$SCRIPTS_ENDPOINT" "$SCRIPTS_REGION" "$SCRIPTS_BUCKET" "$SCRIPTS_ACCESS_KEY" "$SCRIPTS_SECRET_KEY" >> "$WORK/env"
```

## 8. Tabularia's settings

The values a company would write: images from its registry, the dependencies in their
namespace, network policies on, scripting with the company's authority, the Container
node on.

The image builds push to the registry, and on this computer the registry has a private
address on kind's Docker network. The scripts' network policy closes private addresses
unless they are listed, so read the registry's:

```bash
export REGISTRY_IP="$(docker exec tabularia-control-plane getent ahostsv4 tabularia-registry | awk 'NR==1 {print $1}')"
echo "$REGISTRY_IP"
printf 'export REGISTRY_IP=%s\n' "$REGISTRY_IP" >> "$WORK/env"
```

It prints one address, such as `172.18.0.5`. Then the settings:

```bash
cat > "$WORK/values.yaml" <<EOF
image:
  registry: "tabularia-registry:5000/tabularia"
  pullSecrets: [{ name: registry }]
externalServices:
  postgres: { host: postgres.tabularia-deps.svc.cluster.local }
  redis: { host: valkey.tabularia-deps.svc.cluster.local }
  storage: { endpoint: "$STORAGE_ENDPOINT", bucket: "$STORAGE_BUCKET", region: "$STORAGE_REGION" }
secrets:
  fernetKey: "$(openssl rand -base64 32 | tr '+/' '-_')"
  jwtSecret: "$(openssl rand -hex 32)"
  dbPassword: "$DB_PASSWORD"
  storageAccessKey: "$STORAGE_ACCESS_KEY"
  storageSecretKey: "$STORAGE_SECRET_KEY"
  adminPassword: "$ADMIN_PASSWORD"
auth:
  adminEmail: "$ADMIN_EMAIL"
ingress:
  hosts:
    - host: ""
      paths: [{ path: /, pathType: Prefix, service: frontend }]
networkPolicy:
  enabled: true
  egressCIDRs: ["0.0.0.0/0"]
  userCodePrivateCIDRs: ["$REGISTRY_IP/32"]
scripts:
  enabled: true
  registry:
    repository: "tabularia-registry:5000/tabularia-envs"
    pushSecret: registry
    pullSecret: registry
    caCert: |
$(sed 's/^/      /' "$WORK/ca.crt")
  notebooks:
    host: notebooks.localhost
    origin: http://notebooks.localhost:8080
containers:
  enabled: true
monitoring:
  enabled: true
  extraNamespaces: [tabularia-deps]
EOF
```

What some of them do:
- `networkPolicy.egressCIDRs: ["0.0.0.0/0"]` turns the policy on: the workers reach the
  internet (a cloud bucket, an external ClickHouse) and your databases, but never the
  cloud metadata address. A company lists its own ranges instead. The namespace
  `tabularia-deps` is allowed from the dependencies' host names.
- `networkPolicy.userCodePrivateCIDRs` is for the scripts, their image builds and the
  Container nodes. Their namespaces get a policy of their own: they reach the internet
  and the other namespaces of the cluster, never Tabularia's namespace, and no private
  address outside the cluster unless it is listed here. List the registry's address
  only, not kind's whole network: that network holds the nodes too.
- `scripts.registry.caCert` is the authority of step 2: the image builds verify the
  registry with it.
- `scripts.notebooks` is the address of their own where the marimo notebooks' apps and
  editors open (step 10): a second host of the ingress, towards the gateway alone.
  Browsers find `notebooks.localhost` on this computer by themselves, without DNS or
  `/etc/hosts`; `origin` adds kind's port 8080.
- `monitoring.enabled` installs the small store behind **Administration → Monitoring**
  (one pod, a 2 GiB volume; memory and processor come from the metrics-server of step 4).
  `monitoring.extraNamespaces` counts PostgreSQL, Valkey and MinIO there too. See
  [Monitoring](../integrations/monitoring.md).
- `containers.enabled` creates the namespaces where the Container nodes run,
  `tabularia-containers` and `tabularia-containers-dev`, at the `baseline` Pod Security
  level.

## 9. Install

Tabularia's namespace, at the `restricted` Pod Security level (every pod of the chart meets it:
not root, no privilege, a read-only root filesystem), with the registry's password for the image
downloads, then the chart:

```bash
kubectl create namespace tabularia
kubectl label namespace tabularia pod-security.kubernetes.io/enforce=restricted \
  pod-security.kubernetes.io/warn=restricted
kubectl create secret docker-registry registry --namespace tabularia \
  --docker-server=tabularia-registry:5000 --docker-username=tabularia --docker-password="$REGISTRY_PASSWORD"
helm install tabularia infrastructure/helm/tabularia --namespace tabularia --values "$WORK/values.yaml"
```

The chart creates the three namespaces of the scripts (and the two of the Container
nodes, step 11). The scripts' ones need the registry's password
too: the builds push with it, the scripts pull with it.

```bash
for ns in tabularia-scripts tabularia-scripts-dev tabularia-script-builds; do
  kubectl create secret docker-registry registry --namespace "$ns" \
    --docker-server=tabularia-registry:5000 --docker-username=tabularia --docker-password="$REGISTRY_PASSWORD"
done
kubectl get pods --namespace tabularia --watch
```

When every pod is `Running` and ready (`1/1`; `2/2` for the two `documents-worker` pods, which carry
the chart service next to the worker), after a minute or two, press Ctrl+C and open
**http://localhost:8080** (on Windows, in the browser of Windows). Sign in with `$ADMIN_EMAIL` and `$ADMIN_PASSWORD`.

**Administration → Cluster** shows, refreshed every three seconds, the pods of Tabularia
and, from step 10, the Jobs of the scripts and containers while they run, each linked to
the flow or script that started it: their state, restarts, CPU and memory against their
limits, and the cluster's warning events. **Administration → Monitoring** shows the same
installation over time: the charts fill after a minute or two.

## 10. Python and R scripts

In **Administration → Scripting environments**, the scripts bucket of step 7:

| Field | Value (`echo` it in the terminal) |
|---|---|
| Endpoint | `$SCRIPTS_ENDPOINT` |
| Region | `$SCRIPTS_REGION` |
| Bucket | `$SCRIPTS_BUCKET` |
| Access key | `$SCRIPTS_ACCESS_KEY` |
| Secret key | `$SCRIPTS_SECRET_KEY` |

**Test** answers that it wrote, read and deleted a probe object, and that the key cannot
list the bucket. Then create an environment, for example Python 3.12. Its image is built
in the cluster, pushed to the private registry with the company's authority, checked,
and shown as **Version 1 in use** after a few minutes. Script nodes can use it: see
[Python and R in flows](../scripting.md). Scripts can also be kept on their own, next to
flows and views: **Explore → New → Script**.

A Python environment also runs **marimo notebooks**: **Explore → New → Notebook
(marimo)**, then **Open app** or **Open editor**. Tabularia's page at
`http://localhost:8080` shows the notebook in a frame from
`http://notebooks.localhost:8080`, the address of step 8: a notebook's code runs there,
away from your Tabularia session ([An address of their own](../capabilities/notebooks.md#an-address-of-their-own)).

**Check:** `curl -s -o /dev/null -w '%{http_code}\n' http://notebooks.localhost:8080/api/health`
answers `404` (the gateway answers there only for the notebooks), and so does
`http://notebooks.localhost:8080/` (no interface on that host).

## 11. Images of your own

The Container node runs an image of yours as a step of a flow. Put one in the registry,
for example a small one to begin with:

```bash
export DOCKER_CONFIG="$WORK/docker"
docker pull busybox:1.36.1
docker tag busybox:1.36.1 127.0.0.1:5443/team/busybox:1.36
docker push 127.0.0.1:5443/team/busybox:1.36
unset DOCKER_CONFIG
```

In **Administration → Container registries**, **New registry**:

| Field | Value |
|---|---|
| Name | `Company registry` |
| Address | `tabularia-registry:5000` |
| Protocol | HTTPS |
| Certificate | **Company authority**, and paste the content of `$WORK/ca.crt` (`cat "$WORK/ca.crt"`) |
| User | `tabularia` |
| Password or token | the value of `$REGISTRY_PASSWORD` (`echo "$REGISTRY_PASSWORD"`) |
| Allowed repositories | `team/*` |

Then, on the registry's page:
- **Test** answers that the registry lets Tabularia in as `tabularia`;
- **Try in the cluster**, with `team/busybox` and `1.36`, answers that a node of the
  cluster downloaded it: the nodes trust the authority (step 3) and Tabularia gave them
  the password, in a pull Secret of its own in `tabularia-containers-dev`.

In a flow, the palette now offers **Container**: choose the registry, the image
`team/busybox`, the tag `1.36`, and as command `sh` and `-c` (one per line) with the
argument `echo hello from $HOSTNAME`. **Run** in its panel runs it, and its log shows the
greeting. [The Container node](../container-node.md) explains its input and output,
its variables and the rest.

Tabularia needs no Secret of yours in the containers' namespaces: it writes the
registry's own from the credentials above, right before each run.

## 12. Optional: flows on an external ClickHouse

Tabularia can send the work of a flow to a ClickHouse service instead of doing it in its
workers. ClickHouse then reads and writes the files of the bucket directly, so this
goes with **the object storage of your cloud** (step 7), with the ClickHouse service in
the same cloud and region. A ClickHouse service reachable over HTTPS (port 8443), a user
and its password are needed.

**In ClickHouse**, in the service's SQL console, as its administrator:

```sql
CREATE DATABASE IF NOT EXISTS tabularia;
CREATE NAMED COLLECTION tabularia_s3 AS
    access_key_id = '<access key of the data bucket>',
    secret_access_key = '<its secret key>';
```

The *named collection* keeps the bucket's keys inside ClickHouse, so they never travel
in the queries Tabularia sends.

The statement itself carries the keys, though, and ClickHouse writes the statements it runs in its own
log (`system.query_log`, and the server's log file), where whoever may read them finds the keys. On a server
of yours, declare the collection in its configuration instead, with the keys from the environment
(`<named_collections>`, `from_env`); on a managed service, use keys that open this bucket only.

Tabularia is better given a user of its own than the administrator; these grants are enough for it:

```sql
GRANT CREATE TEMPORARY TABLE, S3 ON *.* TO `<clickhouse-user>`;
GRANT NAMED COLLECTION ON tabularia_s3 TO `<clickhouse-user>`;
```

A preview that is replaced by a newer one, or given up on, is stopped on the server too. Tabularia
stops the statement that was running without any grant; to stop everything else a preview had
started, by its label, it also needs to see its own queries:
`GRANT SELECT(query_id, user, query, Settings) ON system.processes TO <clickhouse-user>;`.

With those alone the Viewer reads the bucket's files at every query. To let it keep a
copy of the datasets over five million rows inside ClickHouse, which is faster, and the runs of
the materialized semantic models a copy of their table and aggregates, also
`GRANT CREATE TABLE, DROP TABLE, INSERT, SELECT ON tabularia.* TO <clickhouse-user>;`.

**In the terminal**, the service and the user (replace every `<…>`), then the settings
added to those of step 8:

```bash
export CLICKHOUSE_HOST="<your-service.clickhouse.example>" CLICKHOUSE_USER="<clickhouse-user>" \
  CLICKHOUSE_PASSWORD="<its password>"
printf 'export CLICKHOUSE_HOST=%q CLICKHOUSE_USER=%q CLICKHOUSE_PASSWORD=%q\n' \
  "$CLICKHOUSE_HOST" "$CLICKHOUSE_USER" "$CLICKHOUSE_PASSWORD" >> "$WORK/env"
cat > "$WORK/clickhouse.yaml" <<EOF
externalServices:
  clickhouse:
    enabled: true
    host: "$CLICKHOUSE_HOST"
    port: 8443
    secure: true
    database: tabularia
    username: "$CLICKHOUSE_USER"
    transport: s3
    s3Endpoint: "$STORAGE_ENDPOINT"
    s3NamedCollection: tabularia_s3
secrets:
  clickhousePassword: "$CLICKHOUSE_PASSWORD"
EOF
helm upgrade tabularia infrastructure/helm/tabularia --namespace tabularia \
  --values "$WORK/values.yaml" --values "$WORK/clickhouse.yaml"
```

**Give the engine a memory limit.** A managed ClickHouse often sets none per query, and a large
join or sort then takes memory until the service itself runs out of it. Two more lines under
`clickhouse:` in `clickhouse.yaml` set how much one query of Tabularia may take, and all of them
together, in bytes; the engine then has the server spill to disk before the limit. A third and
two thirds of the service's memory are starting points (on a 16 GB service, as below); add
them and run the `helm upgrade` above again:

```yaml
    maxMemoryUsage: 5000000000
    maxMemoryUsageForUser: 10000000000
```

After a minute, **Administration → Engines** lists ClickHouse. Choose it as your
**Preferred engine** in **Settings**, or as the engine of a flow, and open a datasource in
the **Viewer**: its rows come from ClickHouse. Every later `helm upgrade` takes both
files, in this order.

## 13. Optional: play with sample data

The Docker Compose stack comes with a fictional pasta and bakery company to try Tabularia on:
an order system on PostgreSQL, a CRM on ClickHouse, and a `Sample` folder in Tabularia
built on them. The same on this cluster: the two databases run in `tabularia-deps`, next
to Tabularia's PostgreSQL and Valkey, and a Job fills them, then builds the folder
through Tabularia's API, signed in as the administrator of step 1.

The Job's image is built from the clone and handed to the nodes directly, without the
registry: it runs once and is never downloaded again.

```bash
docker build -t tabularia-sampledb:local infrastructure/sampledb
kind load docker-image tabularia-sampledb:local --name tabularia
kubectl create secret generic sampledb-admin --namespace tabularia-deps \
  --from-literal=email="$ADMIN_EMAIL" --from-literal=password="$ADMIN_PASSWORD"
kubectl apply -f infrastructure/kind/samples.yaml
until kubectl get job sampledb-init --namespace tabularia-deps -o jsonpath='{.status.conditions[*].type}' \
  | grep -qE 'Complete|Failed'; do sleep 5; done
kubectl logs --namespace tabularia-deps job/sampledb-init --tail=1
```

The `until` waits for the Job to end; `kubectl logs --namespace tabularia-deps --follow
job/sampledb-init`, in another terminal, shows it working. The data takes seconds at the
`small` scale; the Job then imports the tables, runs the eleven sample flows once and
makes the views, the reports and the dashboard, about two and a half minutes in all. The
last line is `DONE. The «Sample» folder is ready: …`; a flow that failed is named instead,
and running the Job again (below) retries only those.

Reload Explore. The `Sample` folder holds:

| What | Where | What to expect |
|---|---|---|
| Two connections | `Sample` | *Sample ERP (Postgres)* and *Sample CRM (ClickHouse)*: **Connections** lists them, and a table can be imported from them |
| Three folders | `Sample` | *Flows* (eleven flows, three of them scheduled), *Private tables* (the company's tables and the flows' results), *Public tables* (a calendar, the regions) |
| Four saved views | `Sample` | a click opens each in the **Viewer**: the categories under 30% of margin, the margin as a matrix, the channels that cost the most to serve, the agents of Nord-Ovest |
| Two reports | **Analysis → Reports**, or `Sample` in Explore | *Margin review*: two pages, 2025 against 2024, with a list of categories and the months; *Agent scorecard*: three pages, with an Area list and an Agent list that follows it. **PDF** and **Excel** download them, **Edit** opens them in the designer: [what to look at in them](../capabilities/reports.md#the-sample-reports) |
| A dashboard | **Analysis → Dashboards**, or `Sample` in Explore | *Sales overview*: [tiles that answer a click](../capabilities/dashboards.md#example-sales-overview) |

The reports draw their charts with the chart service, a sidecar of the `documents-worker` pods: if one says
the service does not answer, those pods are not ready yet. As on Docker Compose, the folder has no
permissions on it: other people see it once the administrator shares it. A colleague's
account starts with their [personal folder](../governance/permissions.md#personal-folders)
alone, where they can build but not create connections: to try the samples they need VIEW
on `Sample`, and CONNECT too to import from its two connections.

- **More data**: `SAMPLES_SCALE` in `infrastructure/kind/samples.yaml` is `small`.
  Choose another before the first `apply`: the Job generates the data only into empty
  databases.

  | Scale | Orders and lines | CRM activities | Time | Free disk |
  |---|---|---|---|---|
  | `small` | 30,000 orders, ~100,000 lines | 60,000 | seconds | under 1 GB |
  | `medium` | 1 million orders, ~3.5 million lines | 2 million | a few minutes | a few GB |
  | `robust` | 12 million orders, ~42 million lines | 60 million | longer | ~20 GB |
  | `massive` | as `robust` | **1 billion** | a couple of hours | ~50 GB |

  `massive` is for trying Tabularia at the scale of a billion rows: they are in the
  ClickHouse CRM log, where Tabularia reads large tables best. The generator writes them
  in about an hour, ClickHouse keeps them in ~15 GB, and the «Sample» folder copies them
  into Tabularia in about a quarter of an hour (~12 GB of Parquet in MinIO); the *CRM
  Workload* flow then groups them by agent. The sample flows are made on DuckDB, which
  spills to disk: on Polars, *Top 20 Products by Revenue* needed more than 7 GB at
  `robust`. The volumes' sizes in the manifests do not
  limit anything on kind (its `local-path` storage does not enforce them): what counts is
  the free disk of the computer, under Docker's data directory (on Windows, the drive
  that holds WSL's virtual disk, usually `C:`; on macOS, the disk limit of Docker Desktop
  in **Settings → Resources**). Follow the Job with
  `kubectl logs -f --namespace tabularia-deps job/sampledb-init`.
- **Run it again** (a flow that failed, a folder deleted by mistake, or a new release
  of Tabularia that brings new samples): it duplicates nothing and only adds what is
  missing. `kubectl apply` alone does not start it again, since the Job of the first
  time is still there. For a new release, run the `docker build` and `kind load` above
  first.

  ```bash
  kubectl delete job sampledb-init --namespace tabularia-deps
  kubectl apply -f infrastructure/kind/samples.yaml
  until kubectl get job sampledb-init --namespace tabularia-deps -o jsonpath='{.status.conditions[*].type}' \
    | grep -qE 'Complete|Failed'; do sleep 5; done
  kubectl logs --namespace tabularia-deps job/sampledb-init --tail=1
  ```

- **Volumes made by an older version.** The Job generates data only into empty databases, so
  a sample database made before the customers had a life (before the `stato` and
  `data_acquisizione` of the current `clienti`, see the changelog) keeps its old tables, and
  the models' examples need the new ones. To begin again: delete the `Sample` folder in
  Explore (its tables are copies of the old data), then

  ```bash
  kubectl delete -f infrastructure/kind/samples.yaml
  docker build -t tabularia-sampledb:local infrastructure/sampledb
  kind load docker-image tabularia-sampledb:local --name tabularia
  kubectl apply -f infrastructure/kind/samples.yaml
  ```

  The first command removes the two databases with their volumes (and the secret stays);
  the rest is the beginning of this step again, with the new image.
- **Who reaches the databases**: Tabularia's workers, which already reach
  `tabularia-deps` (step 8), at `sampledb-postgres.tabularia-deps.svc.cluster.local:5432`
  and `sampledb-clickhouse.tabularia-deps.svc.cluster.local:8123`. A network policy keeps
  the scripts and the Container nodes out, as for Tabularia's own database.
- **Remove them**: `kubectl delete -f infrastructure/kind/samples.yaml` and
  `kubectl delete secret sampledb-admin --namespace tabularia-deps`. The `Sample` folder
  stays in Tabularia, with its tables, until you delete it in Explore; its connections
  and the flows that read them then fail.

## 14. Optional: the statistical models, and a tracking server for them (MLflow)

### Turn on a group of models

Nothing is built until an administrator enables a group. What it needs is already done:
`scripts.enabled` in step 8, the private registry (steps 5 and 6) and the scripts bucket
(step 10). Then, in **Administration → Statistical models**, open one group (start with
*Survival* or *Regression*) and press **Enable**. The state goes from **Building** to
**Checking**, where the models are fitted on small reference tables and compared with values
computed outside Tabularia, and then to **Ready**; a group that is not Ready has no nodes in
the palette. Only then the **Models** group appears in the flow editor.

The build is a Job like an environment's image, in the cluster, with the CPU and memory of
`SCRIPTS__BUILD_CPU` and `SCRIPTS__BUILD_MEMORY` (2 CPU and 4Gi by default; they are in
**Administration → Settings**). The R packages are compiled from source, so a group takes
from several minutes to tens of minutes the first time, once per version. On a computer
with 16 GB, shared with the three kind nodes, enable **one group at a time** and wait for
**Ready** before the next one; the boosting group is Python wheels and compiles nothing. The
customer lifetime group also installs the GNU Scientific Library from the Ubuntu archives
during its build, so that build needs access to `archive.ubuntu.com`. The details
(registries, mirrors, the Jobs at run time) are in
[Kubernetes](kubernetes.md#statistical-models); what each state means is in
[Statistical models](../capabilities/models.md#turning-a-group-on-administrators). The
examples on the sample data (step 13) are in [the same page](../capabilities/models.md#parametric-survival).

### A tracking server (MLflow)

The statistical models of a flow can record their runs on an MLflow tracking server, and
the **Predict** node applies a model registered there. Both are optional: without MLflow
the models run all the same (their results stay with the run, and a model node can also
be set to **Continue without MLflow**). Tabularia does not run MLflow, so this step puts
a small one next to it, to try the feature on this cluster.

It runs in **Tabularia's namespace**, as a Deployment of its own. Nothing in the chart
stands in the way: the network policies there limit what the engine, the workers and
the egress proxy may reach, and who may reach the engine and the egress proxy, and none
selects the gateway or an MLflow pod. Only the **gateway** talks to MLflow; the Jobs
that fit the models, in the namespaces of the scripts, never reach it (their network
policy keeps them out of Tabularia's namespace).

Tabularia's namespace allows only non-root pods, and the official MLflow image runs as
root and lacks one package of MLflow's basic authentication (Flask-WTF). Build a small
image on top of it, pinned to the version this was tried with (MLflow 2.22.0), and copy
it into the private registry as in step 6:

```bash
docker build -t 127.0.0.1:5443/tabularia/mlflow:2.22.0 - <<'EOF'
FROM ghcr.io/mlflow/mlflow:v2.22.0
RUN pip install --no-cache-dir 'Flask-WTF==1.2.2'
EOF
export DOCKER_CONFIG="$WORK/docker"
echo "$REGISTRY_PASSWORD" | docker login 127.0.0.1:5443 -u tabularia --password-stdin
docker push 127.0.0.1:5443/tabularia/mlflow:2.22.0
unset DOCKER_CONFIG
```

Then the server. Its administrator is `admin`, with a password made now (and kept, as in
step 1); MLflow also needs a secret key of its own. The Secret holds the settings of its
basic authentication, so the password never goes in an image or a command line. The data
(a SQLite database and the files of the runs) live on a volume:

```bash
export MLFLOW_PASSWORD="$(openssl rand -hex 16)" MLFLOW_SECRET_KEY="$(openssl rand -hex 32)"
printf 'export MLFLOW_PASSWORD=%s\n' "$MLFLOW_PASSWORD" >> "$WORK/env"
kubectl apply -f - <<EOF
apiVersion: v1
kind: Secret
metadata:
  name: mlflow-auth
  namespace: tabularia
type: Opaque
stringData:
  flask-secret-key: "$MLFLOW_SECRET_KEY"
  basic_auth.ini: |
    [mlflow]
    default_permission = READ
    database_uri = sqlite:////data/basic_auth.db
    admin_username = admin
    admin_password = $MLFLOW_PASSWORD
    authorization_function = mlflow.server.auth:authenticate_request_basic_auth
---
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: mlflow-data
  namespace: tabularia
spec:
  accessModes: [ReadWriteOnce]
  resources:
    requests:
      storage: 5Gi
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: mlflow
  namespace: tabularia
spec:
  replicas: 1
  strategy:
    type: Recreate
  selector:
    matchLabels:
      app: mlflow
  template:
    metadata:
      labels:
        app: mlflow
    spec:
      imagePullSecrets:
        - name: registry
      securityContext:
        runAsNonRoot: true
        runAsUser: 1000
        runAsGroup: 1000
        fsGroup: 1000
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: mlflow
          image: tabularia-registry:5000/tabularia/mlflow:2.22.0
          args:
            - mlflow
            - server
            - --host=0.0.0.0
            - --port=5000
            - --backend-store-uri=sqlite:////data/mlflow.db
            - --serve-artifacts
            - --artifacts-destination=/data/artifacts
            - --app-name=basic-auth
          env:
            - name: MLFLOW_AUTH_CONFIG_PATH
              value: /auth/basic_auth.ini
            - name: MLFLOW_FLASK_SERVER_SECRET_KEY
              valueFrom:
                secretKeyRef:
                  name: mlflow-auth
                  key: flask-secret-key
            - name: HOME
              value: /tmp
          ports:
            - containerPort: 5000
          readinessProbe:
            httpGet:
              path: /health
              port: 5000
          resources:
            requests: { cpu: 100m, memory: 512Mi }
            limits: { memory: 1Gi }
          securityContext:
            allowPrivilegeEscalation: false
            capabilities:
              drop: [ALL]
          volumeMounts:
            - { name: data, mountPath: /data }
            - { name: auth, mountPath: /auth, readOnly: true }
      volumes:
        - name: data
          persistentVolumeClaim:
            claimName: mlflow-data
        - name: auth
          secret:
            secretName: mlflow-auth
---
apiVersion: v1
kind: Service
metadata:
  name: mlflow
  namespace: tabularia
spec:
  selector:
    app: mlflow
  ports:
    - port: 5000
      targetPort: 5000
EOF
kubectl rollout status deployment/mlflow --namespace tabularia
```

The last command waits until the pod is ready (a minute at most; the first time it
creates its databases on the volume, and it can fail once and be restarted by Kubernetes
while its worker processes create them at the same time: the pod is ready on the second
start, with nothing to do). The administrator's password is read when MLflow
creates its authentication database, the first time: to change it later, remove the
volume (see below) and start again.

**Check:** open MLflow from your computer, in a second terminal (it keeps running until
you press Ctrl+C):

```bash
kubectl port-forward --namespace tabularia service/mlflow 5000:5000
```

and open **http://localhost:5000** in the browser (on Windows, in the browser of
Windows). It asks for a user and a password: `admin` and `$MLFLOW_PASSWORD` (`echo
"$MLFLOW_PASSWORD"` in the first terminal).

**Connect it to Tabularia.** In **Explore**, open a folder you may use (your own, the one
named after you: the **New** menu of the first page, with the list of all folders, has no
connection in it), then **New → New connection**, type **MLflow**, and fill in:

| Field | Value |
|---|---|
| Tracking URI | `http://mlflow.tabularia.svc:5000` |
| Authentication | **User and password (basic)** |
| Username | `admin` |
| Password | the value of `$MLFLOW_PASSWORD` |
| Address for the browser | `http://localhost:5000` (the address of the port-forward above, so the links to MLflow in the results open it) |

Press **Test connection**: it says that the server answers, the credentials work, MLflow
2.22.0, and that the model registry and the artifact proxy are available. Then save. A
model node of a flow can now choose this connection in its **MLflow** block (see
[Statistical models](../capabilities/models.md#mlflow) and
[MLflow connections](../connections/mlflow.md)). The address is plain HTTP, inside the
cluster: the credentials do not leave it.

> [!WARNING]
> This server is for trying the feature: SQLite on one volume, one replica, plain HTTP.
> For real use, give MLflow a PostgreSQL database for its backend store, a bucket for the
> artifacts and TLS, and run it as your company runs its other services.

**Remove it:**

```bash
kubectl delete service/mlflow deployment/mlflow persistentvolumeclaim/mlflow-data secret/mlflow-auth --namespace tabularia
```

The volume holds the runs: deleting it deletes them. A connection that still points at
the server fails its test until you delete it in Explore. The image stays in the private
registry (the one of step 6 does not delete images); it is harmless, and goes with the
registry when you remove the cluster.

## 15. Optional: flows in Git, with a Git server in the cluster (Gitea)

A flow has a draft and a published version, and the published versions can go through a Git
repository: a development installation writes every publication to a branch, the team reviews
it in a merge request, and production follows the branch it merges into
([From a draft to production](../capabilities/flows-to-production.md), and the details in
[Flows in Git](../integrations/git.md)). This step puts a small Git server, Gitea, in the
cluster to try it without an account anywhere.

In a company the two roles are two installations, each with its own database. Here one
installation plays both, one after the other: first it **writes** the branch `dev`, then a
merge request takes `dev` into `main`, then it **follows** `main`, and a commit made on `main`
in Gitea changes the flow in Tabularia within seconds.

**The server.** Gitea runs in the dependencies' namespace, as a Deployment of its own, with
its data (a SQLite database and the repositories) on a volume. It is the image that runs as
a user, pinned to the version this was tried with (Gitea 1.24.6). Its administrator is
`flows`, with a password made now (and kept, as in step 1). It may call web hooks only on
the cluster's own addresses (`*.svc`):

```bash
export GITEA_PASSWORD="$(openssl rand -hex 16)"
printf 'export GITEA_PASSWORD=%s\n' "$GITEA_PASSWORD" >> "$WORK/env"
kubectl apply -f - <<'EOF'
apiVersion: v1
kind: PersistentVolumeClaim
metadata: { name: gitea-data, namespace: tabularia-deps }
spec:
  accessModes: [ReadWriteOnce]
  resources: { requests: { storage: 1Gi } }
---
apiVersion: apps/v1
kind: Deployment
metadata: { name: gitea, namespace: tabularia-deps }
spec:
  replicas: 1
  strategy: { type: Recreate }
  selector: { matchLabels: { app: gitea } }
  template:
    metadata: { labels: { app: gitea } }
    spec:
      securityContext:
        runAsNonRoot: true
        runAsUser: 1000
        runAsGroup: 1000
        fsGroup: 1000
        seccompProfile: { type: RuntimeDefault }
      containers:
        - name: gitea
          image: gitea/gitea:1.24.6-rootless
          ports: [{ containerPort: 3000 }]
          env:
            - { name: GITEA__security__INSTALL_LOCK, value: "true" }
            - { name: GITEA__database__DB_TYPE, value: sqlite3 }
            - { name: GITEA__server__ROOT_URL, value: "http://localhost:3000/" }
            - { name: GITEA__server__DISABLE_SSH, value: "true" }
            - { name: GITEA__service__DISABLE_REGISTRATION, value: "true" }
            - { name: GITEA__webhook__ALLOWED_HOST_LIST, value: "*.svc" }
          securityContext:
            allowPrivilegeEscalation: false
            capabilities: { drop: [ALL] }
          resources:
            requests: { cpu: 50m, memory: 128Mi }
            limits: { memory: 384Mi }
          volumeMounts:
            - { name: data, mountPath: /var/lib/gitea }
            - { name: data, mountPath: /etc/gitea, subPath: conf }
      volumes:
        - { name: data, persistentVolumeClaim: { claimName: gitea-data } }
---
apiVersion: v1
kind: Service
metadata: { name: gitea, namespace: tabularia-deps }
spec:
  selector: { app: gitea }
  ports: [{ port: 3000, targetPort: 3000 }]
EOF
kubectl rollout status deployment/gitea --namespace tabularia-deps
```

**The user, its token and the repository.** The administrator is made with Gitea's own
command. Tabularia gets a token that may only read and write repositories, kept in
`$WORK/env`. In a second terminal, open Gitea from your computer (it keeps running until you
press Ctrl+C):

```bash
kubectl exec --namespace tabularia-deps deploy/gitea -- gitea admin user create --username flows \
  --password "$GITEA_PASSWORD" --email flows@example.com --admin --must-change-password=false
export GITEA_TOKEN="$(kubectl exec --namespace tabularia-deps deploy/gitea -- \
  gitea admin user generate-access-token --username flows --token-name tabularia --scopes write:repository --raw)"
printf 'export GITEA_TOKEN=%s\n' "$GITEA_TOKEN" >> "$WORK/env"
```

```bash
kubectl port-forward --namespace tabularia-deps service/gitea 3000:3000
```

Back in the first terminal, the repository `flows`, private, with a first commit on `main`
(a README): a branch made later starts from it, so the two share a history and a merge
request between them can be opened:

```bash
curl -s -X POST http://localhost:3000/api/v1/user/repos -u "flows:$GITEA_PASSWORD" \
  -H 'Content-Type: application/json' \
  -d '{"name": "flows", "private": true, "auto_init": true, "default_branch": "main"}' | grep -o '"full_name":"flows/flows"'
```

It prints `"full_name":"flows/flows"`. Open **http://localhost:3000** in the browser (on
Windows, in the browser of Windows) and sign in as `flows` with `$GITEA_PASSWORD`
(`echo "$GITEA_PASSWORD"`): the repository holds its README.

**Tabularia may reach a server over plain HTTP.** Gitea answers over HTTP inside the
cluster, and Tabularia refuses an `http://` repository unless the chart allows it (the token
would travel in clear: here it never leaves the cluster). One more file of settings, and the
`helm upgrade` takes it after the others (with `$WORK/clickhouse.yaml` between them if you did
step 12):

```bash
cat > "$WORK/git.yaml" <<'EOF'
git:
  allowHttp: true
EOF
helm upgrade tabularia infrastructure/helm/tabularia --namespace tabularia \
  --values "$WORK/values.yaml" --values "$WORK/git.yaml"
kubectl rollout status deployment/tabularia-tabularia-gateway --namespace tabularia
kubectl rollout status deployment/tabularia-tabularia-orchestrator --namespace tabularia
```

**Development writes `dev`.** In **Administration → Git**, choose **Write my published flows
to a branch**, turn on **Commit every publication to the repository**, and fill in:

| Field | Value |
|---|---|
| Repository address | `http://gitea.tabularia-deps.svc:3000/flows/flows.git` |
| Branch | `dev` |
| Folder | `tabularia` |
| User name | `flows` |
| Token | the value of `$GITEA_TOKEN` (`echo "$GITEA_TOKEN"`) |

Press **Check the connection**: it says that the branch «dev» is not there yet and that the
first commit makes it from «main». **Save**, and confirm: Tabularia writes every published
flow in one commit, and the panel shows it as the latest commit within seconds. In Gitea, the
branch `dev` now holds the folder `tabularia`, one JSON file per published flow, and the file
`.tabularia-writer` that names this installation. Change a flow and **Publish** it: one more
commit, with your name as its author and the publication's message.

**Review.** In Gitea, open **New Pull Request** from `dev` into `main`, look at the files,
**Create Pull Request**, then **Create merge commit**. This is the step a team does before anything reaches production.

**Production follows `main`.** In **Administration → Git**, choose **Follow a branch**, set
the branch to `main`, **Save** and confirm. Within a minute the panel counts the files applied
(**Files applied**), and the flows are marked **from Git**: in Explore they cannot be renamed,
moved or deleted, and the editor opens them read only, with the branch they follow.

**The web hook**, so that a commit arrives in seconds instead of within the minute. In the
panel press **Generate a secret**; it is shown once. Read it into the terminal (paste it, then
Enter; it is not shown), and add the hook to the repository:

```bash
read -rs WEBHOOK_SECRET
curl -s -o /dev/null -w '%{http_code}\n' -X POST http://localhost:3000/api/v1/repos/flows/flows/hooks \
  -H "Authorization: token $GITEA_TOKEN" -H 'Content-Type: application/json' \
  -d "{\"type\": \"gitea\", \"active\": true, \"events\": [\"push\"], \"config\": {\"content_type\": \"json\",
       \"url\": \"http://tabularia-tabularia-gateway.tabularia.svc:8000/git/webhook\", \"secret\": \"$WEBHOOK_SECRET\"}}"
unset WEBHOOK_SECRET
```

It prints `201`. The hook calls the gateway's service directly, inside the cluster.

**A change made in Git.** In Gitea, on `main`, open one flow's file under `tabularia/`, press
the pencil, change its `"description"`, and commit directly to `main`. Within a few seconds
the flow in Tabularia has the new description, and its versions show one more, published
«from Git» with the commit. Rename or move the file in Gitea and the same flow follows it;
delete it and the flow goes to the trash.

**Remove it.** First turn Git off in **Administration → Git** (turn off the switch and save):
the flows that came from Git become ordinary flows again. Then:

```bash
kubectl delete service/gitea deployment/gitea persistentvolumeclaim/gitea-data --namespace tabularia-deps
helm upgrade tabularia infrastructure/helm/tabularia --namespace tabularia --values "$WORK/values.yaml"
```

The `helm upgrade` without `$WORK/git.yaml` takes back the permission for plain HTTP. The
volume holds the repository: deleting it deletes it.

> [!WARNING]
> This server is for trying the feature: plain HTTP, SQLite, one replica. A company's
> installations use its GitLab or GitHub over HTTPS (with `git.caCert` for a certificate of its
> own authority), a token limited to the one repository, a protected `main`, and two
> installations: one that writes, one that follows.

## 16. Optional: a semantic model

A [semantic model](../capabilities/semantic-models.md) says once what the data means, and is then
asked in its own words by people who need not read its tables. This step builds a small one on the
sample data of step 13, asks it, writes it as a table, and keeps a second person to the rows
their row rule allows. It needs only the browser, and a second account.

**Switch the semantic models on.** They are a work in progress, off by default. In **Administration →
Settings**, group «Semantic models (work in progress)», switch it on and save, then reload the page: «New →
Semantic model» appears. (Or install with `--set semantic.previewEnabled=true`.)

**A folder for the model.** In Explore, open `Sample` and make a folder `Models` in it
(**New → Folder**). The model and its table will live there, so that the second person can be
given this folder alone.

**The second person.** In **Administration → Users**, **Create user**: an e-mail you choose, such
as `colleague@example.com`, and a password of your own. Give it **VIEW** on the `Models` folder
and on nothing else ([permissions](../governance/permissions.md)). Keep its e-mail: the rule below
names it.

**The model.** In `Models`, **New → Semantic model**, and rename it «Sales».

1. In the **Diagram** tab, drag `order_rows` (folder `Private tables`) onto the canvas: it is the
   **facts**. Drag `products` and `orders` (both in `Private tables`), then `calendar` (folder
   `Public tables`): they stay loose (dashed edge, «Not joined») until you join them.
2. Draw each join by dragging a column of a table of the model onto a column of a loose one:
   `prodotto_id` of `order_rows` onto `id` of `products`; `ordine_id` of `order_rows` onto `id` of
   `orders`; and, from `orders`, `data_ordine` onto `giorno` of `calendar`. Nothing is joined
   for you: the warning next to **Verify** counts the tables still loose. Check the pairs of each
   arrow in the inspector.
3. With the buttons that show on a column, add these **attributes**: `products.categoria` as
   *Category*, `orders.canale` as *Channel*, `orders.data_ordine` as *Order date* (a date one: it
   gets its year, quarter, month, day and week), and `calendar.nome_giorno` as *Weekday*. Rename
   them in the inspector if the buttons named them after their columns.
4. Add two **measures** (the plus on the measures' list): *Quantity*, `SUM([order_rows.quantita])`,
   and *Revenue*, `SUM([order_rows.quantita] * [order_rows.prezzo_unitario])`, with the format
   `#,##0.00 €`. Add a third, *Orders*, `COUNTDISTINCT([order_rows.ordine_id])`.
5. **Save**, then **Verify**: «The model is fine: no problem, no repeated keys». A repeated key
   would be a warning naming the table.

**Ask it.** In the **Question** tab put *Revenue* in **Values** and *Category* in **Rows**, and
**Ask**: one row for each category of the catalogue. Take away *Category*: a single row, the total.
To check it against the data, write a SQL script on the catalogue in `Models`
(`SELECT sum(quantita * prezzo_unitario) FROM "order_rows"`): its result is the same number, to
the cent. Then ask *Revenue* by *Order date.year* and by *Channel* with a filter on the year,
and see that *Orders* by *Order date.month* adds up to the number of orders in `orders`. Put
*Channel* in **Columns** and *Category* in **Rows**: *Revenue* becomes a grid, a column for each
channel, empty where a category was not sold through one; each row's cells, added up, give that
category's *Revenue* in the question without columns. The date *Order date* came with its
hierarchy, *Order date* (year › month › day, in the model's **Hierarchies**): drag it from the
list in the Question tab into **Rows** and click a year in the answer: its months open under it,
and the year stays where it is with its own number. Click a month for its days, the year again to
close it; *Revenue* of the months of a year adds up to the year's.

**Days in their order.** Ask *Orders* by *Weekday*: the days come out alphabetically, Friday
first. Add the attribute `calendar.giorno_settimana` (1 for Monday to 7 for Sunday) as *Weekday
number*, then select *Weekday* and, in its inspector, set **Sort by** to *Weekday number*:
asked again, the days run from Monday to Sunday, and the number is not a column of the answer.

**A measure that looks outside its cell.** Add measures whose formula names another measure
inside a function (the formula field of a measure offers the functions a model has):
*Share of revenue*, `PERCENT([Revenue])`, format `0.0%`; *Revenue to date*,
`YTD([Revenue])`; *Revenue a year ago*, `PREVIOUSYEAR([Revenue])`. Save and ask them with
*Order date.year* and *Order date.month* in **Rows**, with a filter on the year of your
choice: *Share of revenue* is each month's share of its year, *Revenue to date* adds the year up
to each month and starts again in January, and *Revenue a year ago* is the same month of the
year before, empty where it had no orders. With *Category* alone in **Rows**, *Share of
revenue* adds up to 100 %; `TOTAL([Revenue])` would show the grand total on every line, and
`[Revenue] / PREVIOUSYEAR([Revenue]) - 1` is the change on the year before.

**Publish, and ask as someone who cannot read the tables.** **Publish**, and sign in as the
second person in another browser (or a private window): they see `Models`, open «Sales» and ask
the same questions, though `Private tables` is not theirs and `order_rows` is not in their
Explore. The model reads with the rights of the person who published it. In the audit log, the
administrator sees one `semantic_model.query` for each question.

**A measure that does not add across time.** The sample has orders, not stocks, but a
semi-additive measure shows what it does on any measure. Add a measure *Quantity, last day*,
`SUM([order_rows.quantita])`, and in its inspector, under **Semi-additive**, **Add an attribute**:
*Order date*, **Last value**. Save and ask *Quantity* and *Quantity, last day* by
*Order date.month*: the first is the month's total, the second is the quantity of the **last
day with orders** of the month. Ask them by *Order date.day*: the two columns are equal, since
each day is its own last day. Add a second item, *Channel*, **Sum**, and see the order of the
list in the explanation under it: the list is worked from the last item to the first, and
swapping the two items can change the figure.

**Written as a table.** In the top bar set the mode to **Materialized**, name the output
«Sales, joined» and choose the `Models` folder, **Publish**, then **Refresh now**. The
**Materialized table** section shows the run and then the datasource: it is in Explore, in
`Models`, with one row for each order line. Open **Lineage**, centre it on «Sales» and see its
four tables on the left, the table it wrote on the right, and, if you have a flow group with a
**Semantic model** cell, the group above it. Ask a question again: the answer comes from the
written table (the same figures), until the model is published again.

**An aggregate.** In the **Aggregates** group of the model, **Add an aggregate**, name it
«By category» and give it the grain *Category*. **Publish**, then **Refresh now**: the group says
«Written for version N» with a few rows (one for each category), written by the same run as the
table. Ask *Revenue* by *Category* as before, with **Show chain**: it says the question was read
from the aggregate «By category», with the figure of the question without it. Ask *Revenue* by
*Channel*: *Channel* is not in the grain, so the table is read and the chain names no aggregate.
Ask *Orders* by *Category* (a distinct count at exactly the grain) and then *Orders* with no
attribute: the first is read from the aggregate, the second from the table, since distinct counts
cannot be added across categories.

**A row rule.** The rule needs a table of who may see what, which you make with a SQL script on
the catalogue, in `Private tables`. A script on the catalogue reads at least one datasource, so
each line takes its one row from a single day of `calendar`:

```sql
SELECT 'you@example.com' AS utente, '*' AS canale FROM "calendar" WHERE giorno = DATE '2024-01-01'
UNION ALL
SELECT 'colleague@example.com', 'Online' FROM "calendar" WHERE giorno = DATE '2024-01-01'
```

with your administrator's e-mail and the colleague's in place of the two examples. In its
**Datasource** card, name it `model_permissions`, **Save** and **Refresh now**. Back in the
model, **Add a row rule**: attribute *Channel*, permissions datasource `model_permissions`,
*who* `utente`, *value* `canale`, and **Publish**. It is refused: the table is written in a
folder that the colleague can read and the colleague has only `Online`, so the message names them.
That is the rule that keeps the written table from showing everything to someone who must not
see it. Set the mode back to **Live**, **Publish**, and ask *Revenue* by *Channel* as each person:
you see every channel, the colleague only `Online`. Take the colleague's row out of
`model_permissions` (edit the SQL, **Save**, **Refresh now**): the colleague's next question
says «No rows are visible to you in this model», with no new publication.

**Remove it.** Delete the model in Explore (it goes to the trash; the table it wrote stays, as
a datasource), then the datasources `Sales, joined` and `model_permissions`, the SQL scripts and
the `Models` folder, and the second user in **Administration → Users**.

## What this cluster shows

| Here | In a company's cluster |
|---|---|
| metrics-server with `--kubelet-insecure-tls` | the metrics-server of the cluster, usually already there on a managed one |
| Calico (or Cilium) in place of kind's network plugin | the network plugin of the company's cluster: Calico, Cilium or the cloud provider's, with network policies on |
| `certs.d` mounted on the kind nodes | the authority installed on the nodes by the platform team (node image, DaemonSet) |
| `registry:2.8.3` with a password | Harbor, GitLab, the cloud provider's registry |
| `0.0.0.0/0` in `egressCIDRs` | the ranges of the company's databases and services |
| the registry's address in `userCodePrivateCIDRs` | the private ranges of the company's registry and services the scripts must reach; none when they are public |
| the policy in `tabularia-deps` | a managed database and queue on private addresses, which the scripts cannot reach unless listed in `userCodePrivateCIDRs` |
| PostgreSQL, Valkey and MinIO in `tabularia-deps` | managed services, or the company's own charts; the cloud bucket of step 7 is already what a company uses |
| the ingress on `localhost:8080` | the company's ingress, with TLS and a host name |
| the notebooks on `notebooks.localhost:8080` | a host name of their own next to the interface's (`notebooks.example.com`), with its certificate |
| Gitea in `tabularia-deps` over plain HTTP, one installation that writes and then follows (step 15) | the company's GitLab or GitHub over HTTPS, a development installation that writes and a production one that follows |

PostgreSQL here keeps its data on a volume of the node it runs on (kind's local storage):
draining that node (`kubectl drain`) stops it, and Tabularia with it, until the node is
back (`kubectl uncordon`); the sign-in then answers that the database is not answering.
Tabularia's own components move from node to node one pod at a time, as their
PodDisruptionBudgets allow. A company's PostgreSQL is a managed service, or replicated by
an operator, and survives a drain.

When something is refused, Tabularia says which side: a build that cannot push names
`scripts.registry.caCert`; a script whose image a node cannot download fails in about
half a minute saying whether the credentials, the certificate or the image is the
problem.

## Upgrade it

Set `VERSION` to the new release (in this terminal and in `$WORK/env`), copy its five
images into the registry as in step 6, then follow
[Upgrading Tabularia](upgrading.md): the commands of its minikube part work here too,
since PostgreSQL is in the same namespace `tabularia-deps`. On Windows, run them in the
Ubuntu terminal and take the blocks for Linux and macOS, not the PowerShell ones. MinIO's
volume, like PostgreSQL's, lives as long as the cluster.

## Remove it

```bash
kind delete cluster --name tabularia
docker rm -f tabularia-registry
rm -rf "$WORK"
```

kind clusters are made to be thrown away: if one does not come back after the computer
restarts, remove it and run the guide again.

## When something goes wrong

- **The nodes stay `NotReady`**: the network plugin is not running yet.
  `kubectl get pods --namespace kube-system` shows the `calico-node` (or `cilium`) pods
  and why they wait; an image still downloading takes a few minutes.
- **`kind create cluster` stops while a worker joins**, or a node's kubelet never starts,
  and `docker logs <node>` says *too many open files* or *failed to create fsnotify
  watcher*: the computer's inotify limits are used up, which happens when another kind
  cluster, or an editor that watches many files, is running. Raise them with
  `sudo sysctl fs.inotify.max_user_instances=512 fs.inotify.max_user_watches=524288`
  (or stop the other cluster), delete the cluster and create it again.
- **`kind create cluster` fails on the port**: something already listens on 8080. Change
  `hostPort` in `$WORK/kind.yaml` and open that port instead.
- **A Container node, or Try in the cluster, says the nodes do not trust the
  registry's certificate**: the authority is missing from `certs.d` for that address
  (step 3); a registry under another name needs a folder of its own there.
- **http://localhost:8080 does not answer** while every pod is `Running`: the ingress
  controller runs on a worker. `kubectl get pods --namespace ingress-nginx -o wide` shows
  its node; run the `patch` of step 4 again.
- **Pods in `ErrImagePull`**: `kubectl describe pod <name> --namespace <namespace>` says
  why. *x509* means the nodes do not trust the registry (step 3 and the `extraMounts`
  of step 4); *401* or *unauthorized*, a missing or wrong `registry` Secret in that
  namespace.
- **A build fails with "not pushed"**: the message says the certificate
  (`scripts.registry.caCert`) or the credentials (the `registry` Secret of
  `tabularia-script-builds`).
- **A build fails and the end of its log shows `dial tcp` to the registry's address
  with a timeout**: the scripts' network policy does not let the builds reach it. The
  registry's address can change when the computer restarts: run the `REGISTRY_IP`
  command of step 8 again, fix `userCodePrivateCIDRs` in `$WORK/values.yaml`, and run
  `helm upgrade` again.
- **Workers time out on Valkey or MinIO**: a network policy blocks them. The chart allows
  the namespaces of the hosts in `externalServices`; check that those hosts end in
  `.svc.cluster.local`.
- **Uploads or previews fail with a storage error** (*403*, *Access Denied*,
  *SignatureDoesNotMatch*, *NoSuchBucket*) with a cloud bucket: check the endpoint,
  region, bucket and both keys of step 7 (and, on Scaleway, the key's preferred
  project), fix `$WORK/values.yaml`, and run `helm upgrade` again.
- **Flows on ClickHouse fail reading the data** (*Access Denied*, *named collection does
  not exist*): check the named collection of step 12 and its `GRANT`, and that
  `s3Endpoint` is the bucket's address as the ClickHouse service sees it.
- **A variable is empty in a new terminal**: run `source "$WORK/env"` (and set `WORK`
  first if it is empty too).
- **Saving the Git settings says the URL must begin with `https://`**: the chart does not allow
  plain HTTP yet. Run the `helm upgrade` of step 15 with `$WORK/git.yaml`.
- **A commit in Gitea arrives only after a minute**: the web hook is not delivered. In Gitea,
  the repository's **Settings → Webhooks** lists the deliveries and their answers: *401* is a
  secret that is not the panel's (make a new one in the panel and give it to the hook again);
  *webhook can only call allowed HTTP servers* is the hook's address outside `*.svc`. The
  minute's reading goes on meanwhile.
- **The sample Job's pod is in `ErrImageNeverPull`**: the image is not on that node.
  Run the `kind load` of step 13 again, with the cluster's name, then delete the Job and
  apply the file again. It waits in `Init` while the databases start: `kubectl logs
  --namespace tabularia-deps job/sampledb-init -c wait-for-databases` says which one.
