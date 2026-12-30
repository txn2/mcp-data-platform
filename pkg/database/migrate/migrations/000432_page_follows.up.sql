-- A person's own choice to follow or stop following a project's page (#3596).
-- Without a row, the people who made it, are assigned to it, or wrote in its
-- discussion follow it.
CREATE TABLE IF NOT EXISTS portal_page_follows (
    page_id    TEXT NOT NULL REFERENCES portal_knowledge_pages(id) ON DELETE CASCADE,
    email      TEXT NOT NULL,
    following  BOOLEAN NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (page_id, email)
);
