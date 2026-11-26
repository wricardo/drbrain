-- Per-tick order-state gauges for delivery analytics.
--
-- The order history is event-shaped: it knows when an order was raised,
-- delivered or expired, but not how many orders were open, waiting for a car,
-- or being carried at an arbitrary past tick. The per-tick snapshot log holds
-- that answer as a JSON frame per tick; these gauges answer it without decoding
-- frames.
--
-- This table is the small, long-lived companion: three counters per completed
-- tick, written from the same engine tick hook. A row is ~40 bytes, so the
-- full history of a long session stays cheap to keep and cheap to bucket.
--
-- seq exists only to give the existing "last value in bucket" analytics query
-- a stable tie-break. (session_id, tick) is already unique.
CREATE TABLE IF NOT EXISTS delivery_order_ticks (
    session_id        text    NOT NULL,
    tick              bigint  NOT NULL,
    seq               bigserial NOT NULL,
    open_orders       integer NOT NULL,
    unassigned_orders integer NOT NULL,
    carrying_orders   integer NOT NULL,
    PRIMARY KEY (session_id, tick)
);
