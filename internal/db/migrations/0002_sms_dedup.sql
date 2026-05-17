ALTER TABLE transactions
    ADD COLUMN IF NOT EXISTS dedup_hash TEXT;

CREATE UNIQUE INDEX IF NOT EXISTS transactions_dedup_hash_uidx
    ON transactions (dedup_hash)
    WHERE dedup_hash IS NOT NULL;
