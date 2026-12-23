# Upgrading Tabularia on Kubernetes and minikube

How to move an installation made with the Helm chart to a newer release: what an upgrade
changes and what it keeps, how the database schema is migrated, how the new pods replace
the old ones, and what to do when something goes wrong. The first part applies to every
installation; then come the steps [on minikube](#on-minikube) and
[on a Kubernetes cluster](#on-a-kubernetes-cluster).

In short:

1. read the upgrade notes of every release between yours and the new one;
2. back up PostgreSQL;
3. run `helm upgrade` with **the same values file** you installed with;
4. check that every pod is ready and the database is at the new revision.

## What an upgrade changes, and what it keeps

The chart runs no database and keeps nothing on a volume: its pods can be replaced at
any moment. What Tabularia knows lives outside them.

| What | Where | During an upgrade |
|---|---|---|
| Users, folders, permissions, flows and their versions, connections, schedules, runs, the audit log | PostgreSQL | **kept**; its schema is migrated forward. Back it up first |
| The data: uploaded files, datasource snapshots, flow outputs | the object storage bucket | kept; an upgrade does not rewrite it |
| The automatic backups of PostgreSQL | the bucket, under `backups/postgres/` (or a bucket of their own) | kept |
| The task queue and the step cache's index | Valkey | kept if Valkey keeps running; losing it only drops queued tasks and starts the cache cold |
| Scripting environments' images | your container registry | kept |
| The secrets: Fernet key, JWT secret, passwords | your values file (or your own Secret) | whatever the values say: **pass the same ones** |
| Temporary files of a pod | `/tmp`, an `emptyDir` | gone with the pod, by design |

The **Fernet key** encrypts the passwords saved in connections: if an upgrade runs with a
different one, those passwords can no longer be read and must be typed again. The JWT
secret signs the sessions: a new one signs everyone out.

## What happens during `helm upgrade`

`helm upgrade` changes the Deployments; Kubernetes then replaces their pods, all
Deployments at the same time.

- **The gateway and the orchestrator** roll one pod at a time, a new pod ready before an
  old one stops (`maxSurge: 1`, `maxUnavailable: 0`): the API keeps answering.
- **Each new gateway and orchestrator pod migrates the database first**, in an init
  container called `migrate` that runs `python -m app.db.migra` before the application
  starts. The first one does the work, in one transaction (all or nothing); the others
  wait on a PostgreSQL lock and find it done. The application itself never migrates: it
  checks that the database is not behind its code and refuses to start if it is.
- **The old pods keep working on the migrated database.** Every revision is written so
  that the previous release still runs on it (columns are added, never renamed or
  dropped in the same release; see [database migrations](../database-migrations.md)).
  That is what lets the old and the new pods serve side by side for a minute.
- **The workers** stop taking tasks and finish the one in progress before stopping, up to
  `worker.terminationGracePeriodSeconds` and `documentsWorker.terminationGracePeriodSeconds`
  (one hour), `previewWorker.terminationGracePeriodSeconds` and
  `maintenanceWorker.terminationGracePeriodSeconds` (two minutes). A run longer than that is
  cut and marked failed.
- **Beat** is a single pod: the old one stops before the new one starts, a pause of a few
  seconds in the periodic housekeeping.
- **Flow executions running on an old orchestrator pod are interrupted** when that pod
  stops: they are closed as failed, with a message that says so, and are not resumed.
  The Jobs of Script and Container nodes they had started are stopped. Scheduled flows
  are not lost: the new orchestrator takes the next slots.
- **The groups of statistical models** you enabled follow what the new release ships, not
  the image they had. If the release brings a new recipe (a package or a version changed),
  the group shows **Rebuild needed**: a new version is queued by itself, built in the
  cluster, self-tested and put in use, and until it is **Ready** the group's steps do not run
  (a flow that reaches one fails with a sentence that says why). If it brings only a new
  runner (the code that fits the models), the group shows **Rechecking**: the self-test runs
  again on the image in use, with no build, and the group serves meanwhile. Plan for it
  as for an environment's build, a few minutes to tens of minutes per group, and do not
  upgrade in the middle of a run that matters. The states are in
  [Statistical models](../capabilities/models.md#turning-a-group-on-administrators).

  While the old and the new gateway pods run side by side, both take turns on the loop that
  builds the images, and each knows only its own release's recipe and runner. A version is
  therefore built and self-tested only by a pod of the release that queued it: the new
  release's version waits for a new pod, which takes it within seconds; the old pod leaves
  it alone, and does not answer it with a version of its own recipe either. What a build or
  a self-test found is read by whichever pod comes first, since the Job is the same
  whoever reads it.

  After a `helm rollback` in the middle of such a build no pod of the newer release is left
  to finish it. The release rolled back to waits ten minutes after the version was queued
  (`MODELS__OTHER_RELEASE_WAIT_SECONDS` in [`extraEnv`](../configuration.md#scripting-environments-kubernetes);
  an image already built: until its Job's TTL, `scripts.job_ttl_seconds`, takes the Job
  away), then marks it **Failed** with *queued by another version of Tabularia … this
  version of Tabularia builds its own*, and queues a version of its own recipe at once.
  For as long, a version the other release has just made is not answered with one of the
  running release's recipe.

  After an upgrade that changes the recipes of several enabled groups the images are built
  **one at a time** (`MODELS__MAX_CONCURRENT_BUILDS`, 1 by default): the other groups show
  *Waiting to build* and start in turn, so the groups take as long as the sum of their builds,
  and the old image of each keeps serving until its new one is ready. Raise the limit only if
  the build namespace has the memory for more builds at once (each up to `SCRIPTS__BUILD_MEMORY`).

  One case is not covered: two releases that ship the same recipe and runner of a group but
  write its Dockerfile differently (a change in how Tabularia builds every image, not in
  the group). Either release may then build the other's version, as it would its own, and
  the image follows the Dockerfile of the pod that built it. **Build again** on the group
  once the upgrade is over gives it the new release's Dockerfile.
- **The interface** rolls like the gateway. A browser tab left open keeps the old version
  until it is reloaded.

A change to the values alone (a setting, a password) rolls the pods the same way: the
pods carry a checksum of the chart's ConfigMap and Secret.

## Before you start

- **Read the upgrade notes** of every release between yours and the new one: the
  "Upgrade note" entries in [CHANGELOG.md](../../CHANGELOG.md) and the
  [chart README → Upgrades](../../infrastructure/helm/tabularia/README.md#upgrades).
  A few releases ask for a step of their own (a value to set first, two upgrades in a
  row). Skipping releases is fine for the database (the migration applies every
  revision in order), but the notes of each one still apply.
- **Back up PostgreSQL.** The simplest way: **Administration → Backups → Back up now**,
  and wait for it to say *Last backup … ago*. Tabularia makes one every night anyway
  (03:00 by default), into the object storage; the steps below make one by hand too. A
  revision goes forward only: going back to an older release after a broken upgrade
  means restoring a backup.
- **Use the values file you installed with.** Never run `helm upgrade` without
  `--values`: the chart's defaults would replace your settings and empty the secrets.
- **Pick a quiet moment**: no long flow running. **Runs** shows what is running;
  **Administration → Cluster** shows the pods, and the scripts and containers at work.

## On minikube

The guide [Try Tabularia on your computer with minikube](minikube.md) puts PostgreSQL and
Valkey in the namespace `tabularia-deps`, and PostgreSQL's data on a volume (a
PersistentVolumeClaim called `postgres`) on minikube's disk. That volume survives
`minikube stop` and `minikube start`, and every upgrade.

### 1. Back up the database

In Tabularia, **Administration → Backups → Back up now**: a few seconds later the backup
is in your bucket, and **Download** saves a copy on your computer. Or by hand, without
Tabularia: the backup is written inside the PostgreSQL pod, then copied to your computer.

```bash
kubectl exec --namespace tabularia-deps deploy/postgres -- pg_dump --username tabularia --format custom --file /tmp/tabularia.dump tabularia
```

Then the name of the pod, which differs by system. On Windows, take the PowerShell block
when you followed the minikube guide, and the one for Linux and macOS when you work in
the Ubuntu terminal of WSL (the kind guide).

#### Windows

In PowerShell:

```powershell
$POD = kubectl get pod --namespace tabularia-deps -l app=postgres -o jsonpath='{.items[0].metadata.name}'
```

#### Linux and macOS

```bash
POD=$(kubectl get pod --namespace tabularia-deps -l app=postgres -o jsonpath='{.items[0].metadata.name}')
```

#### All systems

The copy, the same command in every shell:

```bash
kubectl cp "tabularia-deps/${POD}:/tmp/tabularia.dump" tabularia-backup.dump
```

`tabularia-backup.dump` is now in the folder your terminal is in. Keep it until you have
used the new release for a while.

> [!WARNING]
> Copy the file out with `kubectl cp`, not with `kubectl exec … > file`: on Windows
> PowerShell the `>` rewrites binary output, and the backup would not restore.

### 2. Get the new release

Download and unzip the new release as in step 3 of the minikube guide, copy your
`my-values.yaml` into its folder, and open the terminal there. The images follow the
release: `my-values.yaml` does not name a version.

If the upgrade notes say that `infrastructure/minikube/dependencies.yaml` changed,
apply it again. This is safe: the volume and its data stay.

```bash
kubectl apply -f infrastructure/minikube/dependencies.yaml
```

> [!CAUTION]
> **Never delete the namespace `tabularia-deps`** (nor run `minikube delete`) to "start
> clean": the volume goes with it, and Tabularia's records with the volume.

### 3. Upgrade

```bash
helm upgrade tabularia infrastructure/helm/tabularia --namespace tabularia --values my-values.yaml --wait --timeout 20m
```

`--wait` returns when every new pod is ready, or fails after twenty minutes; the first
time a release runs, minikube downloads its images, which takes a few minutes.

### 4. Check

```bash
kubectl get pods --namespace tabularia
kubectl exec --namespace tabularia deploy/tabularia-tabularia-ai -c ai -- python -m app.db.migra stato
```

Every pod is `Running` and `1/1`, and the second command prints the same revision for the
database and the code, for example `database: 0045 · code: 0045` (the numbers of your release). Reload the page in the
browser with **Ctrl+Shift+R** (macOS: **Cmd+Shift+R**).

## On a Kubernetes cluster

PostgreSQL is usually a managed service, or runs in the cluster under your team's care:
back it up with the tools that come with it (the provider's snapshot or point-in-time
restore, or `pg_dump --format custom`). Then:

```bash
helm upgrade <release> infrastructure/helm/tabularia --namespace <namespace> \
  --values values-production.yaml --wait --timeout 30m
```

Follow it with `kubectl rollout status`, one Deployment at a time, or on
**Administration → Cluster**:

```bash
kubectl rollout status deployment/<release>-tabularia-gateway --namespace <namespace>
kubectl rollout status deployment/<release>-tabularia-orchestrator --namespace <namespace>
kubectl rollout status deployment/<release>-tabularia-worker --namespace <namespace> --timeout 70m
```

The workers can take up to their grace period (one hour) to finish the runs in progress:
give their `rollout status` a longer timeout, or `helm upgrade` a `--timeout` longer than
the longest run.

What the migration did is in the log of the `migrate` init container of a new pod, and the
revision can be read at any moment:

```bash
kubectl logs deployment/<release>-tabularia-gateway -c migrate --namespace <namespace>
kubectl exec deployment/<release>-tabularia-ai -c ai --namespace <namespace> -- python -m app.db.migra stato
```

The log ends with `database at revision 0045 (was 0044)` when a migration ran, and with
`database at revision 0045` when another pod had already done it (the numbers are those of
your release and of the one you came from).

**GitOps** (Argo CD, Flux): nothing to change. The init container is idempotent, and a sync
that rolls the pods twice migrates once.

### Migrations in your own pipeline

To migrate in a step of your own (a pipeline job, a change window), set
`migrations.enabled: false` and run the same command with the new image before
`helm upgrade`. The pods then only check the revision. A Job that does it, reading the
release's ConfigMap and Secret:

```yaml
apiVersion: batch/v1
kind: Job
metadata: { name: tabularia-migrate-<new-version>, namespace: <namespace> }
spec:
  backoffLimit: 0
  template:
    spec:
      restartPolicy: Never
      containers:
        - name: migrate
          image: <registry>/tabularia-gateway:<new-version>
          command: ["python", "-m", "app.db.migra"]
          envFrom:
            - configMapRef: { name: <release>-tabularia-config }
            - secretRef: { name: <release>-tabularia-secrets }
```

It needs only the database's address and credentials, which the release already holds.
Wait for it (`kubectl wait --for=condition=complete job/tabularia-migrate-<new-version>`, the version with dashes), then
upgrade.

## When something goes wrong

**A new gateway or orchestrator pod stays in `Init:Error` or `Init:CrashLoopBackOff`.**
The migration failed; read why:

```bash
kubectl logs <the new pod> -c migrate --namespace <namespace>
```

Nothing was half done: the migration is one transaction, and a failure rolls it back.
The old pods keep serving (`maxUnavailable: 0`), so Tabularia still works on the previous
release. Common causes: the database is unreachable, or its user may not change the
schema (the migration needs the rights of the tables' owner). Fix the cause; the pod
retries by itself. To give up instead, roll back (below).

**A new pod stays `0/1` or restarts.** `kubectl describe pod` and `kubectl logs` say why.
A gateway that says *the database is at revision … but this version of the gateway
needs …* found the database behind its code: the migration did not run
(`migrations.enabled: false` without your own step).

**Roll back to the previous release.**

```bash
helm history tabularia --namespace tabularia
helm rollback tabularia <the revision before> --namespace tabularia --wait --timeout 20m
```

The pods go back to the previous images and values; the database stays migrated. Whether
the previous release starts on it depends on the two releases:

- **Between patches of the 1.4 line, from 1.4.2 on** (1.4.3 → 1.4.2): it starts. The
  patches migrate only by adding, the `migrate` step finds a revision it does not know and
  does nothing, and the gateway starts with a warning that the database is newer than its
  code.
- **To 1.4.1 or 1.4.0**: it does not. Their gateway wants its exact revision and refuses a
  newer database, so its pods do not become ready and the release is left half rolled
  back. Going back means restoring the backup taken before the
  upgrade, below.
- **Between minor releases** (1.4 → 1.3, later 1.5 → 1.4): a migration may do more than
  add. Restore the backup.

Restore the backup too when the data itself is in question. [Long-term
support](../lts.md#rolling-back-a-patch) and [Database
migrations](../database-migrations.md) have the rule and the reason.

**Restore the backup.** First the file: the one of step 1, or one of the automatic
backups — **Download** in Administration → Backups while Tabularia still works, otherwise
straight from the bucket, in your provider's console or with its tools (the files are
under `backups/postgres/`, named after the time they were made, in UTC). Tabularia makes
them with the `pg_dump` of the server's own version, so the server's own `pg_restore`
reads them; a newer `pg_restore` does too, an older one does not. Then on minikube, with
the file in the current folder as `tabularia-backup.dump`:

1. Stop everything that uses the database (the HorizontalPodAutoscalers and KEDA, if you
   turned them on, would start the pods again: roll back first, see point 4):

   ```bash
   kubectl scale deployment --namespace tabularia --replicas 0 -l app.kubernetes.io/instance=tabularia
   kubectl wait --for=delete pod --namespace tabularia -l app.kubernetes.io/instance=tabularia --timeout 70m
   ```

   The second command returns when the last pod is gone: a worker finishing a run can
   take up to its grace period.

2. Copy the backup into the PostgreSQL pod (with `POD` set as in step 1):

   ```bash
   kubectl cp tabularia-backup.dump "tabularia-deps/${POD}:/tmp/restore.dump"
   ```

3. Recreate the database empty and load the backup. Recreating it, rather than restoring
   over it, also removes the tables the newer release had added:

   ```bash
   kubectl exec --namespace tabularia-deps deploy/postgres -- dropdb --username tabularia --force tabularia
   kubectl exec --namespace tabularia-deps deploy/postgres -- createdb --username tabularia tabularia
   kubectl exec --namespace tabularia-deps deploy/postgres -- pg_restore --username tabularia --dbname tabularia \
     --no-owner --no-privileges --single-transaction --exit-on-error /tmp/restore.dump
   ```

   All or nothing: the first error stops it and leaves the database empty. If it prints
   an error, or ends with *errors ignored on restore*, or its exit status is not 0, do not
   start the release: an empty database would be set up again as a new installation.

4. Start the release the backup belongs to: `helm rollback` to its revision (which also
   sets the number of pods back), or `helm upgrade` from that release's folder.

On a cluster, the same steps with your database's own restore in point 3.

## PostgreSQL in the cluster

When PostgreSQL runs in the cluster, as on minikube and kind, its volume is what holds
Tabularia's records:

- **One pod at a time.** Its Deployment uses `strategy: Recreate` and a `ReadWriteOnce`
  volume: the old pod stops before the new one starts. Two PostgreSQL servers on the
  same data directory would corrupt it.
- **The volume outlives the pod, not the namespace.** Deleting the PersistentVolumeClaim,
  or the namespace that holds it, deletes the data when the storage class says
  `reclaimPolicy: Delete` (the default of most, minikube's and kind's included). See it
  with `kubectl get pv`.
- **A new minor PostgreSQL version** (16.4 → 16.8) needs nothing: the same image tag
  (`postgres:16-alpine`) restarted picks it up, on the same files.
- **A new major version** (16 → 17) does not read the old files: back up, delete the
  Deployment and the PersistentVolumeClaim, apply the new image with an empty volume,
  and restore the backup into it as above.

Valkey has no volume in these setups, on purpose: what it holds can be lost (queued
tasks, the cache index), and the workers rebuild it.
