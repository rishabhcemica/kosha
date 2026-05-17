CREATE TABLE IF NOT EXISTS assets (
    id BIGSERIAL PRIMARY KEY,
    kind TEXT NOT NULL CHECK (kind IN ('mutual_fund', 'stock', 'fd', 'crypto', 'gold', 'property', 'other')),
    name TEXT NOT NULL,
    external_id TEXT NOT NULL DEFAULT '',
    quantity DOUBLE PRECISION NOT NULL DEFAULT 0,
    manual_value_paise BIGINT,
    last_price_paise BIGINT,
    last_priced_at TIMESTAMPTZ,
    active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS assets_kind_active_idx ON assets (kind, active);
CREATE INDEX IF NOT EXISTS assets_external_id_idx ON assets (external_id) WHERE external_id <> '';
