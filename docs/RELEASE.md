# CI/CD, Android APK releases and repository security

## Pipelines

| Workflow | Trigger | Result |
|---|---|---|
| `.github/workflows/ci.yml` | push/PR to `main` | Backend tests with PostgreSQL + `govulncheck`, web-admin typecheck/tests/build/audit, Android unit tests + debug APK, Gitleaks |
| `.github/workflows/release.yml` | tag `v*` or `workflow_dispatch` | Signed APK and GitHub Release |
| `.github/workflows/docker-publish.yml` | push to `main`, tags, manual | Backend and web-admin images in GHCR |

All workflows start with `permissions: contents: read`; write permissions are granted only to the specific publishing job.

> The workflows download the exact commit archive through the GitHub API instead of
> `actions/checkout`. This avoids the Git client protocol error
> `fatal: mismatched algorithms: client sha1; server sha256` on runners whose Git
> version negotiates a different object hash algorithm. See the explanation below.

## Android release tags

| Tag | Build | Signing | GitHub Release |
|---|---|---|---|
| `v1.2.0` | Release | release keystore | normal release |
| `v1.2.0-debug.3` | Debug | Android debug key | pre-release |
| `v1.2.0-beta.1` | Debug | Android debug key | pre-release |
| `v1.2.0-dev.1` | Debug | Android debug key | pre-release |

`release.yml` classifies the tag once and derives `versionName` and `versionCode`:

- `versionName` = tag without `v` (for example `1.2.0-debug.3`);
- `versionCode = major * 1_000_000 + minor * 10_000 + patch * 100 + suffix`,
  where stable releases use `suffix = 99` and prereleases use their numeric
  suffix (`1..99`, default `1`).

Stable version codes are therefore always greater than prerelease codes for the
same semantic version.

Artifacts:

- `music-player-<tag>-release.apk` for stable tags;
- `music-player-<tag>-debug.apk` for prereleases;
- matching `.sha256` checksum files.

The workflow verifies the APK with `apksigner` before publishing. If
`ANDROID_SIGNING_CERT_SHA256` is configured, it also checks the signer
certificate fingerprint.

## Manual release

The tag must already exist. For example:

```powershell
git tag v1.0.0-debug.1
git push origin v1.0.0-debug.1
```

Pushing the tag builds the APK and publishes a pre-release. To rebuild an
existing tag without pushing, run **Build and Release Android APK** from
`workflow_dispatch`, pass the existing tag and enable `publish` if the GitHub
Release should be created or updated.

## Release signing secrets

Stable releases require four **Environment secrets** in the GitHub `release`
environment (not repository-wide secrets):

| Secret | Value |
|---|---|
| `ANDROID_KEYSTORE_BASE64` | Base64 of the production `.jks`/`.p12` keystore |
| `ANDROID_KEYSTORE_PASSWORD` | Keystore password |
| `ANDROID_KEY_ALIAS` | Key alias |
| `ANDROID_KEY_PASSWORD` | Key password |
| `ANDROID_SIGNING_CERT_SHA256` | Optional expected certificate SHA-256 from `keytool -list -v` |

```powershell
$bytes = [IO.File]::ReadAllBytes('C:\secure\music-player-release.jks')
[Convert]::ToBase64String($bytes) | gh secret set ANDROID_KEYSTORE_BASE64 --env release --repo SKUFIKs/music-player

gh secret set ANDROID_KEYSTORE_PASSWORD --env release --repo SKUFIKs/music-player
gh secret set ANDROID_KEY_ALIAS --env release --repo SKUFIKs/music-player
gh secret set ANDROID_KEY_PASSWORD --env release --repo SKUFIKs/music-player
gh secret set ANDROID_SIGNING_CERT_SHA256 --env release --repo SKUFIKs/music-player
```

The keystore is decoded only into `$RUNNER_TEMP` with mode `600`; passwords and
base64 are never printed. Back up the keystore and passwords offline: GitHub
Secrets cannot be read back, and losing the release key prevents updating an
installed application signed with it.

