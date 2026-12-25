import type { Config } from "@/api/admin/hooks/connectionEditor";
import { textOf } from "../config";

// How systems sign the requests they send, which is what the portal has to do
// for them. The names and values are the ones the server knows.

export interface Signing {
  header: string;
  prefix: string;
  /** The whole header where it is more than a start and the signature. */
  pattern: string;
  signed: string;
  encoding: "hex" | "base64";
  timeHeader: string;
  idHeader: string;
}

const PLAIN: Signing = { header: "X-Signature", prefix: "", pattern: "", signed: "body", encoding: "hex", timeHeader: "", idHeader: "" };
const STANDARD: Signing = { ...PLAIN, header: "webhook-signature", prefix: "v1,", signed: "id.timestamp.body", encoding: "base64", timeHeader: "webhook-timestamp", idHeader: "webhook-id" };
const BY_VERSION: Signing = { ...PLAIN, prefix: "v0=", signed: "v0:{timestamp}:{body}" };

const SYSTEMS: Record<string, Signing> = {
  standard_webhooks: STANDARD,
  github: { ...PLAIN, header: "X-Hub-Signature-256", prefix: "sha256=" },
  gitlab: STANDARD,
  jira: { ...PLAIN, header: "X-Hub-Signature", prefix: "sha256=" },
  linear: { ...PLAIN, header: "Linear-Signature" },
  teams: { ...PLAIN, header: "Authorization", pattern: "HMAC {signature}", encoding: "base64" },
  platform: { ...PLAIN, prefix: "sha256=", signed: "timestamp.body", timeHeader: "X-Timestamp" },
  shopify: { ...PLAIN, header: "X-Shopify-Hmac-SHA256", encoding: "base64" },
  slack: { ...BY_VERSION, header: "X-Slack-Signature", timeHeader: "X-Slack-Request-Timestamp" },
  stripe: { ...PLAIN, header: "Stripe-Signature", pattern: "t={timestamp},v1={signature}", signed: "timestamp.body" },
  zoom: { ...BY_VERSION, header: "x-zm-signature", timeHeader: "x-zm-request-timestamp" },
};

export const SYSTEM_NAMES = [
  ["", "None of these"], ["standard_webhooks", "Standard Webhooks"], ["github", "GitHub"], ["gitlab", "GitLab"], ["jira", "Jira"], ["linear", "Linear"],
  ["teams", "Microsoft Teams"], ["platform", "This portal"], ["shopify", "Shopify"], ["slack", "Slack"], ["stripe", "Stripe"], ["zoom", "Zoom"],
] as const;

export const signingOf = (system: string): Signing => SYSTEMS[system] ?? PLAIN;

/** The settings with what the system does, where they say nothing of their own. */
export function signingNow(config: Config): Signing {
  const usual = signingOf(textOf(config, "hmac_preset"));
  const prefix = textOf(config, "hmac_prefix");
  const own = (key: string, value: string) => textOf(config, key).trim() || value;
  return {
    header: own("hmac_signature_header", usual.header),
    prefix: prefix || usual.prefix,
    // A start of its own takes the place of the whole text.
    pattern: textOf(config, "hmac_header_pattern") || (textOf(config, "hmac_header_format") === "stripe" ? "t={timestamp},v1={signature}" : usual.pattern),
    signed: own("hmac_signed", usual.signed),
    encoding: own("hmac_encoding", usual.encoding) === "base64" ? "base64" : "hex",
    timeHeader: own("hmac_timestamp_header", usual.timeHeader),
    idHeader: own("hmac_id_header", usual.idHeader),
  };
}

export const signsTime = (signed: string): boolean => /timestamp/.test(signed);
export const signsId = (signed: string): boolean => /^id\.|\{id\}/.test(signed);

/** The headers a request gets, with made-up values. */
export function exampleOf(config: Config): string {
  const s = signingNow(config);
  const signature = s.encoding === "hex" ? "5257a869e7ecebed…" : "K8v9Qm3xT0lZ7g…";
  const time = textOf(config, "hmac_timestamp_unit") === "milliseconds" ? "1766441400000" : "1766441400";
  const value = s.pattern ? s.pattern.replace("{signature}", signature).replace("{timestamp}", time) : s.prefix + signature;
  const lines = [`${s.header}: ${value}`];
  if (signsTime(s.signed) && s.timeHeader) lines.push(`${s.timeHeader}: ${time}`);
  if (signsId(s.signed) && s.idHeader) lines.push(`${s.idHeader}: 7f3c…`);
  return lines.join("\n");
}

/** The headers that signing a request sets, so that nobody sets them a second time. */
export function signingHeaders(config: Config): string[] {
  const s = signingNow(config);
  return [s.header, signsTime(s.signed) ? s.timeHeader : "", signsId(s.signed) ? s.idHeader : ""].filter(Boolean);
}
