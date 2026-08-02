-- 0082_round_table_profiles — named, reusable round-table configurations
-- (seat roster incl. per-seat model/persona, plus table framing) so the
-- operator doesn't rebuild the same panel for every discussion. Purely
-- additive: touches NO existing table; DROP TABLE round_table_profiles
-- reverts it.

CREATE TABLE IF NOT EXISTS round_table_profiles (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL UNIQUE,
    seats      JSONB NOT NULL DEFAULT '[]'::jsonb, -- [{provider, model, account_id, persona}]
    framing    TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS round_table_profiles_name_idx
    ON round_table_profiles (name);
