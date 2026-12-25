-- A value of a prompt is written {{name}} (#3429): {name} stood for one too,
-- so a pair of braces in an example could not be written. Both releases put a
-- value in for {{name}}, so one that still runs serves the changed text alike.

-- What a version changed, and who refused it and why (#3428).
ALTER TABLE prompt_versions ADD COLUMN IF NOT EXISTS note TEXT NOT NULL DEFAULT '';
ALTER TABLE prompt_versions ADD COLUMN IF NOT EXISTS refusal TEXT NOT NULL DEFAULT '';
ALTER TABLE prompt_versions ADD COLUMN IF NOT EXISTS refused_by TEXT NOT NULL DEFAULT '';
ALTER TABLE prompt_versions ADD COLUMN IF NOT EXISTS refused_at TIMESTAMPTZ;
-- A waiting text no longer takes the name, description and tags along with it
-- (#3429). A draft the release before made does, and is approved as it was read.
ALTER TABLE prompt_versions ADD COLUMN IF NOT EXISTS text_only BOOLEAN NOT NULL DEFAULT FALSE;

-- The words, the person and the time of a request to offer a prompt to others,
-- the last refusal of one, and the prompt that took this one's place, which
-- superseded_by only names in words (#3428, #3451).
ALTER TABLE prompts ADD COLUMN IF NOT EXISTS request_message TEXT NOT NULL DEFAULT '';
ALTER TABLE prompts ADD COLUMN IF NOT EXISTS requested_by TEXT NOT NULL DEFAULT '';
ALTER TABLE prompts ADD COLUMN IF NOT EXISTS requested_at TIMESTAMPTZ;
-- The version that was offered: an approval gives others that one and no later.
ALTER TABLE prompts ADD COLUMN IF NOT EXISTS requested_version INTEGER NOT NULL DEFAULT 0;
ALTER TABLE prompts ADD COLUMN IF NOT EXISTS refusal TEXT NOT NULL DEFAULT '';
ALTER TABLE prompts ADD COLUMN IF NOT EXISTS refused_by TEXT NOT NULL DEFAULT '';
ALTER TABLE prompts ADD COLUMN IF NOT EXISTS refused_at TIMESTAMPTZ;
ALTER TABLE prompts ADD COLUMN IF NOT EXISTS superseded_by_id UUID REFERENCES prompts (id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_prompts_superseded_by_id ON prompts (superseded_by_id) WHERE superseded_by_id IS NOT NULL;

-- A request keeps its time and its person whichever release or tool writes it,
-- and takes both along when it ends, so the next one never shows them.
CREATE OR REPLACE FUNCTION prompt_request_follows() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    IF NOT NEW.review_requested THEN
        NEW.request_message := '';
        NEW.requested_by := '';
        NEW.requested_at := NULL;
        NEW.requested_version := 0;
    ELSIF TG_OP = 'INSERT' OR NOT OLD.review_requested THEN
        NEW.requested_at := COALESCE(NEW.requested_at, NOW());
        NEW.requested_by := COALESCE(NULLIF(NEW.requested_by, ''), NEW.owner_email);
        NEW.requested_version := COALESCE(NULLIF(NEW.requested_version, 0), NEW.version);
        NEW.refusal := '';
        NEW.refused_by := '';
        NEW.refused_at := NULL;
    END IF;
    IF NEW.status <> 'superseded' THEN
        NEW.superseded_by_id := NULL;
    END IF;
    RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS trg_prompts_request ON prompts;
CREATE TRIGGER trg_prompts_request BEFORE INSERT OR UPDATE OF review_requested, status ON prompts
    FOR EACH ROW EXECUTE FUNCTION prompt_request_follows();
UPDATE prompts SET requested_at = updated_at, requested_by = owner_email WHERE review_requested AND requested_at IS NULL;

-- Writes each {name} that names a value of the prompt as {{name}}. One inside
-- {{name}} is that value already and stays.
CREATE OR REPLACE FUNCTION pg_temp.prompt_values_in_braces(body TEXT, args JSONB) RETURNS TEXT LANGUAGE plpgsql AS $$
DECLARE
    named TEXT;
    kept CONSTANT TEXT := chr(1) || chr(2);
BEGIN
    IF jsonb_typeof(args) <> 'array' THEN
        RETURN body;
    END IF;
    FOR named IN SELECT DISTINCT a ->> 'name' FROM jsonb_array_elements(args) a WHERE COALESCE(a ->> 'name', '') <> '' LOOP
        body := replace(body, '{{' || named || '}}', kept);
        body := replace(body, '{' || named || '}', '{{' || named || '}}');
        body := replace(body, kept, '{{' || named || '}}');
    END LOOP;
    RETURN body;
END;
$$;

UPDATE prompt_versions SET content = pg_temp.prompt_values_in_braces(content, arguments)
 WHERE status = 'draft' AND content <> pg_temp.prompt_values_in_braces(content, arguments);

-- The earlier text stays as its version. A prompt of the configuration file is
-- left as its file writes it.
DO $$
DECLARE
    p RECORD;
    n INTEGER;
    body TEXT;
BEGIN
    FOR p IN SELECT * FROM prompts WHERE source <> 'system' AND content LIKE '%{%' FOR UPDATE LOOP
        body := pg_temp.prompt_values_in_braces(p.content, p.arguments);
        CONTINUE WHEN body = p.content;
        INSERT INTO prompt_versions (prompt_id, version, display_name, description, content, arguments, tags, author, status, approved_by, approved_at, created_at)
        VALUES (p.id, p.version, p.display_name, p.description, p.content, p.arguments, p.tags, p.owner_email, 'applied', p.approved_by, p.approved_at, p.updated_at)
        ON CONFLICT (prompt_id, version) DO NOTHING;
        SELECT GREATEST(MAX(version), p.version) + 1 INTO n FROM prompt_versions WHERE prompt_id = p.id;
        INSERT INTO prompt_versions (prompt_id, version, display_name, description, content, arguments, tags, author, status, approved_by, approved_at, note)
        VALUES (p.id, n, p.display_name, p.description, body, p.arguments, p.tags, '', 'applied', p.approved_by, p.approved_at,
                'Values are written {{name}} now. The text says the same.');
        UPDATE prompts SET content = body, version = n, embedding = NULL, embedding_model = '', embedding_text_hash = NULL WHERE id = p.id;
    END LOOP;
END;
$$;

-- After the texts above, whose new version says the same as the one offered.
UPDATE prompts SET requested_version = version WHERE review_requested AND requested_version = 0;
