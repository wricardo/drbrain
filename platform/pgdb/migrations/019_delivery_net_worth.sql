-- Net worth and score as per-tick levels, so analytics can chart whether the
-- decisions compounded rather than only what cash did.
--
-- Net worth is money plus fleet resale plus owned kitchens at bid: the same
-- figure the score's cash term uses, which is why it is worth watching next to
-- the cash balance (which alone reads as a loss every time a vehicle is bought).
--
-- Nullable and written by the tick hook alongside the order gauges. A NULL means
-- the row predates the column, not a zero that never happened, so the reader
-- skips it rather than drawing a cliff to zero.
ALTER TABLE delivery_order_ticks
    ADD COLUMN IF NOT EXISTS net_worth bigint,
    ADD COLUMN IF NOT EXISTS score integer;
