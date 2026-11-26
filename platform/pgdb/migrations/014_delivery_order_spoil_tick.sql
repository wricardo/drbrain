-- Last safe delivery tick for cold cargo. Historical orders without a cargo
-- timer retain zero; only state SPOILED contributes to the spoiled metric.
ALTER TABLE delivery_order_history
    ADD COLUMN IF NOT EXISTS spoil_tick bigint NOT NULL DEFAULT 0;
