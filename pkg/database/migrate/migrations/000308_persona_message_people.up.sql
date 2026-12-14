-- Messaging other people by name, from the assistant or an automation, is a
-- persona permission (#3044). False: nobody could do it before this, and an
-- administrator decides who may.
ALTER TABLE persona_definitions ADD COLUMN IF NOT EXISTS message_people BOOLEAN NOT NULL DEFAULT FALSE;
