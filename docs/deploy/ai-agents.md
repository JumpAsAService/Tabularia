<!-- {% raw %} GitHub Pages: no Liquid in this page -->
# Install Tabularia with an AI agent

If you have an AI agent that can run commands on your computer, it can install Tabularia
for you. This page is written for the agent: it says what to ask you, what to run, how to
check each step, and what it must never touch.

**If you are the person**, paste this to your agent:

```text
Install Tabularia on this computer.
Follow this guide step by step, and keep to its rules:
https://raw.githubusercontent.com/JumpAsAService/Tabularia/main/docs/deploy/ai-agents.md
Ask me before you install any software or change my system.
```

You get Tabularia in your browser at `http://localhost:8080`, open to this computer only, with
you as its administrator. You need a computer with 16 GB of memory and 20 GB of free disk; most
of the time goes into downloads. Read what your agent asks to run before you allow it, as with
any other task.

**Everything below is for the agent.**

## Rules

1. **Ask before you change the system.** Installing software, `sudo`, changing Docker's settings,
   restarting Docker or the computer: say what and why, and wait for a yes. The commands of steps 2
   to 6 write only in the folder `~/tabularia-local` and in Docker, and the person's request
   covers them.
2. **What was already on the computer stays as it is.** Never stop, remove or change a container,
   volume, image, cluster, file or program that you did not create in this installation. Never run
   `docker system prune`, `docker volume prune` or the like. If a name or a port is taken, choose
   another one: do not free it.
3. **Keep the secrets out of the conversation.** The passwords and keys are generated into files
   that only the person can read. Do not print those files, do not repeat their contents, and do
   not send them anywhere. Tell the person where the password is instead.
