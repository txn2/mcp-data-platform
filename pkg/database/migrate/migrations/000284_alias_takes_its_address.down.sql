DROP TRIGGER IF EXISTS site_grants_record_address ON site_grants;
DROP TRIGGER IF EXISTS portal_view_shares_record_address ON portal_view_shares;
DROP TRIGGER IF EXISTS portal_shares_record_address ON portal_shares;
DROP FUNCTION IF EXISTS people_move_address(TEXT, TEXT);
DROP FUNCTION IF EXISTS people_record_grant_address();
DROP FUNCTION IF EXISTS people_record_share_address();
DROP FUNCTION IF EXISTS people_record_address(TEXT);
