-- The certificate each site domain serves, as the platform last read it
-- (#3114): one TLS handshake to the name, on add, every 12 hours and when
-- someone asks. Only the issuer, the expiry, the error and the addresses are
-- kept, never the certificate. warned_days is the last expiry notice sent for
-- not_after (14, then 3); a new not_after clears it.
CREATE TABLE IF NOT EXISTS site_domain_certificates (
    hostname     TEXT        NOT NULL PRIMARY KEY REFERENCES site_domains(hostname) ON DELETE CASCADE,
    state        TEXT        NOT NULL,
    issuer       TEXT        NOT NULL DEFAULT '',
    not_after    TIMESTAMPTZ,
    last_error   TEXT        NOT NULL DEFAULT '',
    addresses    TEXT[]      NOT NULL DEFAULT '{}',
    expected     TEXT[]      NOT NULL DEFAULT '{}',
    checked_at   TIMESTAMPTZ NOT NULL,
    requested_at TIMESTAMPTZ,
    warned_days  INT
);
CREATE INDEX IF NOT EXISTS idx_site_domain_certificates_checked ON site_domain_certificates (checked_at);
