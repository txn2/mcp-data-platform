-- 000428: a length of time as an attribute's type (#3711), kept in whole
-- minutes as item_attribute_values.number_value. The previous release shows a
-- group that has one and refuses to set it.
ALTER TABLE attributes DROP CONSTRAINT IF EXISTS attributes_type_check;
ALTER TABLE attributes ADD CONSTRAINT attributes_type_check
    CHECK (type IN ('text', 'long_text', 'whole_number', 'number', 'money', 'duration', 'yes_no', 'date',
                    'choice', 'email', 'phone', 'link', 'person', 'connection'));
