-- A join table without id and an ordered two-column reference.
CREATE TABLE post_tags (
    tag_id BIGINT,
    post_id UUID,
    PRIMARY KEY (tag_id, post_id)
);
CREATE TABLE votes (
    id UUID PRIMARY KEY,
    tag BIGINT NOT NULL,
    post UUID NOT NULL,
    FOREIGN KEY (tag, post) REFERENCES post_tags(tag_id, post_id)
);
