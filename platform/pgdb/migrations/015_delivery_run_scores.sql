-- Run scores are rebuildable projections of platform_sessions, not a second save.
ALTER TABLE delivery_sessions
    ADD COLUMN IF NOT EXISTS display_name text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS mode text NOT NULL DEFAULT 'standard',
    -- Preserve every uint64 seed bit by storing its signed bigint representation.
    ADD COLUMN IF NOT EXISTS seed bigint,
    ADD COLUMN IF NOT EXISTS tier integer NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS score bigint NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS run_over boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS end_reason text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS end_tick bigint,
    -- Nanoseconds retain ordering between rapid saves inside one PG microsecond.
    ADD COLUMN IF NOT EXISTS projection_saved_at_ns bigint;

CREATE INDEX IF NOT EXISTS delivery_sessions_leaderboard_idx
    ON delivery_sessions (city_id, mode, score DESC, created_at, id);
CREATE INDEX IF NOT EXISTS delivery_sessions_seed_leaderboard_idx
    ON delivery_sessions (city_id, mode, seed, score DESC, created_at, id);
