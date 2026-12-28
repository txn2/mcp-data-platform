-- A prompt shared before opens of prompts were counted is not new to anyone
-- (#3661): as for files (000371), this row keeps when counting began, under a
-- person and a prompt nobody has.
INSERT INTO portal_opens (user_id, target_type, target_id) VALUES ('*', 'prompt', '*') ON CONFLICT DO NOTHING;
