# ADR 0002 — PostgreSQL as Primary Data Store

## Status
Accepted

## Context
The system needs to support complex spending analysis, time-series forecasting, live portfolio valuation, and recurring rules — all with structured relational data.

## Decision
Use PostgreSQL hosted on a cloud server or VPS as the sole data store.

## Alternatives considered
- SQLite — insufficient for complex analytical queries and concurrent writes from bot + SMS forwarder
- Managed services (Supabase, PlanetScale) — add vendor lock-in

## Consequences
- Full SQL query power for spending analysis and forecasting
- Requires a running server (VPS or cloud instance)
- Go backend connects via standard `database/sql` + `pgx` driver
