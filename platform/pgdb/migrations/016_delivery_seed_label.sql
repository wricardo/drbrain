-- A seed is a label, not a number: "euaeuaeu" names a world as legitimately as
-- "7". The engine derives its uint64 from whatever the player supplied, so the
-- label is what has to be stored and reported back for a run to replay
-- verbatim. `seed` (bigint) stays as-is: it is the derived value, already
-- indexed, and rows written before this migration have no label.
ALTER TABLE delivery_sessions
    ADD COLUMN IF NOT EXISTS seed_label text NOT NULL DEFAULT '';

-- Filter by label, the way the API now takes a seed. Rows projected before this
-- migration keep an empty label; the query falls back to the bigint form.
CREATE INDEX IF NOT EXISTS delivery_sessions_seed_label_leaderboard_idx
    ON delivery_sessions (city_id, mode, seed_label, score DESC, created_at, id);
