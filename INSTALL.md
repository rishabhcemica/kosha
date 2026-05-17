# Kosha — Installation Guide

This guide walks you through a complete cold-start install of Kosha on a fresh machine. Pick the section relevant to your environment and follow top-to-bottom.

- [Prerequisites](#prerequisites)
- [Step 1 — Get a Telegram bot token](#step-1--get-a-telegram-bot-token)
- [Step 2 — Get your numeric Telegram user ID](#step-2--get-your-numeric-telegram-user-id)
- [Step 3 — Create an OpenRouter account](#step-3--create-an-openrouter-account)
- [Step 4 — Clone and configure](#step-4--clone-and-configure)
- [Step 5 — First boot](#step-5--first-boot)
- [Step 6 — Smoke test](#step-6--smoke-test)
- [Step 7 — Optional: SMS auto-capture (Android)](#step-7--optional-sms-auto-capture-android)
- [Step 8 — Optional: HTTPS via Caddy](#step-8--optional-https-via-caddy)
- [Backup and restore](#backup-and-restore)
- [Upgrading](#upgrading)
- [Troubleshooting](#troubleshooting)

---

## Prerequisites

You need one of:

- A Linux VPS (any provider — DigitalOcean, Hetzner, Linode, etc.) with at least **1 GB RAM** and **5 GB disk**, OR
- A Mac/Linux workstation for local-only use.

Software:

- **Docker** ≥ 24.0 with **docker compose** plugin. Install instructions: [docker.com/get-started](https://docs.docker.com/get-docker/).
- `git` (to clone the repo).
- A Telegram account.

Open ports (only needed when running on a remote VPS):

- `8080` for the web dashboard + SMS webhook (or whatever you set `HTTP_PORT` to).
- If you put the app behind a reverse proxy with HTTPS, you'll typically expose `443` instead.

---

## Step 1 — Get a Telegram bot token

1. In Telegram, search for `@BotFather` and open a chat.
2. Send `/newbot`.
3. When prompted for a name, enter something like **My Kosha**.
4. When prompted for a username, enter something ending in `bot` — e.g. `mykosha_bot`. It must be globally unique.
5. BotFather replies with a token shaped like `1234567890:AAH…`. **Save it.** This is your `TELEGRAM_BOT_TOKEN`.

Optional: send `/setdescription`, `/setabouttext`, `/setuserpic` to customise the bot's presentation.

---

## Step 2 — Get your numeric Telegram user ID

Kosha is single-user. Only messages from your specific Telegram user ID are accepted.

1. Search for `@userinfobot` in Telegram.
2. Open the chat and press **Start**.
3. The bot replies with your numeric ID, e.g. `123456789`. **Save it.** This is your `TELEGRAM_ALLOWED_USER_ID`.

---

## Step 3 — Create an OpenRouter account

Kosha uses OpenRouter as its LLM gateway. One API key gives you access to Claude Haiku (for fast SMS/text parsing) and Claude Opus (for analysis and suggestions). You can later switch to any other model via env vars without code changes.

1. Sign up at [openrouter.ai](https://openrouter.ai).
2. Add a small amount of credit (₹500 / $5–10 is plenty for personal use — parsing is ~$0.001/message, weekly digest is ~$0.05/week).
3. Go to **Keys** → **Create key**. Copy the key (`sk-or-…`). **Save it.** This is your `OPENROUTER_API_KEY`.

> **Note on Claude Pro:** A claude.ai Pro subscription does *not* include API access. OpenRouter is independent — you must add credit there separately.

---

## Step 4 — Clone and configure

```bash
git clone https://github.com/<your-fork>/kosha.git
cd kosha
cp .env.example .env
```

Open `.env` in your editor and fill in:

```ini
# Telegram
TELEGRAM_BOT_TOKEN=1234567890:AAH...           # from BotFather (Step 1)
TELEGRAM_ALLOWED_USER_ID=123456789             # from @userinfobot (Step 2)

# Postgres — pick a strong password, anything you like
POSTGRES_HOST=postgres
POSTGRES_PORT=5432
POSTGRES_DB=kosha
POSTGRES_USER=kosha
POSTGRES_PASSWORD=<long-random-string>

# App
APP_LOG_LEVEL=info

# LLM (OpenRouter)
OPENROUTER_API_KEY=sk-or-...                   # from openrouter.ai (Step 3)
OPENROUTER_BASE_URL=https://openrouter.ai/api/v1
KOSHA_PARSER_MODEL=anthropic/claude-haiku-4-5
KOSHA_REASONER_MODEL=anthropic/claude-opus-4-7

# HTTP server
HTTP_PORT=8080
SMS_WEBHOOK_SECRET=<long-random-string>        # for SMS forwarder auth

# Dashboard (HTTP Basic Auth)
DASHBOARD_USER=admin
DASHBOARD_PASSWORD=<long-random-string>
```

**Generating strong random strings:**

```bash
# Linux/Mac — 32-char random
openssl rand -base64 32
```

Use different values for `POSTGRES_PASSWORD`, `SMS_WEBHOOK_SECRET`, and `DASHBOARD_PASSWORD`. None of them are ever displayed in the UI; you only need them at config time.

---

## Step 5 — First boot

```bash
docker compose up -d --build
```

This:

1. Builds the Kosha Go binary in a multi-stage Docker image.
2. Pulls Postgres 16-alpine.
3. Starts both containers. Postgres comes up first, Kosha waits for the healthcheck, then runs migrations on startup.

Check the logs:

```bash
docker compose logs -f kosha
```

You should see a line like:

```
{"time":"...","level":"INFO","msg":"kosha starting"}
```

followed by:

```
{"time":"...","level":"INFO","msg":"http server listening","addr":":8080"}
```

If you see `db migrate` or `bot init` errors, see the [troubleshooting section](#troubleshooting).

---

## Step 6 — Smoke test

### Telegram

Open Telegram, find your bot, and send `/start`. You should get a help message listing all available commands.

Try recording a transaction:

```
/spend 250 food samosa break
```

You should see something like:

```
Recorded. Spent ₹250.00 on food.
```

Then:

```
/list
```

You should see your recorded transaction.

Try a free-form message:

```
spent 800 on medicines yesterday
```

Kosha sends the text to OpenRouter, which classifies it as a transaction record and returns the parsed fields. You should see:

```
Recorded. Spent ₹800.00 on medical (16 May).
```

### Dashboard

Open `http://localhost:8080/dash/` (or `http://<vps-ip>:8080/dash/` if you're on a remote host). When the browser prompts for credentials, use the `DASHBOARD_USER` / `DASHBOARD_PASSWORD` you set in `.env`.

You should see four tiles (net worth, spending, income, net cash flow) and a spending-by-category list.

### SMS webhook (manual test)

Replace `SECRET` with your `SMS_WEBHOOK_SECRET`:

```bash
curl -X POST http://localhost:8080/webhooks/sms \
  -H "X-Kosha-Secret: SECRET" \
  -H "Content-Type: application/json" \
  -d '{"from":"VK-HDFCBK","text":"INR 500.00 debited from A/c XX1234 on 17-May at AMAZON"}'
```

You should get:

```json
{"status":"recorded","id":3}
```

Send the same request twice — second time you should see `"deduped":true`. Good — idempotency works.

---

## Step 7 — Optional: SMS auto-capture (Android)

Kosha's HTTP endpoint accepts bank SMS in JSON. The easiest way to feed it from your phone is the open-source **SMS Forwarder** Android app.

### Install SMS Forwarder

1. On your Android phone, install [SMS Forwarder](https://play.google.com/store/apps/details?id=com.enzulode) (by Enzulode) from the Play Store. Other compatible apps exist (search "SMS to URL"); the configuration below applies to any forwarder that supports custom JSON POST templates.
2. Grant SMS reading permission when prompted.

### Configure a forwarding rule

In SMS Forwarder, add a rule with:

- **Trigger:** "incoming SMS"
- **Filter:** match your bank's sender ID(s) — e.g. `VK-HDFCBK`, `AD-ICICIB`, `VK-SBIINB`. You can add multiple filters with OR.
- **Action:** HTTP POST
- **URL:** `https://kosha.your-domain.com/webhooks/sms` (or `http://your-vps-ip:8080/webhooks/sms`)
- **Headers:**
  - `Content-Type: application/json`
  - `X-Kosha-Secret: <your SMS_WEBHOOK_SECRET>`
- **Body template** (the app uses placeholders for sender/text/timestamp; below is a typical mapping — adapt to your app's syntax):
  ```json
  {"from":"%from%","text":"%text%","received_at":"%timestamp%"}
  ```

Save the rule. The next bank SMS you receive will be forwarded; Kosha will parse it via the LLM, record a transaction, and dedupe re-sends. Use `/list` in Telegram to verify.

> **Privacy note:** The forwarder sends bank SMS over the internet. Make sure your endpoint is served over HTTPS (see next section) and your `SMS_WEBHOOK_SECRET` is a long random string. The shared secret is the only thing standing between an attacker and the ability to inject fake transactions.

---

## Step 8 — Optional: HTTPS via Caddy

For a VPS install, you almost certainly want HTTPS. The simplest approach is to put Kosha behind [Caddy](https://caddyserver.com), which handles automatic Let's Encrypt certificates.

### On the VPS

1. Install Caddy: [caddyserver.com/docs/install](https://caddyserver.com/docs/install).
2. Point a domain or subdomain at your VPS's IP (an A record). Example: `kosha.example.com`.
3. Open ports 80 and 443 in your VPS firewall. Close port 8080 to the outside — only Caddy should see Kosha now.
4. Copy [`docs/deploy/Caddyfile.example`](docs/deploy/Caddyfile.example) to `/etc/caddy/Caddyfile`, replace `kosha.example.com` with your domain, and reload:
   ```bash
   sudo systemctl reload caddy
   ```
5. Update `docker-compose.yml` so Kosha binds only to localhost. Change:
   ```yaml
       ports:
         - "${HTTP_PORT:-8080}:${HTTP_PORT:-8080}"
   ```
   to:
   ```yaml
       ports:
         - "127.0.0.1:${HTTP_PORT:-8080}:${HTTP_PORT:-8080}"
   ```
   Then `docker compose up -d`.
6. Visit `https://kosha.example.com/dash/` — Caddy will obtain a TLS cert on first request.

After this is set up, point your SMS Forwarder rule at `https://kosha.example.com/webhooks/sms`.

---

## Backup and restore

Kosha's only persistent state is the Postgres database. Back it up with `pg_dump`.

### Manual backup

```bash
docker compose exec -T postgres \
  pg_dump -U kosha -d kosha \
  > kosha-backup-$(date +%Y-%m-%d).sql
```

Store the resulting `.sql` file somewhere safe (encrypted cloud storage, another machine, etc.).

### Restore

```bash
docker compose down
docker volume rm kosha_kosha_pg_data  # only if you want to wipe completely
docker compose up -d postgres
sleep 5  # wait for postgres
docker compose exec -T postgres \
  psql -U kosha -d kosha < kosha-backup-2026-05-17.sql
docker compose up -d kosha
```

### Automated daily backup (Linux cron)

Add to your VPS crontab (`crontab -e`):

```cron
0 3 * * * cd /home/you/kosha && docker compose exec -T postgres pg_dump -U kosha -d kosha | gzip > /var/backups/kosha-$(date +\%Y\%m\%d).sql.gz
```

Then periodically `rsync` `/var/backups/` off the VPS.

---

## Upgrading

When you pull a new version of Kosha:

```bash
git pull
docker compose up -d --build
```

Migrations run automatically on startup; they are idempotent (`CREATE … IF NOT EXISTS`, `ADD COLUMN IF NOT EXISTS`, etc.) so re-running them is safe.

**Always take a backup before upgrading** (see above). If a migration fails on a real database, you'll want to be able to roll back.

---

## Troubleshooting

### Bot doesn't respond to `/start`

- Run `docker compose logs kosha` and look for `bot init` errors. Most common cause: wrong `TELEGRAM_BOT_TOKEN`.
- Check you're messaging from the user whose ID matches `TELEGRAM_ALLOWED_USER_ID`. Other users are silently ignored — check the logs for `"unauthorized user"` lines.
- Make sure the bot is actually started — search for it in Telegram, press **Start** at the bottom of the chat. The bot can only DM users who have explicitly started it.

### `OPENROUTER_API_KEY is required` on startup

Your `.env` is missing or `docker compose` isn't seeing it. From your project root:
```bash
docker compose config
```
should show all env vars resolved. If they show as empty strings, your `.env` isn't in the same directory as `docker-compose.yml`.

### `db migrate` errors

Usually means an earlier migration left the database in an unexpected state. Quick fix for fresh installs:
```bash
docker compose down -v   # WARNING: deletes data
docker compose up -d --build
```
For installs with data, take a backup first, then inspect the specific error.

### SMS webhook returns 401

Wrong `X-Kosha-Secret` header. Confirm it matches `SMS_WEBHOOK_SECRET` in `.env`. The check is constant-time so timing attacks won't help — you must have the exact string.

### Dashboard says "internal error"

Check `docker compose logs kosha`. Most common cause is a database connectivity blip. Restart Postgres if needed:
```bash
docker compose restart postgres kosha
```

### Mutual fund price isn't updating

Make sure:
1. The asset has a valid `external_id` (scheme code from [mfapi.in](https://www.mfapi.in)).
2. The daily pricer goroutine ran. It runs on startup and every 24h — check logs for `pricer updated assets`.
3. mfapi.in is reachable from your container: `docker compose exec kosha wget -O- https://api.mfapi.in/mf/120503/latest`.

### Forecasts always say "limited history"

You need at least 3 months of transaction data for confident forecasts. Until then, the bands are wide and the warning is shown.

### Container won't stay up

```bash
docker compose ps          # see status
docker compose logs kosha  # last error
```

If you see "exit code 1" on startup with a config error, that's the most likely root cause.

---

## Where to ask for help

- File an issue in the repo
- Read the [architecture decision records](docs/adr/)
- Read the implementation plans in [`docs/superpowers/plans/`](docs/superpowers/plans/) — they document why each subsystem looks the way it does
