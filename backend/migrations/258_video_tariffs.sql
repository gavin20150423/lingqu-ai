-- Public selling prices start empty. Account credentials describe providers,
-- and must never be used to seed the selling price for a public model.
CREATE TABLE IF NOT EXISTS video_tariffs (
    model VARCHAR(128) NOT NULL CHECK (model <> '' AND model = trim(model)),
    resolution VARCHAR(32) NOT NULL CHECK (resolution <> '' AND resolution = trim(resolution)),
    billing_unit VARCHAR(16) NOT NULL CHECK (billing_unit IN ('per_second', 'per_request')),
    unit_price NUMERIC(20, 8) NOT NULL CHECK (unit_price >= 0 AND unit_price < 1000000000000),
    reference_video_multiplier NUMERIC(20, 8) NOT NULL
        CHECK (reference_video_multiplier >= 1 AND reference_video_multiplier < 1000000000000),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (model, resolution)
);
