-- A form that is sent again after the connection broke counts once (#3534):
-- each sending the page names is kept here for two days, and never its answers.
CREATE TABLE IF NOT EXISTS form_sends (
    id          TEXT PRIMARY KEY,
    endpoint_id UUID NOT NULL REFERENCES script_endpoints(id) ON DELETE CASCADE,
    started_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    done        BOOLEAN NOT NULL DEFAULT FALSE,
    -- When it was first sent, and whether the form's code accepted it. waiting:
    -- it was accepted and not stored, and is stored when it is sent again.
    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    accepted    BOOLEAN NOT NULL DEFAULT FALSE,
    waiting     BOOLEAN NOT NULL DEFAULT FALSE
);
CREATE INDEX IF NOT EXISTS idx_form_sends_started_at ON form_sends (started_at);
CREATE INDEX IF NOT EXISTS idx_form_sends_endpoint_id ON form_sends (endpoint_id);

-- The name a form last gave itself, for a picture of an asset that holds it and
-- for its sign-in page: neither runs the form's code.
ALTER TABLE script_endpoints ADD COLUMN IF NOT EXISTS form_title TEXT NOT NULL DEFAULT '';
