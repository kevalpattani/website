# Deployment and Operations Guide

This guide covers the complete CI/CD pipeline and Ubuntu homelab production setup for [kvlp.in](https://kvlp.in).

Each section explicitly states **where** commands or settings are executed:
- **[Arch Linux Laptop]** — Local development and Git pushes.
- **[GitHub UI]** — One-time repository, Pages, and approval settings.
- **[Ubuntu Homelab]** — Production Nginx + pull-based systemd deployment.

## Architecture Overview

```text
[Arch Linux Laptop]  git push main
        │
        ▼
[GitHub Actions]
  ├─ Stage A (ci): tests, strict prod & preview builds, link/HTML validation, mobile overflow check
  ├─ Stage B (deploy-preview): deploys to GitHub Pages (https://kevalpattani.github.io/website/)
  │                            verifies live /build-sha.txt == commit SHA
  └─ Stage C (promote-production): PAUSES for manual approval in GitHub `production` environment
                                   verifies HEAD == reviewed SHA and preview SHA == reviewed SHA
                                   updates dedicated ref `refs/heads/production-approved`
        │
        ▼  (outbound HTTPS read-only poll every ~1 min — no inbound ports, no self-hosted runner)
[Ubuntu Homelab]
  ├─ systemd timer triggers `kvlp-deploy.service` as unprivileged user `kvlp-deploy`
  ├─ Fetches `refs/heads/production-approved`, checks out exact SHA into temp build dir
  ├─ Rebuilds site with pinned Snoopy for `https://kvlp.in` + runs validation
  ├─ Atomically swaps `/var/www/kvlp.in/current` -> `/var/www/kvlp.in/releases/<sha>`
  ├─ Health-checks `http://127.0.0.1:8085` (auto-rolls back on any failure)
  └─ Existing Cloudflare Tunnel -> Nginx (127.0.0.1:8085) -> Static HTML files
```

A `git push` alone **never** updates production.

---

## Part 1 — First Push `[Arch Linux Laptop]`

Inspect the local preview first (`make dev`), then verify clean tests and builds:

```bash
make test
make build
make build-preview
./deploy/tests/test_deploy_scenarios.sh
```

Ensure private drafts are not staged (`git status` should never list files inside `drafts/`), then commit and push:

```bash
git status
git add .
git commit -m "Initial kvlp.in website with Snoopy pipeline and CI/CD"
git push origin main
```

---

## Part 2 — One-Time GitHub Setup `[GitHub UI]`

### 2.1 Enable GitHub Pages (Preview Environment)

1. Open `https://github.com/kevalpattani/website/settings/pages`.
2. Under **Build and deployment → Source**, choose **GitHub Actions**.
3. **Do NOT** enter `kvlp.in` as a custom domain. Leave the custom domain field blank so Pages serves the preview at `https://kevalpattani.github.io/website/`.
4. Keep **Enforce HTTPS** enabled.

### 2.2 Configure Mandatory Production Approval (`production` Environment)

> **Important:** Declaring `environment: production` in YAML alone does **not** enforce manual approval until the environment protection rules below are saved in GitHub.

1. Open `https://github.com/kevalpattani/website/settings/environments`.
2. Click **New environment** and name it exactly: `production`.
3. Enable **Required reviewers**, add `kevalpattani`.
4. **Disable** "Prevent administrators from reviewing their own deployments" / self-review restriction so you can approve your own deployments.
5. Under **Deployment branches and tags**, select **Selected branches and tags** and add branch rule `main`.
6. Disable administrator bypass of environment protection rules where available on your plan.
7. Click **Save protection rules**.

### 2.3 Protect the `production-approved` Git Reference

Once the first approved promotion creates `production-approved` (or create a ruleset ahead of time):

1. Open `https://github.com/kevalpattani/website/settings/rules` → **New branch ruleset**.
2. Target branch: `production-approved`.
3. Restrict deletions and direct pushes from normal users, allowing only the repository Actions workflow (or GitHub App/token used by Stage C) to update it.

### 2.4 Fallback Manual Approval (If Environment Required Reviewers Are Unavailable)

GitHub Environment required reviewers are available on public repositories and paid plans. If your repository plan does not support required reviewers on environments:

1. Open `https://github.com/kevalpattani/website/settings/variables/actions`.
2. Add a repository variable: `ENABLE_MANUAL_PROMOTE` = `true`.
   - When `ENABLE_MANUAL_PROMOTE` is `true`, Stage C in `ci-and-deploy.yml` is skipped automatically and `.github/workflows/promote-manual.yml` becomes the single active approval gate.
3. To approve a release under this mode:
   - Inspect `https://kevalpattani.github.io/website/` and note the reviewed commit SHA from the CI summary.
   - Go to **Actions → Manual Production Promotion (Fallback Gate) → Run workflow**, paste the exact 40-character commit SHA, and run it from your `kevalpattani` account.

Keep **only one** approval mechanism active at a time (`ENABLE_MANUAL_PROMOTE` unset/false for Environment approval, or `true` for `workflow_dispatch`).

---

## Part 3 — Everyday Approval Flow `[GitHub UI]`

1. Push to `main` from your Arch Linux laptop.
2. Open **GitHub → Actions** (works cleanly on your phone) and select the workflow run.
3. Open the clickable preview URL in the run summary (`https://kevalpattani.github.io/website/`) and inspect your changes on desktop/phone.
4. Return to the workflow run → **Review deployments** → check **`production`** → click **Approve and deploy** (or **Reject** to leave production untouched).
5. If a newer commit was pushed while an older run awaited approval, Stage C automatically blocks the stale approval and requires reviewing the newest preview.

---

## Part 4 — Ubuntu Homelab Setup `[Ubuntu Homelab]`

### Prerequisites

Install required packages on your Ubuntu homelab (Go 1.26.1+, Node.js 22+, Nginx, Git, curl, flock/util-linux):

```bash
sudo apt-get update
sudo apt-get install -y git curl nginx util-linux ca-certificates
```

Ensure `go version` is **1.26.1+** (install from `https://go.dev/dl/` into `/usr/local/go` if Ubuntu's apt version is older) and `node --version` is **22+** (Node 20+ also works for KaTeX).

### Clone Repository & Run Installer

Clone the repository into a working directory (e.g., `/opt/kvlp-website-src`) and run the idempotent installer:

```bash
git clone https://github.com/kevalpattani/website.git /opt/kvlp-website-src
cd /opt/kvlp-website-src
sudo ./deploy/homelab/install.sh
```

To use a different loopback port (default is `8085`):

```bash
sudo KVLP_PORT=8086 ./deploy/homelab/install.sh
```

What `install.sh` does safely:
- Creates dedicated unprivileged system user `kvlp-deploy` (group `www-data`).
- Creates `/var/www/kvlp.in/{releases,state}`, `/var/lib/kvlp-deploy`, and `/var/log/kvlp-deploy` with proper permissions.
- Checks `ss -tln` to verify the chosen loopback port is free (or already bound by Nginx).
- Installs scripts to `/usr/local/lib/kvlp-deploy/` and convenience symlinks `/usr/local/bin/kvlp-{deploy,rollback,resume,status}`.
- Creates `/etc/kvlp-deploy/env` (never overwrites an existing file).
- Installs `/etc/nginx/sites-available/kvlp.in.conf` and enables it without touching unrelated Nginx sites; runs `nginx -t` and reloads Nginx.
- Installs and enables `kvlp-deploy.service` and `kvlp-deploy.timer` (runs every ~1 minute with 10 s jitter, persists across reboots).
- **Never** modifies your existing Cloudflare Tunnel config or DNS records.

> **Note for Private Repositories:** If the repo is ever made private, place a read-only fine-grained GitHub PAT or SSH deploy key strictly outside Git (e.g., `/etc/kvlp-deploy/env` with `chmod 600` owned by `kvlp-deploy:root`). For a public repository, read-only HTTPS requires zero credentials.

### Configure Existing Cloudflare Tunnel `[Ubuntu Homelab]`

Add a single ingress entry for `kvlp.in` to your existing `cloudflared` configuration (typically `/etc/cloudflared/config.yml`, or in Cloudflare Zero Trust Dashboard if remotely managed) **above** the catch-all `http_status:404` rule:

```yaml
ingress:
  # ... keep all your existing homelab services untouched ...
  - hostname: kvlp.in
    service: http://127.0.0.1:8085
  - hostname: www.kvlp.in
    service: http://127.0.0.1:8085
  - service: http_status:404
```

Then validate and reload `cloudflared`:

```bash
sudo cloudflared tunnel ingress validate
sudo systemctl reload cloudflared   # or: sudo systemctl restart cloudflared
```

Verify your existing Cloudflare DNS CNAME records for `kvlp.in` point to `<tunnel-id>.cfargotunnel.com` (do not create a second tunnel).

---

## Part 5 — Operations, Monitoring, Rollback, and Recovery `[Ubuntu Homelab]`

### Check Deployment Status & Live Commit SHA

```bash
kvlp-status
curl -s http://127.0.0.1:8085/build-sha.txt
curl -s http://127.0.0.1:8085/build-info.json
```

### Trigger an Immediate Check

```bash
sudo systemctl start kvlp-deploy.service
```

### Start / Stop / Inspect the Automatic Timer

```bash
sudo systemctl status kvlp-deploy.timer kvlp-deploy.service
sudo systemctl stop kvlp-deploy.timer     # pause automatic polling
sudo systemctl start kvlp-deploy.timer    # resume automatic polling
```

### Read Deployment Logs

```bash
tail -n 50 /var/log/kvlp-deploy/deploy.log
sudo journalctl -u kvlp-deploy.service -n 50 --no-pager
```

### Manual Rollback (Persistent Across Timer Runs)

Roll back to the immediately previous release:

```bash
sudo -u kvlp-deploy kvlp-rollback
```

Or roll back to a specific release commit SHA (full or short prefix):

```bash
sudo -u kvlp-deploy kvlp-rollback <commit-sha>
```

A manual rollback writes `/var/www/kvlp.in/state/paused-at-sha` so the 1-minute timer will **not** re-deploy the rolled-back revision. Production stays on the rolled-back release until you either:
1. Approve a brand-new commit on GitHub (which advances `production-approved` to a new SHA), **or**
2. Explicitly resume deployment:
   ```bash
   sudo -u kvlp-deploy kvlp-resume --deploy
   ```

### Failure Recovery Behavior

- **Build failure**: Temporary build directory is cleaned up; `/var/www/kvlp.in/current` is never touched; error is logged.
- **Health check failure after activation**: `deploy.sh` automatically restores the previous release via atomic symlink swap and records `failed-sha` so the timer will not repeatedly flap on the broken commit.
- **Internet / GitHub outage**: `git fetch` failure exits cleanly; Nginx continues serving the existing static files from `/var/www/kvlp.in/current`; deployment resumes automatically on the next timer tick after connectivity returns.
- **Reboot**: Both `nginx` and `kvlp-deploy.timer` are enabled to start automatically on boot.
