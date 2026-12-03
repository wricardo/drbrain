-- Paid recalls to a depot as a per-tick level, so analytics can chart towing
-- separately from its fee.
--
-- The cash ledger cannot answer this alone: a tow is clamped to the balance, so
-- a broke player's recall records no row at all. The engine's Ledger.Tows is the
-- authoritative counter, and the tick hook already carries the frame, so it is
-- recorded beside the order gauges.
--
-- Nullable and written by the tick hook. A NULL means the row predates the
-- column, not a zero that never happened, so the reader skips it rather than
-- drawing a cliff to zero.
ALTER TABLE delivery_order_ticks
    ADD COLUMN IF NOT EXISTS tows integer;
