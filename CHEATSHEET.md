# kvlp.in Command Cheatsheet

Quick copy-paste reference separated by environment.

---

## Arch Linux Laptop (Local Development & Authoring)

```bash
# Initial setup (pinned Snoopy + KaTeX + sitegen CLI)
make setup

# Create a new private draft article (in git-ignored drafts/)
make new TITLE="My New Article"

# Start local live-rebuilding preview at http://127.0.0.1:8080/
make dev

# Run all Go automated tests with race detector
make test

# Build & validate production output (https://kvlp.in, excludes drafts/examples)
make build

# Build & validate GitHub Pages preview output (https://kevalpattani.github.io/website, noindex)
make build-preview

# Build locally including drafts & example articles
make build-dev

# Run local CI/CD + homelab rollback/failure scenario tests
./deploy/tests/test_deploy_scenarios.sh

# Prepare a draft for publication (moves to articles/, sets draft: false, validates)
make publish SLUG=my-new-article

# Commit and push (triggers CI + GitHub Pages preview; NEVER auto-deploys production)
git status
git add .
git commit -m "Publish my-new-article"
git push origin main

# Clean generated output and staging directories
make clean
```

---

## GitHub UI (Review & Production Approval)

1. **Preview**: `Actions` → select latest `CI, Preview & Gated Production Promotion` run → open preview URL `https://kevalpattani.github.io/website/`.
2. **Approve production**: in the same workflow run → `Review deployments` → select `production` → `Approve and deploy`.
3. **Reject production**: in the same workflow run → `Review deployments` → select `production` → `Reject` (production remains unchanged).
4. **Fallback manual approval** (only if `ENABLE_MANUAL_PROMOTE=true`): `Actions` → `Manual Production Promotion (Fallback Gate)` → `Run workflow` → paste reviewed 40-char commit SHA.

---

## Ubuntu Homelab (Production Operations)

```bash
# First-time installation (from cloned repo directory)
sudo ./deploy/homelab/install.sh

# Check active SHA, remote approved SHA, pause state, timer & recent logs
kvlp-status

# Check live commit SHA served by local Nginx origin
curl -s http://127.0.0.1:8085/build-sha.txt

# Check live commit SHA served publicly via Cloudflare
curl -s https://kvlp.in/build-sha.txt

# Trigger an immediate deployment check now
sudo systemctl start kvlp-deploy.service

# View deployment logs
tail -n 50 /var/log/kvlp-deploy/deploy.log
sudo journalctl -u kvlp-deploy.service -n 50 --no-pager

# Check / restart Nginx and deployment timer
sudo systemctl status nginx kvlp-deploy.timer
sudo nginx -t && sudo systemctl reload nginx
sudo systemctl restart kvlp-deploy.timer

# Roll back to previous release (persists until resumed or newer approval)
sudo -u kvlp-deploy kvlp-rollback

# Roll back to a specific release commit SHA
sudo -u kvlp-deploy kvlp-rollback <commit-sha>

# Clear manual rollback pause and resume automatic deployment
sudo -u kvlp-deploy kvlp-resume --deploy

# Validate and reload existing Cloudflare Tunnel after adding kvlp.in ingress rule
sudo cloudflared tunnel ingress validate
sudo systemctl reload cloudflared
```
