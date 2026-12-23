# Release process

How a release goes from a tag to Docker Hub. Written for whoever maintains the
project; installing or upgrading is in [deploy/release-checklist.md](deploy/release-checklist.md).
The long-term support line, its branch and its `lts` image tag: [lts.md](lts.md).

## Cutting a release

1. Set the new version everywhere the code carries it: `backend/pyproject.toml`,
   `gateway/pyproject.toml` and their `uv.lock` files (the project's own entry: the image
   build syncs with `--locked` and refuses a stale lock), `gateway/app/core/config.py` (the
   version the app shows), the Go gateway's default `APP__VERSION`
   (`gateway-go/internal/config/config.go` and `config_admin.go`), `frontend/package.json`
   and `package-lock.json`, and in the Helm chart `appVersion` in `Chart.yaml` plus the
   image tags in `values.yaml` and `values-production.example.yaml`. The workflow
   refuses a tag that disagrees with any of them and names the file.
   Then regenerate the configuration reference, which quotes the version and the
   codename: `python3 .github/scripts/config_reference.py` (its workflow fails otherwise).
2. Move the `Unreleased` section of `CHANGELOG.md` under the new version.
3. Commit on `main`, tag and push the tag:

   ```bash
   git tag -a v1.2.0 -m "release: 1.2.0"
   git push origin main v1.2.0
   ```

The tag starts [`.github/workflows/release-images.yml`](../.github/workflows/release-images.yml).

## What the workflow does

1. **Version and tags.** Checks the tag against the version in the code, works out
   which tags to publish, and runs the tests of the secret scanner and of the
   licence check.
2. **Tests.** The CI workflow (`ci.yml`, below) on the tag's commit: no image is built
   unless the engine's and the gateway's suites and the interface's type check pass.
3. **One job per image and architecture** (backend, gateway, gateway-go, frontend, data-api ×
   amd64, arm64; arm64 runs on GitHub's native ARM runners, no emulation). The data APIs'
   pods (`tabularia-data-api`) are a Go module of their own inside `gateway-go/dataapi`, built
   with cgo for DuckDB from `gateway-go/` with `dataapi/Dockerfile`. Each job:
   - builds the image from scratch on fresh base images;
   - smoke-tests it: runs as uid 10001, has the right architecture and version
     label; the engine has no chDB and no SQL Server driver, the gateway imports its migrations, the
     interface answers `/login` with a read-only filesystem; the data API's program says the
     release's version, carries the licences of what it links, and starts with a read-only root
     (alive, not ready without a manifest);
   - **checks the licences** of the packages inside it (below);
   - saves it with `docker save` and **scans it for secrets**, twice (below);
   - only then logs in to Docker Hub and pushes `1.2.0-amd64` or `1.2.0-arm64`. The
     Docker Hub token never enters a job whose scans have not passed.
4. **Multi-architecture tags.** Joins the two architectures under `1.2.0`, under
   `1.2` when it is the highest `1.2.x`, and under `latest` when it is the highest
   stable release: moving tags only move forward. A pre-release tag
   (`v1.2.0-rc.1`) publishes its own name only.

**Dry run:** Actions → *Release images* → *Run workflow*, give an existing tag and
leave *publish* off: everything runs except the pushes.

**The sample data** has a workflow of its own, on the same tag:
[`sample-image.yml`](../.github/workflows/sample-image.yml) publishes
`jumpasaservice/tabularia-sampledb:1.2.0` for amd64 and arm64, after the image's own tests, the
licence check and the two scans for secrets. By hand (Actions → *Sample data image* → *Run
workflow*) it builds the chosen branch, and stops before the push unless *publish* is on.

## The tests (CI)

`.github/workflows/ci.yml` runs on every push, to any branch, and every pull request, and the
release calls it on the tagged commit:

- **engine**: the backend's suite in its development image (pytest, chDB), next to a real
  ClickHouse, PostgreSQL, MinIO and Valkey started for the run;
- **gateway**: the gateway's suite, with a real PostgreSQL for the migrations, the queue
  locks and the retention, and the data APIs' program (`gateway-go/dataapi`, on real DuckDB
  files) in the same script;
- **interface**: `npm ci` and the type check (`vue-tsc`, pinned).

