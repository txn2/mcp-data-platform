import { useId, useRef, useState } from "react";

import { useTrySignIn, type AnswerPlace } from "@/api/admin/hooks/connectionEditor";
import { Button } from "@/components/ui/button";
import { FormFold } from "@/components/ui/form-fold";
import { Rows } from "@/components/ui/rows";
import { Note, NotLoaded } from "@/components/ui/say";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import type { Row, RowColumn } from "@/lib/rows";
import { filled, textOf as cellOf } from "@/lib/rows";
import { plural } from "@/lib/values";
import { asText, textOf } from "../config";
import { HIDDEN } from "../../settingNames";
import { useEditor } from "../context";
import { Group, LengthOf, ListOf, Pair, TextOf } from "../fields";
import { SecretOf } from "../SecretOf";
import { FORMS, headersOf, likelyPlaces, linesOf, statusesOf, withMark, wrongBody, wrongHeaderLines, wrongPlace, wrongSignIn, wrongStatuses, wrongTokenHeader } from "./session";

const METHODS = [["", "POST"], ["PUT", "PUT"], ["PATCH", "PATCH"], ["GET", "GET"], ["DELETE", "DELETE"]] as const;

function Body() {
  const { config, set } = useEditor();
  const box = useRef<HTMLDivElement>(null);
  const [form, body] = [textOf(config, "session_login_content_type"), textOf(config, "session_login_body")];
  const put = () => {
    const area = box.current?.querySelector("textarea");
    set({ session_login_body: withMark(body, area?.selectionStart ?? body.length, form) });
    area?.focus();
  };
  return (
    <div ref={box} className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1">
      <TextAreaField
        label="Request body" required missing="Enter the sign-in request, with {{secret}} in place of the secret." max={20_000} rows={4} code
        help="{{secret}} is replaced by the secret below at each sign-in." value={body} onChange={(v) => set({ session_login_body: v })} check={(v) => wrongBody(v, form)}
      />
      {!body.includes("{{secret}}") && <Button type="button" variant="link" className="justify-self-start px-0" onClick={put}>Insert {"{{secret}}"}</Button>}
    </div>
  );
}

const sayPlace = (p: AnswerPlace) => (p.length ? `text with ${plural(p.length, "character")}` : "");

/** Signs in once, and lets a person choose the token among the values of the answer. No value is shown. */
function TrySignIn() {
  const { kind, name, config, set } = useEditor();
  const attempt = useTrySignIn();
  const title = useId();
  const [asked, setAsked] = useState("");
  const now = asText(Object.entries(config).filter(([k]) => !/^session_(token|capture|expired|ttl|logout)/.test(k)));
  const run = () => { setAsked(now); attempt.mutate({ kind, name: name || "new", config }); };
  const answer = asked === now ? attempt.data : undefined;
  const source = textOf(config, "session_token_source");
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2">
      <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1">
        <Button type="button" variant="outline" busy={attempt.isPending && "Signing in…"} onClick={run}>Test sign-in</Button>
        <span className="text-xs text-muted-foreground">Signs in once and shows the response here.</span>
      </div>
      <div role="status" className="grid grid-cols-[minmax(0,1fr)] gap-2 empty:hidden">
        {attempt.error && <NotLoaded small what="The sign-in" still={attempt.error.message} onRetry={run} />}
        {answer && answer.state !== "works" && <SignInFailed state={answer.state} said={answer.error || answer.detail} />}
      </div>
      {answer?.state === "works" && (
        <div role="group" aria-labelledby={title}>
          <p id={title} className="font-semibold">Choose the token</p>
          <ul className="mt-1 grid max-h-80 gap-0.5 overflow-auto rounded-md border bg-card p-1">
            {likelyPlaces(answer.places ?? []).map((p) => (
              <li key={p.source}>
                <Button type="button" variant="link" wrap aria-pressed={source === p.source} className="w-full justify-start px-2 aria-pressed:bg-selected" onClick={() => set({ session_token_source: p.source })}>
                  <span><code className="font-mono text-code">{p.source}</code> <span className="text-xs text-muted-foreground">{sayPlace(p)}</span></span>
                </Button>
              </li>
            ))}
          </ul>
          <p className="mt-1 text-xs text-muted-foreground">The values are hidden.</p>
        </div>
      )}
    </div>
  );
}

const FAILED: Record<string, string> = {
  refused: "The sign-in was rejected.",
  down: "The server did not respond.",
  enter_again: "The sign-in was not tested.",
  waiting: "The sign-in was not tested.",
};

function SignInFailed({ state, said }: { state: string; said?: string }) {
  return <Note tone="error" title={FAILED[state] ?? "The sign-in was not tested."}>{state === "down" && "Check the address and whether the platform can reach it. "}{said}</Note>;
}

