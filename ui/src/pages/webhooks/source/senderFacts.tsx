import type { ReactNode } from "react";

import type { WebhookAuthView, WebhookConfig } from "@/api/admin/types";
import { SIZE, sayQuantity } from "@/lib/quantity";
import { sayCount } from "@/lib/values";
import { isSender, methodName, SENDERS, SIGNED, TESTS } from "../senders";
import { sayMinutes } from "../words";

// What a sender has to match, for each of the ways it can prove itself (#3494).

export type FactOf = [label: string, says: ReactNode];

const Code = ({ children }: { children: string }) => <code className="text-code wrap-anywhere">{children}</code>;
const inHeader = (header?: string) => <>In the header <Code>{header ?? ""}</Code></>;

const DEFAULT_TOLERANCE = 300;

function whereSignature(a: WebhookAuthView): ReactNode {
  if (a.header_format === "stripe") return <>{inHeader(a.signature_header)}, after the time</>;
  if (a.header_pattern) return <>{inHeader(a.signature_header)}, written as <Code>{a.header_pattern}</Code></>;
  return <>{inHeader(a.signature_header)}{a.prefix && <>, after <Code>{a.prefix}</Code></>}</>;
}

/** Where the time is that a request was sent. "" when the sender does not say. */
function whereTime(a: WebhookAuthView): ReactNode {
  if (a.timestamp_header) return inHeader(a.timestamp_header);
  if (a.timestamp_path) return <>In the field <Code>{a.timestamp_path}</Code> of the body</>;
  return a.header_format === "stripe" || a.header_pattern?.includes("{timestamp}") ? "In the header with the signature" : "";
}

function signatureFacts(a: WebhookAuthView): FactOf[] {
  const encoding = a.encoding === "base64" ? "Base64" : "hex";
  const signed = a.signed ?? "body";
  const time = whereTime(a);
  const facts: FactOf[] = [
    ["Signature", whereSignature(a)],
    ["Method", `${a.mode === "ed25519" ? "Ed25519" : methodName(a.algorithm)}, written in ${encoding}`],
    ["What is signed", SIGNED[signed] ?? <Code>{signed}</Code>],
  ];
  if (time) facts.push(["Time", <>{time}. Requests older than {sayMinutes((a.tolerance_seconds || DEFAULT_TOLERANCE) / 60)} are refused</>]);
  if (a.id_header) facts.push(["ID", inHeader(a.id_header)]);
  return facts;
}

const PROOFS: Partial<Record<WebhookAuthView["mode"], (a: WebhookAuthView) => FactOf[]>> = {
  hmac: signatureFacts,
  ed25519: signatureFacts,
  header_token: (a) => [["Where the secret is", inHeader(a.header)]],
  jwt: (a) => [["Where the token is", <>{inHeader(a.header || "Authorization")}. It is signed with the secret (JWT, HS256)</>]],
  body_token: (a) => [["Where the secret is", <>In the field <Code>{a.token_path ?? ""}</Code> of the body</>]],
  basic: (a) => [["User", a.username ?? ""], ["How it proves itself", "The user and a password come with each request"]],
  path_token: () => [["Where the secret is", "In the address, after a slash"]],
};

/** How it is known that a request comes from the sender. */
export const proofFacts = (a: WebhookAuthView): FactOf[] => PROOFS[a.mode]?.(a) ?? [];

export const senderName = (a: WebhookAuthView): string => (isSender(a.preset) ? SENDERS[a.preset]!.name : "Not one of the known senders");

export function sayTestOfAddress({ handshake = "none" }: WebhookConfig): string {
  return TESTS[handshake]?.answered ?? TESTS.none.answered;
}

const FIRST = 1_048_576;

/** "3,000 requests in a minute, up to 1 MB each" */
export function sayLimits({ rate_limit_per_minute: rate, max_body_bytes: most }: WebhookConfig): string {
  const size = sayQuantity(most || FIRST, SIZE);
  return rate ? `${sayCount(rate)} requests in a minute, up to ${size} each` : `Up to ${size} for each request`;
}
