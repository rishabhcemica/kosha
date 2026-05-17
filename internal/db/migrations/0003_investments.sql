CREATE TABLE IF NOT EXISTS investments (
    id BIGSERIAL PRIMARY KEY,
    kind TEXT NOT NULL CHECK (kind IN ('mutual_fund', 'stock', 'fd', 'crypto', 'gold', 'property', 'other')),
    name TEXT NOT NULL,
    amount_paise BIGINT NOT NULL CHECK (amount_paise > 0),
    quantity DOUBLE PRECISION NOT NULL DEFAULT 0,
    occurred_at TIMESTAMPTZ NOT NULL,
    note TEXT NOT NULL DEFAULT '',
    recurring_rule_id BIGINT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS investments_occurred_at_idx ON investments (occurred_at DESC);
CREATE INDEX IF NOT EXISTS investments_kind_idx ON investments (kind);

CREATE TABLE IF NOT EXISTS recurring_rules (
    id BIGSERIAL PRIMARY KEY,
    entity_kind TEXT NOT NULL CHECK (entity_kind IN ('investment', 'transaction')),
    investment_kind TEXT,
    name TEXT NOT NULL,
    amount_paise BIGINT NOT NULL CHECK (amount_paise > 0),
    quantity DOUBLE PRECISION NOT NULL DEFAULT 0,
    day_of_month SMALLINT NOT NULL CHECK (day_of_month BETWEEN 1 AND 31),
    active BOOLEAN NOT NULL DEFAULT TRUE,
    last_executed_on DATE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS recurring_rules_active_dom_idx
    ON recurring_rules (active, day_of_month);
