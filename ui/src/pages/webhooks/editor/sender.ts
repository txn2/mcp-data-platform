import type { WebhookAuthMode } from "@/api/admin/types";
import { isSender, SENDERS } from "../senders";
import { byHand, inAddress, senderOf, signs, type Draft } from "./draft";

// Choosing who sends the events, and what that changes in the settings.

const GRAPH = "microsoft_graph";
/** Microsoft Graph sends its events as a list in this field. */
const GRAPH_LIST = "$.value";

/** What the sender's own page calls the secret. */
export function secretName(draft: Draft): string {
  const sender = senderOf(draft);
  if (isSender(sender)) return SENDERS[sender]!.secret;
  return { basic: "Password", ed25519: "Public key" }[draft.auth.mode as string] ?? "Secret";
}

/** Whether the person who sets this up makes the secret, and not the sender. */
export function makesSecret(draft: Draft): boolean {
  const sender = senderOf(draft);
  return isSender(sender) ? SENDERS[sender]!.madeBy === "you" : draft.auth.mode !== "ed25519";
}

/** The list that comes with the choice of Microsoft Graph, and leaves with it. */
function splitFor(draft: Draft, sender: string): string | null | undefined {
  const { split } = draft.config;
  if (sender === GRAPH) return split ?? GRAPH_LIST;
  return senderOf(draft) === GRAPH && split === GRAPH_LIST ? undefined : split;
}

/** Another sender has another secret, so the stored one is asked for again. */
export function chooseSender(start: Draft, draft: Draft, sender: string): Draft {
  if (sender === senderOf(draft)) return draft;
  const back = sender !== "" && sender === senderOf(start);
  const auth = back ? start.auth : { mode: "hmac" as const, ...(isSender(sender) ? { preset: sender } : {}) };
  const config = { ...draft.config, split: splitFor(draft, sender), handshake: back ? start.config.handshake : undefined, challenge_field: back ? start.config.challenge_field : undefined };
  return { ...draft, auth: sender ? auth : { mode: "" }, config, secret: back ? start.secret : (draft.secret ?? "") };
}

const TOKEN_HEADER = "Authorization";

/** Another way to prove itself. A public key and a secret are not the same thing. */
export function chooseMode(start: Draft, draft: Draft, mode: WebhookAuthMode): Draft {
  if (mode === start.auth.mode && !start.auth.preset) return { ...draft, auth: start.auth, secret: draft.secret || start.secret };
  const { header } = draft.auth;
  const auth = { ...draft.auth, mode, header: mode === "jwt" ? header || TOKEN_HEADER : header === TOKEN_HEADER ? undefined : header };
  const other = (mode === "ed25519") !== (start.auth.mode === "ed25519");
  return { ...draft, auth, secret: draft.secret === null && other ? "" : draft.secret };
}

/** Headers, a time and what is signed are settings of these ways only. */
export const hasSignature = (draft: Draft): boolean => byHand(draft) && signs(draft.auth.mode);

const LETTERS = "abcdefghijkmnpqrstuvwxyz23456789";
const LENGTH = 24;

export const makeSecret = (): string => [...crypto.getRandomValues(new Uint8Array(LENGTH))].map((n) => LETTERS[n % LETTERS.length]).join("");

/** Where the sender posts to. A secret that is part of the address comes with it. */
export const addressWith = (address: string, draft: Draft): string => (inAddress(draft) && draft.secret ? `${address}/${encodeURIComponent(draft.secret)}` : address);
