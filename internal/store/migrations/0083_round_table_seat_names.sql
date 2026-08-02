-- 0083_round_table_seat_names — named seats: several members may share a
-- provider when each carries a distinct display name (a council of
-- personas all backed by one vendor). seat_name records WHO spoke;
-- empty = classic provider-identified seat. Additive; DROP COLUMN reverts.

ALTER TABLE round_table_messages
    ADD COLUMN IF NOT EXISTS seat_name TEXT NOT NULL DEFAULT '';