For this repository a release key was generated on 2027-01-01:

- alias: `music-player-release`;
- certificate SHA-256: `6E:CC:B8:27:4D:04:39:F0:94:3D:6E:F1:13:78:BA:23:88:C2:02:BD:0E:7D:6E:5A:42:B0:07:2F:4C:98:A4:40`;
- backup directory: `%USERPROFILE%\.music-player-signing`;
- `music-player-release.p12` — the keystore;
- `password.dpapi.txt` — password encrypted for the current Windows user via DPAPI.

Copy both backup files to an offline secure vault. To use the backup on another
machine, export it from the GitHub `release` environment secrets or decrypt the
DPAPI file under the same Windows account. Do not commit or upload the backup
directory to the repository.

Debug/prerelease builds do not need signing secrets. Local builds read the same
configuration from `ANDROID_KEYSTORE_PATH`, `ANDROID_KEYSTORE_PASSWORD`,
`ANDROID_KEY_ALIAS`, `ANDROID_KEY_PASSWORD`; `REQUIRE_RELEASE_SIGNING=true`
forces the Gradle build to fail when signing is incomplete.

## Repository settings

Run the idempotent setup script with an authenticated `gh` CLI:

```powershell
.\scripts\setup-github.ps1
```

It configures:

- tag ruleset `release-tags` for `refs/tags/v*` with @SKUFIKs as the only bypass actor;
- environments `debug` and `release`, with @SKUFIKs as required reviewer on `release`;
- deployment tag policies `v*-*` for `debug` and `v*` for `release`;
- read-only default `GITHUB_TOKEN` permissions;
- Dependabot alerts and security fixes;
- secret scanning / push protection when supported by the repository plan.

> GitHub Free for a **private** repository cannot enable tag rulesets,
> deployment tag policies, environment required reviewers, or secret scanning.
> The script creates the `debug` and `release` environments and sets everything
> else that the plan permits. For full release protection either make the
> repository public or upgrade the owner to GitHub Pro.

## Git error: `mismatched algorithms: client sha1; server sha256`

This is a Git protocol error before any repository command runs. It means the
client and server did not agree on the Git object hash algorithm:

- `sha1` is the classic 40-character object format;
- `sha256` is the newer Git object format introduced in Git 2.29.

Fixes depend on where the mismatch occurs:

1. **If your Git client cannot clone an existing SHA-256 repository** — use Git
   2.29+ and work in a fresh clone (the object format is fixed when a repository
   is initialized). Reinitializing an existing SHA-1 checkout does not convert it.
2. **If a Git server/repository was created as SHA-256** — either migrate clients
   to a Git version that supports SHA-256, or recreate the server repository as
   SHA-1 before the first push if you need compatibility with older clients.
   Never convert a repository by rewriting hashes after releases exist.
3. **If the repository is SHA-1 (as `music-player`) and only the hosted Actions
   runner fails** — the newer runner Git client (2.56.x) is negotiating the wrong
   algorithm with the checkout endpoint. There is no repository code bug. Use a
   runner image with a compatible Git version or bypass `actions/checkout` by
   downloading the exact commit archive through the GitHub REST API, as these
   workflows do.

In addition, `git fetch origin <full-sha>` requires the server to allow fetching
unadvertised objects. Fetching an explicit branch/tag
(`refs/heads/main`, `refs/tags/v*`) is more portable.

## Security controls

- `gitleaks dir` runs on every push/PR over the current tree using `.gitleaks.toml`.
- `govulncheck ./...` checks Go dependencies and reachable standard library symbols.
- `npm audit --audit-level=high` checks web-admin dependencies.
- Dependabot checks GitHub Actions, Go modules, npm and Gradle dependencies weekly.
- Production credentials and Android signing material must never be committed;
  `.env*`, keystores, Ansible `group_vars`, build outputs and local SDK paths are ignored.
