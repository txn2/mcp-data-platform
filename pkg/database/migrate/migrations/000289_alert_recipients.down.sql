-- Each alert's recipients go back to the lists it kept before #2909. A
-- persona named on an alert other than General feedback, and a person named
-- on an alert that took channels only, have nowhere to go and are dropped.

UPDATE platform_settings
SET value = (value - 'recipients') || jsonb_build_object(
        'recipients', COALESCE(value -> 'recipients' -> 'people', '[]'::jsonb),
        'channels', COALESCE(value -> 'recipients' -> 'channels', '[]'::jsonb))
WHERE section IN ('review_queue_alert', 'approval_queue_alert', 'connection_auth_alert')
  AND jsonb_typeof(value -> 'recipients') = 'object';

UPDATE platform_settings
SET value = (value - 'recipients') || jsonb_build_object(
        'channels', COALESCE(value -> 'recipients' -> 'channels', '[]'::jsonb))
WHERE section IN ('script_run_alert', 'storage', 'webhook_alert', 'appdb_health', 'api_changes', 'platform_feedback')
  AND jsonb_typeof(value -> 'recipients') = 'object';

UPDATE platform_settings
SET value = (value - 'recipients') || jsonb_build_object(
        'personas', COALESCE(value -> 'recipients' -> 'personas', '[]'::jsonb),
        'recipients', COALESCE(value -> 'recipients' -> 'people', '[]'::jsonb),
        'channels', COALESCE(value -> 'recipients' -> 'channels', '[]'::jsonb))
WHERE section = 'general_feedback'
  AND jsonb_typeof(value -> 'recipients') = 'object';
