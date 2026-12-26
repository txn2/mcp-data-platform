-- An outdated asset names the asset to use instead (#3363), and the owners of
-- the assets that use a deleted one are told once (#3364). Only additions.
ALTER TABLE portal_asset_status ADD COLUMN IF NOT EXISTS replaced_by TEXT NOT NULL DEFAULT '';
ALTER TABLE portal_assets       ADD COLUMN IF NOT EXISTS users_told_at TIMESTAMPTZ;
