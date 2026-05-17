# ADR 0004 — Container-Based Deployment

## Status
Accepted

## Context
The system has two runtime components (Go app + PostgreSQL) and needs to be portable across environments.

## Decision
Package the entire stack with Docker + docker-compose. A single `docker compose up` starts everything. A detailed installation guide will be provided post-implementation.

## Alternatives considered
- Bare-metal deploy — not portable, environment-specific setup required
- Kubernetes — overkill for a single-user personal finance app

## Consequences
- Portable across any Linux VPS, Mac, or Windows with Docker installed
- PostgreSQL data persisted via a named Docker volume
- Go app built via multi-stage Dockerfile (builder → minimal runtime image)
- Environment variables (API keys, bot token, DB creds) managed via `.env` file
