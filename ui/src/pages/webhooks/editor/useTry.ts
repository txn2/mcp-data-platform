import { useQuery } from "@tanstack/react-query";

import { tryRequest, type ExampleInput, type TriedRequest } from "@/api/admin/hooks/webhookEditor";
import { useDebounced } from "@/lib/useDebounced";
import { SIGNED } from "../senders";
import { wrongHeader, wrongPattern, wrongSecret, wrongSigned } from "./checks";
import { useSourceEditor } from "./context";
import { authOf, byHand, configOf, inAddress, senderOf, signs, type Draft } from "./draft";

/** Any way without a secret: the events of a request do not depend on its sender. */
const NO_SENDER = { mode: "header_token" as const, header: "X-Token" };

const NEEDS: Partial<Record<string, (d: Draft) => unknown>> = { header_token: (d) => d.auth.header, jwt: (d) => d.auth.header, basic: (d) => d.auth.username, body_token: (d) => d.auth.token_path };

/** Whether enough is chosen about the sender to say if it would be accepted. */
export function knowsSender(draft: Draft): boolean {
  if (!byHand(draft)) return senderOf(draft) !== "";
  if (signs(draft.auth.mode)) return Boolean(draft.auth.signature_header);
  return draft.auth.mode === "path_token" || Boolean(NEEDS[draft.auth.mode]?.(draft));
}

const isWrong = (value: string | null | undefined, check: (text: string) => string) => typeof value === "string" && check(value) !== "";
const missing = (text: string) => (text ? "" : "Missing");

/** Something that is chosen and still empty or wrong. The server could not read the settings. */
function isBroken({ auth: a, secret }: Draft): boolean {
  return [a.signature_header, a.timestamp_header, a.id_header, a.header].some((h) => isWrong(h, wrongHeader))
    || [a.timestamp_path, a.token_path].some((p) => isWrong(p, missing))
    || isWrong(a.header_pattern, wrongPattern)
    || isWrong(a.signed, (text) => (text in SIGNED ? "" : wrongSigned(text)))
    || isWrong(secret || null, (text) => wrongSecret(text, { mode: a.mode, sender: a.preset ?? "", base64: a.secret_encoding === "base64" }));
}

/** What is sent to the server. A request whose sender cannot be judged is still asked for its events. */
function inputFor(request: string, draft: Draft, judged: boolean, saved?: string): ExampleInput {
  const { split, event_id_path, event_type_path, key_path, handshake, challenge_field, max_body_bytes } = configOf(draft);
  const events = { split, event_id_path, event_type_path, key_path, max_body_bytes };
  if (!judged) return { request, auth: NO_SENDER, config: events };
  const secret = draft.secret === null ? { source: saved } : {};
  return { ...secret, request, auth: { ...authOf(draft), ...(draft.secret ? { secret: draft.secret } : {}) }, config: { ...events, handshake, challenge_field } };
}

export interface Tried {
  /** Missing until there is an answer for what is on the page now. */
  answer?: TriedRequest;
  /** Whether the answer is about the sender too, and not only about the events. */
  judged: boolean;
  running: boolean;
  error: Error | null;
  onRetry: () => void;
}

/** Asks the server about an example whenever it or the settings have changed and the typing has paused. */
export function useTry(request: string): Tried {
  const { draft, saved } = useSourceEditor();
  // The address is not in the example, so a secret in it cannot be judged.
  const judged = knowsSender(draft) && !inAddress(draft) && !isBroken(draft);
  const now = JSON.stringify(inputFor(request, draft, judged, saved?.name));
  const settled = useDebounced(now, 500);
  const { data, error, isFetching, refetch } = useQuery({
    queryKey: ["webhook-try", settled],
    queryFn: ({ signal }) => tryRequest(JSON.parse(settled) as ExampleInput, signal),
    enabled: request.trim() !== "" && settled === now,
    // It holds a secret.
    gcTime: 0,
    staleTime: Infinity,
    retry: false,
  });
  const onRetry = () => void refetch();
  // An answer holds only for what is on the page now.
  return settled === now ? { answer: data, judged, running: isFetching, error, onRetry } : { judged, running: true, error: null, onRetry };
}
