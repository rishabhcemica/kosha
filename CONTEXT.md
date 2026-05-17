# Kosha — Domain Glossary

## Transaction
A single movement of money in or out. Created from a Telegram natural-language message or an auto-forwarded bank SMS.

Fields: `amount` (positive), `direction` (debit | credit), `category`, `datetime`, `note` (raw input text), `source` (telegram | sms).

Not used for investments — those are a separate concept.

## Investment
Money deployed into a financial instrument. Separate from Transaction.

Fields: `type` (mutual_fund | stock | fd | crypto | gold | property | other), `name`, `amount` (cost basis), `quantity`, `date`, `is_recurring`.

If `is_recurring` is true, the Investment links to a RecurringRule.

## RecurringRule
A schedule that auto-generates Investment records on a fixed day each month, without user prompting. Remains active until the user explicitly modifies or cancels it.

Fields: `entity_type` (investment | transaction), `name`, `amount`, `day_of_month`, `active`.

## Asset
A holding the user owns, used for live portfolio valuation. Defined once, updated only on user instruction.

Types: stocks (ticker + quantity), mutual funds (scheme + units), property (description + estimated value updated manually).

## Category
A canonical label on a Transaction classifying its purpose.

Default list: `food`, `shopping`, `medical`, `transport`, `entertainment`, `utilities`, `rent`, `income`, `investment`, `other`.

The LLM auto-assigns a category when parsing input. The user can override. New categories can be added via the bot.

## FinancialGoal
A user-defined target that prescriptive suggestions optimize toward (e.g. "save ₹20K/month", "build 6-month emergency fund"). Set once, modifiable on request.

## Portfolio
The aggregate live value of all Assets. Stocks and mutual funds use live price/NAV feeds. Property value is manually updated.

## Forecast
A forward-looking projection shown as a range (not a point estimate). Three types: spending forecast, investment growth forecast, cash flow forecast. The system warns the user when historical data is insufficient (less than ~3 months) to produce a reliable forecast.

## Digest
A scheduled weekly summary pushed to the user via Telegram containing spending patterns, cash flow, net worth snapshot, and prescriptive suggestions relative to the FinancialGoal.

## Anomaly Alert
A real-time Telegram message triggered when the system detects an unusual pattern — e.g. spending spike in a category, missed recurring payment, or budget deviation.

## Dashboard
A mobile-first web interface for visualizing the full financial picture — spending trends, portfolio value, net worth, forecasts. Complements the Telegram bot, which handles conversational queries and alerts. Built with Go + HTMX (server-rendered, no separate frontend build step).

## Prescriptive Suggestion
A concrete actionable recommendation (not just a fact) generated relative to the user's FinancialGoal. Example: "Reduce dining spend by ₹1,500 this month to stay on track for your ₹20K savings goal."
