import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  ConfigGroup,
  PEMTextarea,
  update,
  type ConfigFormProps,
} from "./fields";

// TLSMaterialEditor renders the per-connection mTLS material section:
// client cert + private key (both required together) and an optional
// CA bundle for upstreams behind a private root. The fields are
// optional for every auth mode and required when auth_mode is "mtls"
// (the cert itself is the credential). PEM blocks are pasted into
// textareas rather than file-picked because operators commonly
// receive the material as text from their PKI tooling and the
// uniform paste path keeps the read-after-save flow trivial: the
// server returns the cert verbatim and the private key as
// [REDACTED], and we surface the leaf certificate's expiry from a
// server-computed field so the badge does not duplicate the parse
// logic in JavaScript.
export function TLSMaterialEditor({
  config,
  onChange,
  onOpenHelp,
}: ConfigFormProps & { onOpenHelp: () => void }) {
  const expiry = String(config.mtls_cert_not_after ?? "");
  const isMTLSMode = config.auth_mode === "mtls";
  return (
    <ConfigGroup
      title={
        <span className="flex items-center gap-2">
          TLS / mTLS
          {isMTLSMode && (
            <Badge variant="secondary">required for auth_mode: mtls</Badge>
          )}
        </span>
      }
      action={
        <Button type="button" variant="link" size="xs" onClick={onOpenHelp}>
          Learn about TLS / mTLS
        </Button>
      }
    >
      <PEMTextarea
        label="Client certificate (PEM)"
        value={String(config.mtls_client_cert_pem ?? "")}
        onChange={(v) => onChange(update(config, "mtls_client_cert_pem", v))}
        placeholder="-----BEGIN CERTIFICATE-----&#10;...&#10;-----END CERTIFICATE-----"
      />
      <PEMTextarea
        label="Client private key (PEM)"
        help="Encrypted at rest. Use [REDACTED] to keep the existing value when re-saving."
        value={String(config.mtls_client_key_pem ?? "")}
        onChange={(v) => onChange(update(config, "mtls_client_key_pem", v))}
        placeholder="-----BEGIN PRIVATE KEY-----&#10;...&#10;-----END PRIVATE KEY-----"
        sensitive
      />
      <PEMTextarea
        label="CA bundle (PEM)"
        value={String(config.tls_ca_bundle_pem ?? "")}
        onChange={(v) => onChange(update(config, "tls_ca_bundle_pem", v))}
        placeholder="-----BEGIN CERTIFICATE-----&#10;...&#10;-----END CERTIFICATE-----"
      />
      {expiry && <CertExpiryBadge notAfter={expiry} />}
    </ConfigGroup>
  );
}

// CertExpiryBadge renders a one-line summary of the client cert's
// NotAfter, variant-coded by remaining time. Treats every input as a
// server-formatted RFC3339 string (the admin handler computes this
// server-side via crypto/x509). A parse failure renders nothing
// rather than guessing.
function CertExpiryBadge({ notAfter }: { notAfter: string }) {
  const ms = Date.parse(notAfter);
  if (Number.isNaN(ms)) return null;
  const days = Math.floor((ms - Date.now()) / (24 * 60 * 60 * 1000));
  if (days < 0) {
    return (
      <Badge variant="danger">
        Certificate expired {-days} day{-days === 1 ? "" : "s"} ago
      </Badge>
    );
  }
  if (days < 30) {
    return (
      <Badge variant="warning">
        Certificate expires in {days} day{days === 1 ? "" : "s"}
      </Badge>
    );
  }
  return (
    <Badge variant="success">Certificate valid for {days} more days</Badge>
  );
}