A test that skips because its server is missing would pass unseen, so any skip fails the
run except those the CI cannot avoid (live BigQuery, Oracle, SQL Server, a ClickHouse that
reads the object storage, helm):
`.github/scripts/ci_skips.py`. The same script runs the suites on a laptop, with the
commands at the top of `.github/scripts/ci_tests.sh`. The end-to-end oracles of `e2e/`
need a whole stack and stay a step of the release (`e2e/dbt_export/run_all.py all`).

## The licence check

Tabularia is AGPL-3.0: an image can carry only packages whose licence allows it.
`.github/scripts/image_licence_check.py` runs the built image, lists the Python
distributions inside it (backend, gateway), the npm packages next to the server
bundle (frontend) or the Go modules linked into the data APIs' program (data-api), reads
the licence each declares, and stops the release on one that
is proprietary or incompatible: Proprietary, SSPL, BUSL, Commons Clause, Elastic
License, non-commercial, GPL-2.0-only without an alternative, npm's `UNLICENSED` or
`SEE LICENSE IN`. An SPDX expression with an acceptable alternative passes
(`BSD-3-Clause OR GPL-2.0`); a package that declares nothing is listed as a notice.
Packages reviewed by hand go in its `REVIEWED` list with the exact licence they
declare, so that a change of licence is checked again.

Go modules declare no licence: the data APIs' image is built with
`gateway-go/dataapi/licences.sh`, which fails the build on a linked module (for that
platform: `go list -deps`) that is not in `gateway-go/dataapi/licences.json` with an SPDX
identifier reviewed by hand, or that has no licence file. The image keeps the files under
`/usr/share/licenses/tabularia-data-api/` and the listing in `modules.json` there, which the
check reads (`--kind go`). The Go gateway's image is not checked: its modules are `go.mod`'s
and none is new without a review. A module added to the data APIs' program means a line in
`licences.json`, after reading its licence.

It exists because of Microsoft's SQL Server driver: `mssql-python` depends on
`mssql-python-odbc`, Microsoft's proprietary ODBC driver, so the backend is built
without it and whoever needs it adds it ([sqlserver.md](sqlserver.md)). An image
built with `WITH_MSSQL=true` fails this check, by design.

```bash
python3 .github/scripts/test_image_licence_check.py
python3 .github/scripts/image_licence_check.py check --kind python <backend or gateway image>
python3 .github/scripts/image_licence_check.py check --kind npm <frontend image>
python3 .github/scripts/image_licence_check.py check --kind go <data-api image>
```

## The two secret scans

**Your secrets, by fingerprint** (`.github/scripts/image_secret_scan.py`). CI must not
hold the maintainer's credentials, so it holds fingerprints instead: for each secret
its length, 32 bits of its first 8 bytes and its SHA-256. The scanner opens the image
one layer at a time, including files a later layer deletes, the image config with its
environment and history, and zip, gzip and tar archives inside it (three levels deep),
and flags any byte sequence whose fingerprint matches. Nothing is printed but the name
of the secret and where it was found.

**Anybody's live credentials** (TruffleHog, pinned by digest). Any credential it can
verify as live stops the release. For cloud providers and the services this project
uses (AWS, Google, Azure, Scaleway, GitHub, Docker Hub, OpenAI, Anthropic…) a
credential it *cannot* verify, for instance because of a network error, stops it too.
The log shows only the kind of credential and the file: the public Actions log never
carries the value.

## Before pushing: the local guard

The scans above stop a secret on its way to Docker Hub, but a secret committed by
mistake is public as soon as the commit reaches GitHub. The pre-push guard
(`.github/scripts/push_guard.py`) stops it earlier, on the maintainer's machine, on the
commits the remote does not have yet:

- **your secrets, by value**, in the lines and commit messages the push adds, binary
  files included. The values stay on the machine, so values from 10 characters are
  checked, shorter than the fingerprints allow;
- **TruffleHog** on the same commits, with the workflow's rules.

A secret the remote already has does not stop the push, so that removing it stays
possible; it is reported. Install it once per clone and tell it where your secrets are
(local git config, never committed):

```bash
printf '#!/bin/sh\nexec python3 "$(git rev-parse --show-toplevel)/.github/scripts/push_guard.py" "$@"\n' \
    > .git/hooks/pre-push && chmod +x .git/hooks/pre-push
git config --add tabularia.secretFiles infrastructure/.env
git config --add tabularia.secretFiles ~/path/to/service-account.json
git config tabularia.secretStandard true      # cloud tools' credential files and SSH keys
```

It needs Docker for TruffleHog; `git push --no-verify` skips it in an emergency.

