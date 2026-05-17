# ADR 0001 — SMS Forwarding for Automatic Transaction Capture

## Status
Accepted

## Context
The user wants spending recorded automatically without manual entry. The user is on Android and banks send SMS alerts.

## Decision
Use an Android SMS Forwarder app to automatically push bank SMS messages to the Telegram bot. The bot parses them into Transactions using an LLM.

## Alternatives considered
- Manual Telegram entry only — requires user to remember to log every transaction
- iOS approach — not applicable; user is on Android
- Bank API integration — Indian banks have limited/no open banking APIs; high complexity, low coverage

## Consequences
- Hands-free transaction capture from bank SMS
- Requires the user to install and configure an SMS forwarder app on their phone
- SMS format varies by bank — LLM parser must handle multiple formats gracefully
- Non-bank spending (cash, UPI apps without SMS) still requires manual Telegram entry
