import type { ReactNode } from "react";

import type { WebhookAuthView, WebhookConfig } from "@/api/admin/types";
import { SIZE, sayQuantity } from "@/lib/quantity";
import { sayCount } from "@/lib/values";
import { isSender, methodName, SENDERS, SIGNED, TESTS } from "../senders";
import { sayMinutes } from "../words";

// What a sender has to match, for each of the ways it can prove itself (#3494).

export type FactOf = [label: string, says: ReactNode];

const Code = ({ children }: { children: string }) => <code className="text-code wrap-anywhere">{children}</code>;
const inHeader = (header?: string) => <>Header <Code>{header ?? ""}</Code></>;

const DEFAULT_TOLERANCE = 300;

function whereSignature(a: WebhookAuthView): ReactNode {
  if (a.header_format === "stripe") return <>{inHeader(a.signature_header)}, after the timestamp</>;
  if (a.header_pattern) return <>{inHeader(a.signature_header)}, in the format <Code>{a.header_pattern}</Code></>;
  return <>{inHeader(a.signature_header)}{a.prefix && <>, after <Code>{a.prefix}</Code></>}</>;
}

/** Location of the timestamp that a request was sent. "" when the sender does not say. */
function whereTime(a: WebhookAuthView): ReactNode {
  if (a.timestamp_header) return inHeader(a.timestamp_header);
  if (a.timestamp_path) return <>Body field <Code>{a.timestamp_path}</Code></>;
  return a.header_format === "stripe" || a.header_pattern?.includes("{timestamp}") ? "In the signature header" : "";
}

function signatureFacts(a: WebhookAuthView): FactOf[] {
  const encoding = a.encoding === "base64" ? "Base64" : "hex";
  const signed = a.signed ?? "body";
  const time = whereTime(a);
  const facts: FactOf[] = [
    ["Signature", whereSignature(a)],
    ["Method", `${a.mode === "ed25519" ? "Ed25519" : methodName(a.algorithm)}, ${encoding} encoding`],
    ["Signed content", SIGNED[signed] ?? <Code>{signed}</Code>],
  ];
  if (time) facts.push(["Timestamp", <>{time}. Requests older than {sayMinutes((a.tolerance_seconds || DEFAULT_TOLERANCE) / 60)} are rejected</>]);
  if (a.id_header) facts.push(["ID", inHeader(a.id_header)]);
  return facts;
}

const PROOFS: Partial<Record<WebhookAuthView["mode"], (a: WebhookAuthView) => FactOf[]>> = {
  hmac: signatureFacts,
  ed25519: signatureFacts,
  header_token: (a) => [["Location of the secret", inHeader(a.header)]],
  jwt: (a) => [["Location of the token", <>{inHeader(a.header || "Authorization")}, signed with the secret (JWT, HS256)</>]],
  body_token: (a) => [["Location of the secret", <>Body field <Code>{a.token_path ?? ""}</Code></>]],
  basic: (a) => [["Username", a.username ?? ""], ["Authentication", "Username and password with each request"]],
  path_token: () => [["Location of the secret", "In the URL, after a slash"]],
};

/** How it is known that a request comes from the sender. */
export const proofFacts = (a: WebhookAuthView): FactOf[] => PROOFS[a.mode]?.(a) ?? [];

export const senderName = (a: WebhookAuthView): string => (isSender(a.preset) ? SENDERS[a.preset]!.name : "Other sender");

export function sayTestOfAddress({ handshake = "none" }: WebhookConfig): string {
  return TESTS[handshake]?.answered ?? TESTS.none.answered;
}

const FIRST = 1_048_576;

/** "3,000 requests in a minute, up to 1 MB each" */
export function sayLimits({ rate_limit_per_minute: rate, max_body_bytes: most }: WebhookConfig): string {
  const size = sayQuantity(most || FIRST, SIZE);
  return rate ? `${sayCount(rate)} requests per minute, up to ${size} each` : `Up to ${size} per request`;
}
