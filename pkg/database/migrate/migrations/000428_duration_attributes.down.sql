-- A duration has no place in the types of before: it is kept as a whole number
-- of minutes, which it is stored as.
UPDATE attributes SET type = 'whole_number', unit = 'min' WHERE type = 'duration';
ALTER TABLE attributes DROP CONSTRAINT IF EXISTS attributes_type_check;
ALTER TABLE attributes ADD CONSTRAINT attributes_type_check
    CHECK (type IN ('text', 'long_text', 'whole_number', 'number', 'money', 'yes_no', 'date',
                    'choice', 'email', 'phone', 'link', 'person', 'connection'));
