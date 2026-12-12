-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS outfit_tags (
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    outfit_id UUID NOT NULL REFERENCES outfits (id) ON DELETE CASCADE,
    tag TEXT NOT NULL CHECK (tag = lower(btrim(tag)) AND char_length(tag) BETWEEN 1 AND 24),
    PRIMARY KEY (outfit_id, tag)
);

CREATE INDEX IF NOT EXISTS outfit_tags_user_tag_idx ON outfit_tags (user_id, tag);

ALTER TABLE outfit_tags ENABLE ROW LEVEL SECURITY;
ALTER TABLE outfit_tags FORCE ROW LEVEL SECURITY;

CREATE POLICY outfit_tags_owner ON outfit_tags USING (user_id = app_current_user_id());
CREATE POLICY outfit_tags_shared ON outfit_tags FOR SELECT
    USING (EXISTS (SELECT 1 FROM outfits o WHERE o.id = outfit_tags.outfit_id));

GRANT SELECT, INSERT, UPDATE, DELETE ON outfit_tags TO gothreads_app_user;

INSERT INTO outfit_tags (user_id, outfit_id, tag)
SELECT user_id, id, lower(occasion) FROM outfits WHERE occasion IS NOT NULL;

ALTER TABLE outfits DROP COLUMN IF EXISTS occasion;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE outfits
    ADD COLUMN IF NOT EXISTS occasion TEXT CHECK (
        occasion IN ('Casual', 'Business Casual', 'Date Night', 'Formal', 'Athletic', 'Weekend', 'Travel')
    );

UPDATE outfits o
SET occasion = t.occasion
FROM (
    SELECT DISTINCT ON (outfit_id) outfit_id, initcap(tag) AS occasion
    FROM outfit_tags
    WHERE initcap(tag) IN ('Casual', 'Business Casual', 'Date Night', 'Formal', 'Athletic', 'Weekend', 'Travel')
    ORDER BY outfit_id, tag
) t
WHERE t.outfit_id = o.id;

DROP POLICY IF EXISTS outfit_tags_shared ON outfit_tags;
DROP POLICY IF EXISTS outfit_tags_owner ON outfit_tags;
DROP TABLE IF EXISTS outfit_tags;
-- +goose StatementEnd
