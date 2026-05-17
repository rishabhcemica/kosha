# Kosha

A self-hosted personal finance assistant. Log spending and income in plain Telegram messages, auto-capture bank SMS, track investments and SIPs, value your portfolio in real time, and get LLM-backed answers and prescriptive suggestions toward your financial goal — all from one Go binary you run yourself.

> *Kosha (कोश) — Sanskrit for treasury or vault.*

## What it does

- **Telegram bot** — log transactions in natural language ("spent 800 on medicines yesterday") or via slash commands. The bot answers questions about your money.
- **SMS auto-capture** — forward bank SMS from your Android phone; an LLM parses them into structured transactions.
- **Investments + SIPs** — record one-off investments; set up monthly SIP rules that auto-generate Investment records on the right day every month (idempotent).
- **Live portfolio valuation** — mutual funds priced daily from [mfapi.in](https://www.mfapi.in); stocks/property/gold use manual values.
- **Analytics** — spending breakdown by category, monthly cash flow, net worth.
- **Forecasting** — next-month spending and cash-flow projections shown as 50%/90% confidence ranges, with a warning when history is too thin.
- **Goal-driven suggestions** — set a financial goal and ask `/suggest`; Claude Opus reads your snapshot and returns one concrete recommendation.
- **Free-form Q&A** — type "how am I doing on food this month?" — Opus answers with your real numbers.
- **Weekly digest** — every 7 days, Kosha pushes a digest with spending, cash flow, net worth, forecast, and a prescriptive suggestion.
- **Mobile-first web dashboard** — overview, transactions, and portfolio at `/dash/`, protected by Basic Auth.

Everything runs in one Go binary plus Postgres, both via `docker compose`. No SaaS dependencies beyond OpenRouter (for the LLM) and mfapi.in (free, public, for NAVs).

## Quickstart

```bash
git clone <your-fork>
cd kosha
cp .env.example .env
# Edit .env — set TELEGRAM_BOT_TOKEN, TELEGRAM_ALLOWED_USER_ID,
# OPENROUTER_API_KEY, POSTGRES_PASSWORD, SMS_WEBHOOK_SECRET,
# DASHBOARD_USER, DASHBOARD_PASSWORD.
docker compose up -d --build
```

Then in Telegram, send `/start` to your bot. Visit `http://localhost:8080/dash/` for the dashboard.

For a complete setup walkthrough (Telegram bot creation, OpenRouter, Android SMS forwarder, HTTPS, backup), see **[INSTALL.md](./INSTALL.md)**.

## Telegram commands

| Command | What it does |
|---|---|
| `/start`, `/help` | Show this list |
| `/spend <amount> <category> [note]` | Record an expense |
| `/income <amount> <category> [note]` | Record income |
| `/list` | Show recent transactions |
| `/invest <kind> <amount> <name> [qty]` | Record an investment |
| `/investments` | Show recent investments |
| `/sip-add <amount> <day> <name>` | Add a monthly SIP rule |
| `/sip-list` | Show active SIPs |
| `/sip-stop <id>` | Deactivate a SIP |
| `/asset-add <kind> <name> <rupees>` | Add a manually-valued asset (property, gold, etc.) |
| `/asset-add-mf <scheme_code> <name> <qty>` | Add a mutual fund asset (auto-priced) |
| `/asset-add-stock <ticker> <name> <qty>` | Add a stock (manual value) |
| `/asset-list` | List assets with current value |
| `/asset-set-value <id> <rupees>` | Manually update an asset's value |
| `/asset-remove <id>` | Deactivate an asset |
| `/portfolio` | Total portfolio value by kind |
| `/analyze [n]` | Spending breakdown for month `n` ago (default 0) |
| `/cashflow [n]` | Last `n` months cash flow (default 6) |
| `/networth` | Total net worth |
| `/forecast spending\|cashflow\|invest [years]` | Range-based forecast |
| `/goal-set <kind> <rupees> <description>` | Set financial goal (one active) |
| `/goal-show` | Show active goal |
| `/suggest` | Prescriptive recommendation toward your goal |
| `/digest` | Preview the weekly digest |

Names with spaces in `/asset-add*` use underscores: `/asset-add property bangalore_flat 5000000`.

Free-form text (no leading `/`) is parsed by the LLM and either recorded as a transaction or answered as a question.

## Project layout

```
cmd/kosha/                 # main entrypoint
internal/
├── analyst/               # Opus-backed Q&A + Suggest
├── analytics/             # spending, cashflow, net worth, forecast
├── asset/                 # holdings + valuation
├── category/              # canonical category list
├── config/                # env loader
├── dashboard/             # mobile-first HTMX web UI
├── db/                    # pgx pool + migrations
├── digest/                # weekly digest scheduler
├── goal/                  # financial goals
├── http/                  # HTTP server (SMS webhook + dashboard mount)
├── investment/            # investments
├── llm/                   # OpenRouter client
├── parser/                # LLM transaction parser
├── pricer/                # mfapi.in NAV refresher
├── recurring/             # SIP rule engine + scheduler
├── telegram/              # bot, handlers, notifier
└── transaction/           # transactions
docs/                      # design docs (CONTEXT, ADRs, plans)
```

## Architecture decisions

See `docs/adr/` for the major design decisions:

- [0001 — SMS forwarding for transaction capture](docs/adr/0001-sms-forwarding-for-transaction-capture.md)
- [0002 — PostgreSQL as primary store](docs/adr/0002-postgresql-for-primary-store.md)
- [0003 — LLM provider strategy (OpenRouter)](docs/adr/0003-llm-provider-strategy.md)
- [0004 — Container-based deployment](docs/adr/0004-container-based-deployment.md)

The domain glossary lives in [CONTEXT.md](./CONTEXT.md).

## Status

v1.0.0 — feature complete for personal single-user use. Roadmap items intentionally deferred:

- Anomaly alerts (real-time "you spent more than usual on X")
- Per-asset performance metrics (cost basis vs current value)
- Automatic stock pricing (currently manual)
- Liabilities/loans modelled in net worth
- Per-user/multi-user support — Kosha is single-user by design

## License

MIT — see [LICENSE](./LICENSE).
