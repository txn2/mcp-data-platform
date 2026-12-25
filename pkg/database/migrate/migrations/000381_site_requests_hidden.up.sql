-- A person who manages a site can hide a request that was declined (#3380).
-- The request itself stays in Approvals and in the lists of the other managers.
CREATE TABLE IF NOT EXISTS site_requests_hidden (
    site_id    TEXT        NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
    email      TEXT        NOT NULL,
    request_id TEXT        NOT NULL REFERENCES approval_requests(id) ON DELETE CASCADE,
    hidden_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (site_id, email, request_id)
);