const KEPT: RowColumn[] = [
  { id: "source", label: "Location in the response", placeholder: "body:credentials.site.id", required: true, code: true, check: wrongPlace },
  { id: "name", label: "Name", placeholder: "site_id", required: true, code: true, check: (v) => (/^[a-z0-9_]+$/.test(v) ? "" : "Use only lowercase letters, numbers and underscores.") },
];

/** More values of the same answer, each with a name an operation can use. */
function KeptValues() {
  const { config, set } = useEditor();
  const [rows, setRows] = useState<Row[]>(() => Object.entries((config.session_capture ?? {}) as Record<string, string>).map(([name, source], i) => ({ id: `kept-${i}`, cells: { name, source } })));
  const change = (next: Row[]) => {
    setRows(next);
    const kept = filled(KEPT, next).map((r) => [cellOf(r, "name"), cellOf(r, "source")]);
    set({ session_capture: kept.length ? Object.fromEntries(kept) as Record<string, string> : undefined });
  };
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1">
      <span className="font-semibold">Additional values to save</span>
      <p className="text-xs text-muted-foreground">Taken from the same response. Give each value a name. Operations can then use {"{session.site_id}"} in their URL.</p>
      <Rows label="Additional values to save" one="value" columns={KEPT} rows={rows} onChange={change} max={20} />
    </div>
  );
}

function Lines() {
  const { config, set, again } = useEditor();
  const [text, setText] = useState(() => linesOf(config.session_login_headers));
  // A stored value stands as its mark, and has to be typed again when it would go somewhere else.
  const asked = Object.entries(headersOf(text) ?? {}).filter(([name, value]) => value === HIDDEN && again(`session_login_headers.${name}`)).map(([name]) => name);
  return (
    <>
      {asked[0] && <Note tone="warn">{again(`session_login_headers.${asked[0]}`)}</Note>}
      <TextAreaField
        label="Sign-in headers" rows={2} max={4000} code help="Required only if the other system asks for them. One per line, such as Accept: application/json." value={text}
        onChange={(v) => { setText(v); set({ session_login_headers: headersOf(v) }); }} check={(v) => wrongHeaderLines(v) || (asked.length ? `Enter the value again: ${asked.join(", ")}.` : "")}
      />
    </>
  );
}

function Statuses() {
  const { config, set } = useEditor();
  const [text, setText] = useState(() => (Array.isArray(config.session_expired_statuses) ? config.session_expired_statuses.join(", ") : textOf(config, "session_expired_statuses")));
  return (
    <TextField
      label="Status codes for an expired session" max={60} help="Separate codes with commas. Default: 401." value={text}
      onChange={(v) => { setText(v); const all = statusesOf(v); set({ session_expired_statuses: all.length ? all : undefined }); }} check={wrongStatuses}
    />
  );
}

/** An address that gives a token for some time, in three steps: sign in, find the token, send it. */
export function SessionFields() {
  const { config } = useEditor();
  return (
    <>
      <Group title="1. Sign in">
        <TextOf k="session_login_url" label="Sign-in URL" required max={300} help="A full URL, or a path that is added to the URL above, such as /auth/signin." check={wrongSignIn} />
        <Pair>
          <ListOf k="session_login_method" label="Method" options={METHODS} />
          <ListOf k="session_login_content_type" label="Sign-in content type" options={FORMS} />
        </Pair>
        <Body />
        <SecretOf k="session_login_secret" label="Secret" required />
        <Lines />
      </Group>
      <Group title="2. Get the token">
        <TrySignIn />
        <TextOf k="session_token_source" label="Token location" required missing="Test the sign-in and choose the token, or enter its location." max={300} code help="body: and the path in the response, or header: and the header name." check={wrongPlace} />
      </Group>
      <Group title="3. Send the token">
        <Pair>
          <TextOf k="session_token_header" label="Header" max={100} help="Default: “Authorization: Bearer” and the token." check={wrongTokenHeader} />
          <TextOf k="session_token_prefix" label="Token prefix" max={50} />
        </Pair>
        <KeptValues />
        <FormFold label="More settings">
          <LengthOf k="session_ttl" label="Session lifetime" units={["m", "h", "d"]} min={60} max={86_400 * 30} example="2 hours" help="Leave empty to sign in again when the other system rejects the token." />
          <Statuses />
          <TextOf k="session_expired_marker" label="Response text for an expired session" max={200} help="For systems that respond with status 200 even though the session has expired." />
          <TextOf k="session_logout_url" label="Sign-out URL" max={300} help="Called when the connection is deleted or changed, to end old sessions." check={wrongSignIn} />
          {textOf(config, "session_logout_url") && <ListOf k="session_logout_method" label="Sign-out method" options={METHODS} />}
        </FormFold>
      </Group>
    </>
  );
}
