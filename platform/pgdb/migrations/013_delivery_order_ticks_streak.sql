-- The on-time delivery streak is a live ledger counter; without a per-tick
-- row there is no way to chart it after the fact, because it is reset by late
-- deliveries and expiries rather than derived from order outcomes alone.
--
-- It lives on delivery_order_ticks so the tick hook keeps writing one small
-- row per completed tick (the same write that already carries the order
-- gauges). The column is NULLABLE on purpose: rows recorded before it existed
-- have no knowable streak, and a 0 default would draw a false zero line under
-- a run that was actually alive at that time. Readers skip NULL, so the streak
-- chart starts at the first tick recorded after this migration.
ALTER TABLE delivery_order_ticks
    ADD COLUMN IF NOT EXISTS on_time_streak integer;
