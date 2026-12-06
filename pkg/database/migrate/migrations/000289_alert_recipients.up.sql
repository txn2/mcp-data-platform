-- Every platform alert takes the same recipients (#2909): one recipients
-- object of people, personas and channels in each alert's settings section,
-- in place of the recipients list, channels list or personas list each alert
-- kept its own way. What each alert named before is what it names after.
-- A section whose recipients is already an object is left alone.

-- The alerts that named people and channels.
UPDATE platform_settings
SET value = (value - 'recipients' - 'channels') || jsonb_build_object('recipients', jsonb_build_object(
        'people', CASE WHEN jsonb_typeof(value -> 'recipients') = 'array' THEN value -> 'recipients' ELSE '[]'::jsonb END,
        'personas', '[]'::jsonb,
        'channels', CASE WHEN jsonb_typeof(value -> 'channels') = 'array' THEN value -> 'channels' ELSE '[]'::jsonb END))
WHERE section IN ('review_queue_alert', 'approval_queue_alert', 'connection_auth_alert')
  AND jsonb_typeof(value) = 'object'
  AND jsonb_typeof(value -> 'recipients') IS DISTINCT FROM 'object';

-- The alerts that named channels only. Platform feedback's personas are who
-- may post, not who is told, and stay where they are.
UPDATE platform_settings
SET value = (value - 'channels') || jsonb_build_object('recipients', jsonb_build_object(
        'people', '[]'::jsonb,
        'personas', '[]'::jsonb,
        'channels', CASE WHEN jsonb_typeof(value -> 'channels') = 'array' THEN value -> 'channels' ELSE '[]'::jsonb END))
WHERE section IN ('script_run_alert', 'storage', 'webhook_alert', 'appdb_health', 'api_changes', 'platform_feedback')
  AND jsonb_typeof(value) = 'object'
  AND jsonb_typeof(value -> 'recipients') IS DISTINCT FROM 'object';

-- General feedback named personas, people and channels.
UPDATE platform_settings
SET value = (value - 'personas' - 'recipients' - 'channels') || jsonb_build_object('recipients', jsonb_build_object(
        'people', CASE WHEN jsonb_typeof(value -> 'recipients') = 'array' THEN value -> 'recipients' ELSE '[]'::jsonb END,
        'personas', CASE WHEN jsonb_typeof(value -> 'personas') = 'array' THEN value -> 'personas' ELSE '[]'::jsonb END,
        'channels', CASE WHEN jsonb_typeof(value -> 'channels') = 'array' THEN value -> 'channels' ELSE '[]'::jsonb END))
WHERE section = 'general_feedback'
  AND jsonb_typeof(value) = 'object'
  AND jsonb_typeof(value -> 'recipients') IS DISTINCT FROM 'object';