4. **Do not go on after a failed check.** Every step ends with one. If it fails, read
   [When something goes wrong](#when-something-goes-wrong), and if that does not solve it, stop
   and report the command and its error.
5. **Do not open Tabularia to the network.** It listens on `127.0.0.1` without https. If other
   people must use it, that is an [installation on a cluster](#on-a-kubernetes-cluster).
6. **Do not invent values.** Use the ones of this page. What it does not say is in the
   [configuration reference](../configuration.md).

## Choose the way

| The person wants | Do |
|---|---|
| Tabularia on this computer, to use it or try it | **The steps below.** The default when they did not say |
| Tabularia for a team, or on a Kubernetes cluster they have | [On a Kubernetes cluster](#on-a-kubernetes-cluster) |
| To change Tabularia's code | [Docker Compose](../getting-started-docker-compose.md): it builds the images from the repository, with development settings |

The steps below make a small Kubernetes cluster inside Docker with [kind](https://kind.sigs.k8s.io)
and install a published release in it with Helm, with its database, queue and object storage.
Everything lives in one Docker container: nothing else on the computer changes, and deleting it
takes everything away.

## 1. Look before you start

Run the commands in **bash**, on Linux or macOS. On Windows run them inside WSL 2 (Ubuntu),
in the Linux home folder and not under `/mnt/c`. If WSL is missing, tell the person what
[the kind guide says about Windows](kind.md#windows): setting it up takes an administrator and a
restart, so it is theirs to do.

These commands only read:

```bash
for tool in docker kind kubectl helm openssl curl tar; do
  command -v "$tool" >/dev/null && echo "$tool: found" || echo "$tool: MISSING"
done
docker info --format 'Docker {{.ServerVersion}}, {{.NCPU}} CPUs, {{.MemTotal}} bytes of memory'
kind version
df -h "$HOME" | tail -1
ls -d "$HOME/tabularia-local" 2>/dev/null
kind get clusters
docker ps --format '{{.Names}}: {{.Ports}}'
curl -s -o /dev/null http://127.0.0.1:8080/ ; echo "port 8080: curl exit $? (7 = free)"
```

Go on when all of this is true:

- **No tool is missing**, and `docker info` answers. For a missing one, propose the official
  instructions to the person and wait for their yes:
  [Docker](https://docs.docker.com/get-started/get-docker/),
  [kind](https://kind.sigs.k8s.io/docs/user/quick-start/#installation) (0.27 or later),
  [kubectl](https://kubernetes.io/docs/tasks/tools/), [Helm](https://helm.sh/docs/intro/install/).
  If Docker is installed and does not answer, ask the person to start it.
- **Docker has 8 GB of memory or more** (8000000000 bytes; 12 GB or more is comfortable) and
  4 CPUs. Docker Desktop has a limit of its own, in **Settings → Resources**: the person raises it.
- **20 GB of disk are free.**
- **`~/tabularia-local` does not exist.** If it does, this guide was started before. Do not delete
  it and do not repeat step 2: the folder holds the keys of that installation. Go to step 3, whose
  commands can all be run again.
- **No cluster is called `tabularia-local`.** If one is and the folder is missing, it is not
  yours: use another name in step 2.
- **Port 8080 is free.** If it is not, use another one in step 2, such as 8090.

## 2. Ask, then write the settings

Ask the person two things:

1. the **e-mail address** to sign in with as the administrator (nothing is sent to it);
2. whether they want the **sample data**: an imaginary pasta maker, with flows, reports and a
   dashboard ready to open. Suggest yes for a first look.

Put the address in the first line, change the name or the port if step 1 said so, and run this
**once**:

```bash
ADMIN_EMAIL='<administrator e-mail>'
CLUSTER=tabularia-local
PORT=8080
VERSION=1.5.11

umask 077
mkdir "$HOME/tabularia-local" && cat > "$HOME/tabularia-local/env" <<END
export WORK="$HOME/tabularia-local"
export KUBECONFIG="$HOME/tabularia-local/kubeconfig"
export VERSION="$VERSION" CLUSTER="$CLUSTER" PORT="$PORT"
export ADMIN_EMAIL="$ADMIN_EMAIL"
export ADMIN_PASSWORD="$(openssl rand -hex 12)"
export DB_PASSWORD="$(openssl rand -hex 24)"
export STORAGE_KEY="$(openssl rand -hex 24)"
export SCRIPTS_KEY="$(openssl rand -hex 24)"
export JWT_SECRET="$(openssl rand -hex 32)"
export FERNET_KEY="$(openssl rand -base64 32 | tr '+/' '-_')"
END
```

**Check:** `ls -l ~/tabularia-local/env` shows a file that only its owner can read (`-rw-------`).

Every block from here on begins by reading that file, so each one works in a shell of its own.
`KUBECONFIG` points at a file of this installation: the person's own `~/.kube/config`, and the
cluster it is set on, are not touched. If a command that waits takes longer than your tool
allows, run it again: it picks up where things are.

## 3. Download the release and create the cluster

```bash
. "$HOME/tabularia-local/env"
mkdir -p "$WORK/release"
curl -fsSL "https://github.com/JumpAsAService/Tabularia/archive/refs/tags/v$VERSION.tar.gz" \
  | tar -xz -C "$WORK/release" --strip-components=1
cat > "$WORK/kind.yaml" <<END
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
nodes:
  - role: control-plane
    extraPortMappings:
      - { containerPort: 80, hostPort: $PORT, listenAddress: "127.0.0.1" }
END
kind get clusters 2>/dev/null | grep -qx "$CLUSTER" \
  || kind create cluster --name "$CLUSTER" --config "$WORK/kind.yaml" --wait 5m
```

Then the ingress controller, which brings the browser's traffic to Tabularia:

```bash
. "$HOME/tabularia-local/env"
kubectl label node --all ingress-ready=true --overwrite
kubectl apply -f https://kind.sigs.k8s.io/examples/ingress/deploy-ingress-nginx.yaml
kubectl rollout status deployment ingress-nginx-controller --namespace ingress-nginx --timeout=10m
```

**Check:** the node is `Ready`, and the address answers `404`, since nothing is behind it yet:

```bash
. "$HOME/tabularia-local/env"
kubectl get nodes
curl -s -o /dev/null -w '%{http_code}\n' "http://localhost:$PORT/"
```

## 4. The database, the queue and the storage

```bash
. "$HOME/tabularia-local/env"
kubectl create namespace tabularia-deps --dry-run=client -o yaml | kubectl apply -f -
kubectl create secret generic postgres --namespace tabularia-deps \
  --from-literal=password="$DB_PASSWORD" --dry-run=client -o yaml | kubectl apply -f -
kubectl create secret generic minio --namespace tabularia-deps \
  --from-literal=root-password="$STORAGE_KEY" --from-literal=scripts-key="$SCRIPTS_KEY" \
  --dry-run=client -o yaml | kubectl apply -f -
kubectl apply -f "$WORK/release/infrastructure/minikube/dependencies.yaml"
kubectl apply -f "$WORK/release/infrastructure/kind/storage.yaml"
kubectl wait --for=condition=Available deployment --all --namespace tabularia-deps --timeout=10m
kubectl wait --for=condition=Complete job/minio-setup --namespace tabularia-deps --timeout=5m
```

**Check:** the last two commands end with `condition met` for `minio`, `postgres`, `valkey` and
`minio-setup`.

## 5. Install Tabularia

One copy of each part, and memory limits in proportion to what Docker has: the chart's own values
are for a cluster of several machines.

```bash
. "$HOME/tabularia-local/env"
umask 077
DOCKER_MIB=$(( $(docker info --format '{{.MemTotal}}') / 1048576 ))
share() { m=$(( DOCKER_MIB / $1 )); [ "$m" -gt "$2" ] && m=$2; [ "$m" -lt 1024 ] && m=1024; echo "${m}Mi"; }
cat > "$WORK/values.yaml" <<END
image: { registry: jumpasaservice }
externalServices:
  postgres: { host: postgres.tabularia-deps.svc.cluster.local }
  redis: { host: valkey.tabularia-deps.svc.cluster.local }
  storage:
    endpoint: "http://minio.tabularia-deps.svc.cluster.local:9000"
    bucket: tabularia
    region: us-east-1
secrets:
  fernetKey: "$FERNET_KEY"
  jwtSecret: "$JWT_SECRET"
  dbPassword: "$DB_PASSWORD"
  storageAccessKey: root
  storageSecretKey: "$STORAGE_KEY"
  adminPassword: "$ADMIN_PASSWORD"
auth: { adminEmail: "$ADMIN_EMAIL" }
ingress:
  hosts:
    - host: ""
      paths: [{ path: /, pathType: Prefix, service: frontend }]
networkPolicy: { enabled: true, egressCIDRs: ["0.0.0.0/0"] }
gateway:
  replicas: 1
  resources: { requests: { cpu: 50m, memory: 64Mi } }
  orchestrator: { replicas: 1, resources: { requests: { cpu: 50m, memory: 64Mi } } }
aiService: { resources: { requests: { cpu: 50m, memory: 64Mi } } }
engineApi: { replicaCount: 1, resources: { requests: { cpu: 50m, memory: 64Mi } } }
frontend: { replicaCount: 1, resources: { requests: { cpu: 50m, memory: 64Mi } } }
beat: { resources: { requests: { cpu: 25m, memory: 64Mi } } }
maintenanceWorker: { resources: { requests: { cpu: 25m, memory: 64Mi } } }
worker:
  replicaCount: 1
  resources: { requests: { cpu: 100m, memory: 64Mi }, limits: { memory: $(share 3 8192) } }
documentsWorker:
  replicaCount: 1
  resources: { requests: { cpu: 50m, memory: 64Mi }, limits: { memory: $(share 4 6144) } }
previewWorker:
  replicaCount: 1
  resources: { requests: { cpu: 50m, memory: 64Mi }, limits: { memory: $(share 6 4096) } }
END
helm upgrade --install tabularia "$WORK/release/infrastructure/helm/tabularia" \
  --namespace tabularia --create-namespace --values "$WORK/values.yaml"
kubectl wait --for=condition=Available deployment --all --namespace tabularia --timeout=15m
```

The schedules run in UTC. If the person wants their own time zone, add
`app: { timezone: Europe/Rome }` (theirs) to `values.yaml` and run the `helm upgrade` again.

If they want **Administration → Monitoring** (memory, processor, jobs and runs over time; one more
pod and a 2 GiB volume), add `monitoring: { enabled: true, extraNamespaces: [tabularia-deps] }` to
`values.yaml`, install metrics-server as in step 4 of the [kind guide](kind.md#4-the-cluster), and
run the `helm upgrade` again.

**Check:** the sign-in works. This prints `200` and nothing secret:

```bash
. "$HOME/tabularia-local/env"
printf '{"email":"%s","password":"%s"}' "$ADMIN_EMAIL" "$ADMIN_PASSWORD" \
  | curl -s -o /dev/null -w '%{http_code}\n' -H 'Content-Type: application/json' \
      --data-binary @- "http://localhost:$PORT/api/auth/login"
```

## 6. The sample data, if they want it

A PostgreSQL and a ClickHouse with invented data, and a Job that builds the `Sample` folder:

```bash
. "$HOME/tabularia-local/env"
kubectl create secret generic sampledb-admin --namespace tabularia-deps \
  --from-literal=email="$ADMIN_EMAIL" --from-literal=password="$ADMIN_PASSWORD" \
  --dry-run=client -o yaml | kubectl apply -f -
sed -e "s|tabularia-sampledb:local|jumpasaservice/tabularia-sampledb:$VERSION|" \
    -e 's|imagePullPolicy: Never|imagePullPolicy: IfNotPresent|' \
    "$WORK/release/infrastructure/kind/samples.yaml" | kubectl apply -f -
kubectl wait --for=condition=Complete job/sampledb-init --namespace tabularia-deps --timeout=15m
```

**Check:** `kubectl logs --namespace tabularia-deps job/sampledb-init --tail=1` begins with
`DONE. The «Sample» folder is ready`. If a flow failed, the line names it: delete the Job
(`kubectl delete job sampledb-init --namespace tabularia-deps`) and run the block again, which
makes only what is missing.

## 7. Tell the person

Say, in their language and in a few lines:

- the address, `http://localhost:8080` (or the port you chose), and that only this computer can
  open it;
- the e-mail they sign in with, and that the password is in `~/tabularia-local/env`, on the line
  `ADMIN_PASSWORD`. They open the file themselves, and can change the password from their profile;
- what you installed on the computer besides Tabularia, if anything;
- how to stop it, start it and remove it (below), and that **removing it deletes the data in it**;
- that `~/tabularia-local` must be kept: it holds the key that opens the passwords saved in the
  connections;
- where to begin: the `Sample` folder in Explore, or a file of theirs. The
  [walkthrough](../getting-started-docker-compose.md) builds a first flow step by step.

## Stop, start, upgrade, remove

Each block is for when the person asks for it.

**Stop and start.** The data stays. After a restart of the computer, Tabularia comes back when
Docker does; give it a couple of minutes.

```bash
. "$HOME/tabularia-local/env"
docker stop "$CLUSTER-control-plane"     # stop
docker start "$CLUSTER-control-plane"    # start
```

**Upgrade.** Read [Upgrading Tabularia](upgrading.md) first: it lists what each release changes.
Back up the database, change `VERSION` in `~/tabularia-local/env`, empty
`~/tabularia-local/release`, then run the download of step 3 and the whole of step 5 again. The
keys stay the ones in the file.

```bash
. "$HOME/tabularia-local/env"
umask 077
kubectl exec --namespace tabularia-deps deployment/postgres -- \
  pg_dump -U tabularia -Fc tabularia > "$WORK/before-upgrade.dump"
```

**Remove.** This deletes Tabularia and **everything made in it**: ask for an explicit yes, and
whether they want to download something first.

```bash
. "$HOME/tabularia-local/env"
kind delete cluster --name "$CLUSTER"
rm -r "$HOME/tabularia-local"
```

The programs of step 1 stay: remove one only if you installed it and the person asks.

## On a Kubernetes cluster

An installation for other people has decisions that are not yours. Read
[Kubernetes and Helm](kubernetes.md) and the
[install and upgrade checklist](release-checklist.md), then ask the person for:

- the cluster and the namespace. Show them `kubectl config current-context` and get a yes before
  the first command that writes;
- PostgreSQL, Valkey (or Redis) and an S3-compatible bucket, with their addresses. The bucket is
  for Tabularia alone;
- the host name and its https certificate;
- how they keep secrets in that cluster. The chart reads them from a Secret of theirs
  (`existingSecret`), so they never pass through you.

Start from `infrastructure/helm/tabularia/values-production.example.yaml` of the release. Show
the person the values, without secrets, and what `helm template` renders, and install after their
yes. Do not lower a security setting of the chart to make an error go away.

## When something goes wrong

Look first, with commands that only read:

```bash
. "$HOME/tabularia-local/env"
kubectl get pods --all-namespaces
kubectl get events --all-namespaces --sort-by=.lastTimestamp | tail -20
```

| What you see | What it is |
|---|---|
| `kind create cluster` says the port is already allocated | something took the port after step 1. Change `PORT` in `~/tabularia-local/env`, delete the half-made cluster (`kind delete cluster --name "$CLUSTER"`: this one is yours) and run step 3 again |
| The node does not start, and its log says *too many open files* | the computer's inotify limits are used up, often by another kind cluster. Raising them needs the person's yes: `sudo sysctl fs.inotify.max_user_instances=512 fs.inotify.max_user_watches=524288` |
| Pods in `ErrImagePull` or `ImagePullBackOff` | the download failed: `kubectl describe pod` says why. Behind a company proxy, Docker needs the proxy's settings, which are the person's to give |
| Pods `Pending` | `kubectl describe pod` names what is missing, almost always memory or CPU: Docker has less than step 1 asks |
| Pods restarting with `OOMKilled` | a memory limit is too low for the work: give Docker more memory and run step 5 again |
| The gateway does not become ready | `kubectl logs --namespace tabularia deployment/tabularia-tabularia-gateway --all-containers --tail=50`: usually the database is not reachable, or its password is not the one it was created with |
| The sign-in answers `401` | the administrator is created at the first start and keeps that password: changing it in `env` later does not change the account |
| The address does not answer, and every pod is `Running` | `kubectl get pods --namespace ingress-nginx`: the ingress controller of step 3 is not ready |

If it stays broken, report what you ran and the exact error to the person, and offer to write an
issue for <https://github.com/JumpAsAService/Tabularia/issues>, without passwords, keys or names
in it. The person reads it and sends it.
<!-- {% endraw %} -->
