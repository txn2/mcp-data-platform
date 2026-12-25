-- What a published call sent, when the person who published it said so (#3425). It names its call:
-- the previous release saves over an example of the same name and leaves this column, whose values are then another call's.
ALTER TABLE api_endpoint_examples ADD COLUMN IF NOT EXISTS sent JSONB;
