-- An API key that is not a person's acts under its own address, whatever its
-- contact is (#3421). The contact, who to ask about the key, moves out of email
-- into a column of its own, and the trigger keeps moving it while a replica of
-- the release before this one still writes email. was_contact marks a key with a
-- contact for an administrator to look at once.
ALTER TABLE api_keys ADD COLUMN contact TEXT NOT NULL DEFAULT '';
ALTER TABLE api_keys ADD COLUMN was_contact BOOLEAN NOT NULL DEFAULT FALSE;
-- What the key acts as: apikey:<acts_as> and <acts_as>@apikey.local. It is the
-- key's name, or for a name that a key had before, the name and the start of
-- this key's id: what the other key had stays closed to it.
ALTER TABLE api_keys ADD COLUMN acts_as TEXT NOT NULL DEFAULT '';
-- The user id of the person a key was made for. A key made while their address
-- was not verified acts for that user id only, and one without it for nobody
-- until it is confirmed.
ALTER TABLE api_keys ADD COLUMN user_subject TEXT NOT NULL DEFAULT '';
UPDATE api_keys SET acts_as = name;

-- For the address a person gets whose own is stated as not verified: the one
-- that was stated, and whether that is still what their sign-ins say.
ALTER TABLE identity_subjects ADD COLUMN stated TEXT NOT NULL DEFAULT '';
ALTER TABLE identity_subjects ADD COLUMN doubted BOOLEAN NOT NULL DEFAULT FALSE;
CREATE INDEX idx_identity_subjects_stated ON identity_subjects (stated) WHERE stated <> '';
CREATE INDEX idx_identity_subjects_doubted ON identity_subjects (subject) WHERE doubted;
CREATE TRIGGER identity_subjects_people_changed AFTER UPDATE OF stated, doubted ON identity_subjects
    FOR EACH ROW WHEN (OLD.stated <> NEW.stated OR OLD.doubted <> NEW.doubted) EXECUTE FUNCTION people_changed_notify();

CREATE FUNCTION api_key_contact() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.email <> '' THEN
        NEW.contact := CASE WHEN NEW.email LIKE '%@apikey.local' THEN '' ELSE NEW.email END;
        NEW.was_contact := NEW.contact <> '' AND NEW.user_email = '';
        NEW.email := '';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_api_keys_contact BEFORE INSERT OR UPDATE OF email ON api_keys
    FOR EACH ROW EXECUTE FUNCTION api_key_contact();

-- The pair of an address of a key stays when the key is gone, so it says that
-- the name was used, by a key of the configuration file too.
CREATE FUNCTION api_key_acts_as() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.acts_as := NEW.name;
    IF EXISTS (SELECT 1 FROM identity_subjects WHERE address = lower(NEW.name) || '@apikey.local')
       OR EXISTS (SELECT 1 FROM api_keys WHERE lower(acts_as) = lower(NEW.name) AND name <> NEW.name) THEN
        NEW.acts_as := NEW.name || '~' || left(NEW.id::text, 8);
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_api_keys_acts_as BEFORE INSERT ON api_keys
    FOR EACH ROW WHEN (NEW.user_email = '') EXECUTE FUNCTION api_key_acts_as();

-- What was given to a key ends with it. What it made stays under its address,
-- which no key has again, for an administrator to give to somebody. Two older
-- keys whose names differ in letter case only share an address, and what was
-- given to it stays until the last of them is deleted.
CREATE FUNCTION api_key_ends() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    own TEXT := lower(OLD.acts_as) || '@apikey.local';
BEGIN
    INSERT INTO identity_subjects (address, subject, from_person) VALUES (own, 'apikey:' || OLD.acts_as, FALSE) ON CONFLICT DO NOTHING;
    PERFORM pg_advisory_xact_lock(hashtext(own));
    IF EXISTS (SELECT 1 FROM api_keys WHERE user_email = '' AND lower(acts_as) = lower(OLD.acts_as)) THEN
        RETURN NULL;
    END IF;
    UPDATE portal_shares SET revoked = TRUE WHERE lower(shared_with_email) = own AND NOT revoked;
    UPDATE portal_view_shares SET revoked_at = NOW() WHERE lower(shared_with_email) = own AND revoked_at IS NULL;
    DELETE FROM site_grants WHERE email = own;
    DELETE FROM project_members WHERE lower(email) = own AND role <> 'lead';
    RETURN NULL;
END;
$$;

CREATE TRIGGER trg_api_keys_ends AFTER DELETE ON api_keys
    FOR EACH ROW WHEN (OLD.user_email = '') EXECUTE FUNCTION api_key_ends();

-- What a key did under its contact address so far is told apart by its user id,
-- apikey:<name>, which it always had. Everything that holds the user id stays
-- the key's as it is. The rest holds the address alone and is settled here, for
-- the keys of the configuration file too: their addresses are in what they did.
CREATE TEMP TABLE key_address AS
SELECT DISTINCT name, lower(btrim(address)) AS address, name || '@apikey.local' AS own FROM (
    SELECT name, email AS address FROM api_keys WHERE user_email = ''
    UNION SELECT substr(subject, 8), address FROM identity_subjects WHERE subject LIKE 'apikey:%'
    UNION SELECT substr(user_id, 8), user_email FROM audit_sessions WHERE user_id LIKE 'apikey:%'
    UNION SELECT substr(owner_id, 8), owner_email FROM portal_assets WHERE owner_id LIKE 'apikey:%'
) k WHERE btrim(address) <> '' AND address NOT LIKE '%@apikey.local';

UPDATE api_keys SET email = email WHERE email <> '';

-- An address that no person has and one key used: what was made under it is the
-- key's. Whoever the address is may still have been given things, somebody who
-- opens a share by mail or has not signed in yet, so what was given to it stays
-- with it, and the key gets the same beside it.
CREATE TEMP TABLE key_alone AS
SELECT min(name) AS name, address, min(own) AS own FROM key_address k
 WHERE NOT EXISTS (SELECT 1 FROM users u WHERE lower(u.email) = k.address OR lower(u.primary_email) = k.address)
   AND NOT EXISTS (SELECT 1 FROM user_aliases a WHERE lower(a.alias) = k.address)
   AND NOT EXISTS (SELECT 1 FROM identity_subjects s WHERE s.address = k.address AND s.from_person)
 GROUP BY address HAVING count(*) = 1;

-- Of an address that a person has too, the key's are the things the audit log
-- says it made.
CREATE TEMP TABLE key_made AS
SELECT DISTINCT k.name, k.address, k.own, a.tool_name AS tool, COALESCE(a.parameters->>'name', a.parameters->>'site') AS item
  FROM key_address k JOIN audit_logs a ON a.user_id = 'apikey:' || k.name
 WHERE a.success AND a.parameters->>'command' = 'create'
   AND a.tool_name IN ('manage_prompt', 'manage_script', 'manage_site', 'manage_application', 'manage_project');

UPDATE scripts s SET owner_email = k.own FROM (
    SELECT own, address, NULL AS item, name FROM key_alone
    UNION SELECT own, address, item, name FROM key_made WHERE tool = 'manage_script'
    UNION SELECT k.own, k.address, s1.name, k.name FROM key_address k
      JOIN script_versions v ON v.author_subject = 'apikey:' || k.name AND v.version = 1 JOIN scripts s1 ON s1.id = v.script_id
) k WHERE lower(s.owner_email) = k.address AND (k.item IS NULL OR s.name = k.item)
   AND NOT EXISTS (SELECT 1 FROM scripts o WHERE o.owner_email = k.own AND o.name = s.name);

-- A run acts for the author of its version.
UPDATE script_versions v SET author = k.own FROM key_address k, scripts s
 WHERE s.id = v.script_id AND lower(v.author) = k.address
   AND (v.author_subject = 'apikey:' || k.name OR v.author_subject = '' AND s.owner_email = k.own);

UPDATE prompts p SET owner_email = k.own FROM (
    SELECT own, address, NULL AS item FROM key_alone UNION SELECT own, address, item FROM key_made WHERE tool = 'manage_prompt'
) k WHERE lower(p.owner_email) = k.address AND (k.item IS NULL OR p.name = k.item)
   AND NOT EXISTS (SELECT 1 FROM prompts o WHERE o.owner_email = k.own AND o.name = p.name AND o.scope = 'personal');

UPDATE applications a SET owner_email = k.own FROM (
    SELECT own, address, NULL AS item FROM key_alone UNION SELECT own, address, item FROM key_made WHERE tool = 'manage_application'
) k WHERE lower(a.owner_email) = k.address AND (k.item IS NULL OR a.name = k.item);

-- A site and a project can have both: the person keeps theirs, and the key may
-- do what it did.
UPDATE sites s SET owner_email = lower(k.own) FROM key_alone k WHERE lower(s.owner_email) = k.address;
INSERT INTO site_grants (site_id, email, persona, level, granted_by)
SELECT DISTINCT s.id, lower(k.own), '', 'manage', s.owner_email FROM key_made k JOIN sites s ON s.name = k.item AND lower(s.owner_email) = k.address
 WHERE k.tool = 'manage_site'
ON CONFLICT DO NOTHING;
INSERT INTO site_grants (site_id, email, persona, level, granted_by, environments)
SELECT g.site_id, lower(k.own), '', g.level, g.granted_by, g.environments FROM key_alone k JOIN site_grants g ON g.email = k.address
ON CONFLICT DO NOTHING;

INSERT INTO project_members (project_id, email, persona, role, added_by)
SELECT DISTINCT ON (m.project_id, lower(k.own)) m.project_id, lower(k.own), '', m.role, m.added_by FROM key_made k JOIN projects p ON p.name = k.item
  JOIN project_members m ON m.project_id = p.id AND lower(m.email) = k.address
 WHERE k.tool = 'manage_project'
ON CONFLICT DO NOTHING;
INSERT INTO project_members (project_id, email, persona, role, added_by)
SELECT DISTINCT ON (m.project_id, k.own) m.project_id, lower(k.own), '', m.role, m.added_by FROM key_alone k JOIN project_members m ON lower(m.email) = k.address
ON CONFLICT DO NOTHING;

INSERT INTO portal_shares (id, token, asset_id, collection_id, prompt_id, resource_id, folder_path, created_by, expires_at, created_at,
        shared_with_email, hide_expiration, notice_text, permission, origin, access_mode)
SELECT replace(gen_random_uuid()::text, '-', ''), replace(gen_random_uuid()::text || gen_random_uuid()::text, '-', ''),
       s.asset_id, s.collection_id, s.prompt_id, s.resource_id, s.folder_path, s.created_by, s.expires_at, s.created_at,
       k.own, s.hide_expiration, s.notice_text, s.permission, s.origin, s.access_mode
  FROM key_alone k JOIN portal_shares s ON lower(s.shared_with_email) = k.address WHERE NOT s.revoked;
INSERT INTO portal_view_shares (id, view_id, shared_with_email, permission, created_by, created_at)
SELECT replace(gen_random_uuid()::text, '-', ''), s.view_id, k.own, s.permission, s.created_by, s.created_at
  FROM key_alone k JOIN portal_view_shares s ON lower(s.shared_with_email) = k.address WHERE s.revoked_at IS NULL;

-- A record of memory names the address alone. The key's are those of an address
-- of its own, and those kept at the moment of a call of its own to keep one.
UPDATE memory_records m SET created_by = k.own FROM key_alone k WHERE lower(m.created_by) = k.address;
UPDATE memory_records m SET created_by = k.own FROM key_address k JOIN audit_logs a ON a.user_id = 'apikey:' || k.name
 WHERE a.tool_name = 'memory_capture' AND a.success AND lower(m.created_by) = k.address
   AND a.timestamp BETWEEN m.created_at - INTERVAL '5 seconds' AND m.created_at + INTERVAL '5 seconds';

-- Requests to approve, those of an automation with its owner.
UPDATE approval_requests r SET requester_email = k.own FROM key_alone k WHERE lower(r.requester_email) = k.address;
UPDATE approval_requests r SET requester_email = k.own FROM key_address k, scripts s
 WHERE s.id = r.script_id AND s.owner_email = k.own AND lower(r.requester_email) = k.address;
UPDATE access_requests r SET owner_email = k.own FROM key_address k, portal_assets t
 WHERE r.target_type = 'asset' AND t.id = r.target_id AND t.owner_id = 'apikey:' || k.name AND lower(r.owner_email) = k.address;
UPDATE access_requests r SET requester_email = k.own FROM key_address k WHERE r.requester_id = 'apikey:' || k.name AND lower(r.requester_email) = k.address;

-- What holds the user id is the key's already. Its address beside it is who is
-- told about the thing, and that is not the contact.
UPDATE portal_assets t SET owner_email = k.own FROM key_address k WHERE t.owner_id = 'apikey:' || k.name AND lower(t.owner_email) = k.address;
UPDATE portal_collections t SET owner_email = k.own FROM key_address k WHERE t.owner_id = 'apikey:' || k.name AND lower(t.owner_email) = k.address;
UPDATE portal_views t SET owner_email = k.own FROM key_address k WHERE t.owner_id = 'apikey:' || k.name AND lower(t.owner_email) = k.address;
UPDATE resources t SET uploader_email = k.own FROM key_address k WHERE t.uploader_sub = 'apikey:' || k.name AND lower(t.uploader_email) = k.address;
UPDATE portal_threads t SET author_email = k.own FROM key_address k WHERE t.author_id = 'apikey:' || k.name AND lower(t.author_email) = k.address;
UPDATE portal_thread_events t SET author_email = k.own FROM key_address k WHERE t.author_id = 'apikey:' || k.name AND lower(t.author_email) = k.address;

-- The address no longer says who the key is.
DELETE FROM identity_subjects WHERE subject LIKE 'apikey:%' AND address NOT LIKE '%@apikey.local';
-- Every name that something is kept under was used, whether its key is there or
-- not.
INSERT INTO identity_subjects (address, subject, from_person)
SELECT DISTINCT ON (lower(name)) lower(name) || '@apikey.local', 'apikey:' || name, FALSE FROM (
    SELECT name FROM key_address UNION SELECT name FROM api_keys WHERE user_email = ''
    UNION SELECT substr(user_id, 8) FROM audit_sessions WHERE user_id LIKE 'apikey:%'
    UNION SELECT substr(owner_id, 8) FROM portal_assets WHERE owner_id LIKE 'apikey:%'
    UNION SELECT substr(owner_id, 8) FROM portal_collections WHERE owner_id LIKE 'apikey:%'
    UNION SELECT substr(uploader_sub, 8) FROM resources WHERE uploader_sub LIKE 'apikey:%'
    UNION SELECT substr(author_subject, 8) FROM script_versions WHERE author_subject LIKE 'apikey:%'
    UNION SELECT regexp_replace(address, '@apikey\.local$', '') FROM (
        SELECT owner_email AS address FROM scripts UNION SELECT owner_email FROM prompts UNION SELECT owner_email FROM applications
        UNION SELECT owner_email FROM sites UNION SELECT created_by FROM memory_records UNION SELECT email FROM project_members
        UNION SELECT email FROM site_grants UNION SELECT shared_with_email FROM portal_shares UNION SELECT shared_with_email FROM portal_view_shares
    ) a WHERE address LIKE '%@apikey.local'
) used WHERE name <> '' ON CONFLICT DO NOTHING;

DROP TABLE key_made, key_alone, key_address;
