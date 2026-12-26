import type { SignatureFit, TriedRequest } from "@/api/admin/hooks/webhookEditor";
import { isSender, SENDERS, type Sender } from "../senders";
import { byHand, inAddress, senderOf, type Draft, type DraftAuth } from "./draft";
import { guessSignature, headerOf, looksLike, type Example } from "./example";
import { sayPath, valueAt } from "./paths";
import { hasSignature, secretName } from "./sender";

// What to say of an example request: whether it would be accepted, and if not,
// what does not fit and what to do about it.

export interface Verdict {
  tone: "ok" | "warn" | "error" | "info";
  title?: string;
  text: string;
  /** A way to put it right with one press: a known sender, settings read off the request, or those the server found. */
  fix?: { label: string; preset?: string; guess?: Partial<DraftAuth>; fit?: SignatureFit };
}

const say = (text: string): Verdict => ({ tone: "info", text });
const WOULD = "It would be refused.";
const lower = (text: string) => text.charAt(0).toLowerCase() + text.slice(1);

const AGED = " Its age is not checked here.";
const hasTime = (a: DraftAuth) => Boolean(a.timestamp_header || a.timestamp_path || a.header_format === "stripe" || a.header_pattern?.includes("{timestamp}"));

/** The headers that a request of this sender has to have. */
function neededHeaders(draft: Draft): string[] {
  const { auth } = draft;
  if (!byHand(draft)) return SENDERS[senderOf(draft)]?.headers ?? [];
  if (hasSignature(draft)) return [auth.signature_header, auth.timestamp_header].flatMap((h) => h || []);
  if (auth.mode === "basic") return ["Authorization"];
  return auth.mode === "header_token" || auth.mode === "jwt" ? [auth.header ?? ""].filter(Boolean) : [];
}

const neededField = (draft: Draft): string => (byHand(draft) ? (draft.auth.mode === "body_token" ? (draft.auth.token_path ?? "") : "") : (SENDERS[senderOf(draft)]?.field ?? ""));

/** Something the request does not have, which says more than that it was refused. */
function whatIsMissing(draft: Draft, example: Example): Verdict | null {
  const header = neededHeaders(draft).find((name) => headerOf(example, name) === undefined);
  if (header) {
    const guess = hasSignature(draft) ? guessSignature(example) : null;
    const title = `This request has no header ${header}.`;
    return guess ? { tone: "warn", title, text: `${WOULD} It has a signature in ${guess.signature_header}.`, fix: { label: "Use the settings of this request", guess: guess as Partial<DraftAuth> } } : { tone: "warn", title, text: WOULD };
  }
  const field = neededField(draft);
  if (field && example.body !== undefined && valueAt(example.body, field) === undefined) return { tone: "warn", title: `This request has no field ${sayPath(field)}.`, text: WOULD };
  return null;
}

/** Before the server can judge it. */
export function beforeJudging(draft: Draft, example: Example): Verdict | null {
  const sender = senderOf(draft);
  const like = byHand(draft) || !sender ? looksLike(example) : undefined;
  if (like) return { tone: "info", title: `This looks like ${SENDERS[like]!.name}.`, text: "Its settings are known to the portal, so you do not have to find them.", fix: { label: `Choose ${SENDERS[like]!.name} as the sender`, preset: like } };
  if (!sender) return say("Choose the sender above, and the portal can tell whether it would accept this request.");
  if (inAddress(draft)) return say("The secret is in the address, so the headers and the body do not show whether it fits.");
  if (example.headers.length === 0 && neededHeaders(draft).length > 0) return say("Without the headers, the portal cannot tell whether it would accept this request.");
  if (hasSignature(draft) && !draft.auth.signature_header) return { tone: "warn", title: "The portal does not recognize a signature here.", text: "Paste all headers. If they are all there, open the settings of the signature and enter the header." };
  return whatIsMissing(draft, example);
}

function wrongSecret(draft: Draft, known?: Sender): Verdict {
  const signature = hasSignature(draft) || Boolean(known && !known.field);
  if (!signature) return { tone: "error", title: "It would be refused: the secret is another one.", text: `Compare it with the one at ${known?.name ?? "the sender"}.` };
  const title = "It would be refused: the signature does not fit.";
  if (known) return { tone: "error", title, text: `The secret is another one, or the text changed when it was copied. Copy the ${lower(known.secret)} from ${known.name} once more.` };
  return { tone: "error", title, text: "The secret is another one, the text changed when it was copied, or the sender signs something else. Look in its instructions, then open the settings of the signature." };
}

function refused(draft: Draft, { fits, events_error: noEvents, reason }: TriedRequest): Verdict {
  const known = isSender(senderOf(draft)) ? SENDERS[senderOf(draft)] : undefined;
  if (noEvents && noEvents === reason) return { tone: "error", title: "The sender is right, but no event could be made of it.", text: `${WOULD} The portal said: ${reason}` };
  if (!fits) return wrongSecret(draft, known);
  if (fits.preset && isSender(fits.preset)) return { tone: "warn", title: `It fits what ${SENDERS[fits.preset]!.name} sends.`, text: "With the settings that are chosen now it would be refused.", fix: { label: `Choose ${SENDERS[fits.preset]!.name} as the sender`, preset: fits.preset } };
  return { tone: "warn", title: "The secret is right, but the signature is made in another way.", text: "The portal found the settings that fit this request.", fix: { label: "Use the settings that fit", fit: fits } };
}

/** What the server found, in words. */
export function judge(draft: Draft, answer: TriedRequest): Verdict {
  if (answer.state === "setup_check") return { tone: "ok", title: "This is how the sender tests the address.", text: "The portal answers it. It makes no event." };
  if (answer.state === "no_secret") return say(`Enter the ${lower(secretName(draft))}, and the portal can tell whether it would accept this request.`);
  if (answer.state === "refused") return refused(draft, answer);
  const known = SENDERS[senderOf(draft)];
  return { tone: "ok", title: "It would be accepted.", text: `The secret fits.${known?.aged || hasTime(draft.auth) ? AGED : ""}` };
}