## Repository secrets

| Secret | What | Renewal |
|---|---|---|
| `DOCKERHUB_TOKEN` | Docker Hub personal access token of `jumpasaservice`, permission *Read & Write* | it expires (one year): generate a new one in Docker Hub → Account settings → Personal access tokens |
| `SECRET_FINGERPRINTS` | fingerprints of the maintainer's secrets | whenever a secret changes or a new one appears |

Without `SECRET_FINGERPRINTS` the scan cannot certify anything and the release stops.

### Generating the fingerprints

On the maintainer's machine, never in CI:

```bash
python3 .github/scripts/image_secret_scan.py fingerprint --standard -o /tmp/fingerprints.txt \
    infrastructure/.env infrastructure/production/.env.prodtest path/to/service-account.json
```

`--standard` adds the credential files of cloud and developer tools when present
(`~/.aws/credentials`, gcloud application-default credentials, `~/.config/scw`,
`~/.docker/config.json`, `~/.kube/config`, `~/.netrc`, `~/.git-credentials`, the GitHub
CLI, OCI, doctl, hcloud) and the private SSH keys in `~/.ssh`. From `.env`-style and YAML
files it takes the values whose name says secret (`KEY`, `SECRET`, `PASSWORD`, `TOKEN`,
`CREDENTIAL`, `DSN`, `PRIVATE`), passwords inside URLs, and decodes base64 values that
hide a service-account JSON or a PEM key; a PEM key is fingerprinted line by line.

Paste the file into the secret (Settings → Secrets and variables → Actions →
`SECRET_FINGERPRINTS`) and delete it. The command reports, by name only:

- values **already written in the repository**, left out because they are public —
  usually the defaults of a `.env.example`; a real secret in that list is already
  public and must be rotated;
- values **shorter than 16 characters**, not fingerprinted: a fingerprint would let
  anyone recover them by brute force. They are still checked against the repository,
  which is the one way a secret reaches an image built in CI.

## The website (GitHub Pages)

The presentation site and these docs are built from `website/` by
`.github/workflows/website.yml` and published at
<https://tabularia.org/>. It runs on every push to `main` that
touches `website/`, `docs/`, `brand/` or the README, and by hand from Actions → Website.
A pull request gets the same build and checks (unit tests, `nuxi generate`, the link
check, which also verifies that every GitHub link names a file in the repository) and no
deploy. How to run it locally is in [website/README.md](../website/README.md).

**Once, before the first deploy**, a repository admin sets Settings → Pages → Build and
deployment → **Source** to **GitHub Actions**. Until then the old branch build keeps
publishing (Jekyll over the repository), and the workflow's deploy job fails. After the
switch Jekyll no longer runs: the `raw` / `endraw` comments at the top and bottom of some
Markdown pages, and the push guard's Liquid check, are no longer needed for Pages; they
are harmless and can stay.

**The domain.** `tabularia.org` (registered with Cloudflare, whose DNS serves it) is the
repository's Pages custom domain, set in Settings → Pages → Custom domain with
**Enforce HTTPS**; the GitHub address redirects there. Its DNS records: `A` for the apex
to 185.199.108.153, 185.199.109.153, 185.199.110.153 and 185.199.111.153, `AAAA` to
2606:50c0:8000::153 to 2606:50c0:8003::153, and `www` as a `CNAME` to
`jumpasaservice.github.io`; all of them **DNS only** (the grey cloud), or GitHub cannot
issue the certificate. The organisation's verified domain (a `TXT` record
`_github-pages-challenge-jumpasaservice`) keeps anyone else's Pages from claiming it. The
site is built for its root: `SITE_URL` in the workflow, the one value to change if the
domain ever changes. Visits are counted with Cloudflare Web Analytics (no cookies, no
personal data) when the repository variable `SITE_ANALYTICS_TOKEN` holds the site's token;
without it the pages load no analytics.

The site describes the current `main` without naming a version: publish a release first
when the product changed since the last one.

## Limits

- Archives nested deeper than three levels, or compressed with something other than
  zip or gzip, are scanned as raw bytes only.
- A secret stored in the image in a different encoding from the one it has on the
  maintainer's machine (base64 of a raw value, for instance) does not match its
  fingerprint; TruffleHog still recognises the usual cloud key formats.
- The single-architecture tags (`1.2.0-amd64`, `1.2.0-arm64`) stay on Docker Hub
  next to the joined ones.
