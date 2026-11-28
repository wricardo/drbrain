-- Per-move progress log for Tesla sessions.
--
-- platform_sessions stays the authoritative save: it holds the latest state
-- only. Tesla has no clock, so the analogue of delivery's tick log is one row
-- per attempted move plus one marker row per reset, written from the service
-- mutation path (never from the payload), and read back by the analytics
-- charts.
--
-- The three counters a run is judged on live here: total moves, resets, and
-- parks collected since the last reset. A reset marker shares the move number
-- reached so far with a higher reset_count, so (move_number, reset_count) is
-- unique and orders chronologically: a reset at move k sorts after the move
-- that reached k and before the next attempt, which becomes k+1.
--
-- No foreign key to platform_sessions: rows are derived data written as the
-- run happens, and the service deletes them with the session.
CREATE TABLE IF NOT EXISTS tesla_session_progress (
    session_id    text        NOT NULL,
    move_number   bigint      NOT NULL,
    reset_count   integer     NOT NULL,
    segment_moves integer     NOT NULL,
    parks         integer     NOT NULL,
    kind          text        NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (session_id, move_number, reset_count)
);

-- The primary key already serves the only read pattern (one session, ordered
-- by move). This index serves cross-session retention and orphan cleanup, e.g.
-- after a save is deleted out of band.
CREATE INDEX IF NOT EXISTS tesla_session_progress_created_idx
    ON tesla_session_progress (created_at);
