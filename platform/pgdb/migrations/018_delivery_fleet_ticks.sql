-- Per-tick fleet composition for delivery analytics.
--
-- Fleet size and mix are levels, not events: a car bought on tick 40 and sold
-- on tick 90 cannot be reconstructed from the cash ledger (purchases and
-- resales are rows; a fleet is a state). The tick hook therefore records the
-- count per car class on every completed tick, next to the order gauges.
--
-- car_class is the catalogue key ("scooter", "van", …). The row with the empty
-- class is the whole-fleet total for that tick, written by the same pass that
-- counts the classes: storing it keeps the total chart a single-row read
-- instead of a pivot, and the two can never disagree because one function
-- computes both.
--
-- One row per (session, tick, class) — four shipped classes plus the total, so
-- a tick costs five small rows. Rows live for the life of the session and are
-- deleted with it. There is no retention window and no backfill: a session
-- recorded before this migration starts its fleet charts at its first
-- recorded tick after it.
--
-- seq exists only to give the generic "last value in each bucket" analytics
-- query a stable tie-break; (session_id, tick, car_class) is already unique.
CREATE TABLE IF NOT EXISTS delivery_fleet_ticks (
    session_id text    NOT NULL,
    tick       bigint  NOT NULL,
    car_class  text    NOT NULL,
    seq        bigserial NOT NULL,
    cars       integer NOT NULL,
    PRIMARY KEY (session_id, tick, car_class)
);
