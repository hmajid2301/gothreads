-- +goose Up
-- +goose StatementBegin
CREATE TABLE colour_overrides (
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    swatch_a TEXT NOT NULL,
    swatch_b TEXT NOT NULL,
    verdict TEXT NOT NULL CHECK (verdict IN ('clash', 'fine')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, swatch_a, swatch_b),
    CHECK (swatch_a IN ('Beige', 'Black', 'Blue', 'Brown', 'Burgundy', 'Green', 'Grey', 'Light blue', 'Navy',
        'Orange', 'Pattern', 'Pink', 'Purple', 'Red', 'Stripes', 'White', 'Yellow')),
    CHECK (swatch_b IN ('Beige', 'Black', 'Blue', 'Brown', 'Burgundy', 'Green', 'Grey', 'Light blue', 'Navy',
        'Orange', 'Pattern', 'Pink', 'Purple', 'Red', 'Stripes', 'White', 'Yellow')),
    CHECK (NOT (swatch_a IN ('Pattern', 'Stripes') AND swatch_b IN ('Pattern', 'Stripes')))
);

ALTER TABLE colour_overrides ENABLE ROW LEVEL SECURITY;
ALTER TABLE colour_overrides FORCE ROW LEVEL SECURITY;

CREATE POLICY colour_overrides_owner ON colour_overrides USING (user_id = app_current_user_id());

GRANT SELECT, INSERT, UPDATE, DELETE ON colour_overrides TO gothreads_app_user;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP POLICY IF EXISTS colour_overrides_owner ON colour_overrides;
DROP TABLE IF EXISTS colour_overrides;
-- +goose StatementEnd
