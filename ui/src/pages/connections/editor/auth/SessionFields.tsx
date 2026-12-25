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
        label="Text that is sent" required missing="Write the text that signs in, with {{secret}} in the place of the secret." max={20_000} rows={4} code
        help="{{secret}} is replaced by the secret below at each sign-in." value={body} onChange={(v) => set({ session_login_body: v })} check={(v) => wrongBody(v, form)}
      />
      {!body.includes("{{secret}}") && <Button type="button" variant="link" className="justify-self-start px-0" onClick={put}>Put in {"{{secret}}"}</Button>}
    </div>
  );
}

const sayPlace = (p: AnswerPlace) => (p.length ? `a text of ${plural(p.length, "character")}` : "");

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
        <Button type="button" variant="outline" busy={attempt.isPending && "Signing in…"} onClick={run}>Try the sign-in</Button>
        <span className="text-xs text-muted-foreground">It signs in once and shows the answer here.</span>
      </div>
      <div role="status" className="grid grid-cols-[minmax(0,1fr)] gap-2 empty:hidden">
        {attempt.error && <NotLoaded small what="The sign-in" still={attempt.error.message} onRetry={run} />}
        {answer && answer.state !== "works" && <SignInFailed state={answer.state} said={answer.error || answer.detail} />}
      </div>
      {answer?.state === "works" && (
        <div role="group" aria-labelledby={title}>
          <p id={title} className="font-semibold">Which one is the token?</p>
          <ul className="mt-1 grid max-h-80 gap-0.5 overflow-auto rounded-md border bg-card p-1">
            {likelyPlaces(answer.places ?? []).map((p) => (
              <li key={p.source}>
                <Button type="button" variant="link" wrap aria-pressed={source === p.source} className="w-full justify-start px-2 aria-pressed:bg-selected" onClick={() => set({ session_token_source: p.source })}>
                  <span><code className="font-mono text-code">{p.source}</code> <span className="text-xs text-muted-foreground">{sayPlace(p)}</span></span>
                </Button>
              </li>
            ))}
          </ul>
          <p className="mt-1 text-xs text-muted-foreground">The values themselves are not shown.</p>
        </div>
      )}
    </div>
  );
}

const FAILED: Record<string, string> = {
  refused: "The sign-in was refused.",
  down: "It does not answer.",
  enter_again: "It was not tried.",
  waiting: "It was not tried.",
};

function SignInFailed({ state, said }: { state: string; said?: string }) {
  return <Note tone="error" title={FAILED[state] ?? "It was not tried."}>{state === "down" && "Check the address, and whether this platform may reach it. "}{said}</Note>;
}

const KEPT: RowColumn[] = [
  { id: "source", label: "Place in the answer", placeholder: "body:credentials.site.id", required: true, code: true, check: wrongPlace },
  { id: "name", label: "Name", placeholder: "site_id", required: true, code: true, check: (v) => (/^[a-z0-9_]+$/.test(v) ? "" : "Small letters, numbers and underscores.") },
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
      <span className="font-semibold">Other values to keep</span>
      <p className="text-xs text-muted-foreground">Taken from the same answer. Give each a name. An operation can then have {"{session.site_id}"} in its address.</p>
      <Rows label="Other values to keep" one="value" columns={KEPT} rows={rows} onChange={change} max={20} />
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
        label="Headers of the sign-in" rows={2} max={4000} code help="Only if the other system asks for them. One in each line, such as Accept: application/json." value={text}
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
      label="Numbers that mean “sign in again”" max={60} help="Status numbers, separated by commas. If empty, 401." value={text}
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
        <TextOf k="session_login_url" label="Sign-in address" required max={300} help="A whole address, or the end of the address above, such as /auth/signin." check={wrongSignIn} />
        <Pair>
          <ListOf k="session_login_method" label="Method" options={METHODS} />
          <ListOf k="session_login_content_type" label="Form of the text" options={FORMS} />
        </Pair>
        <Body />
        <SecretOf k="session_login_secret" label="Secret" required />
        <Lines />
      </Group>
      <Group title="2. Find the token in the answer">
        <TrySignIn />
        <TextOf k="session_token_source" label="Place of the token" required missing="Try the sign-in and choose the token, or type its place." max={300} code help="body: and the path in the answer, or header: and the name of a header." check={wrongPlace} />
      </Group>
      <Group title="3. Send it with each call">
        <Pair>
          <TextOf k="session_token_header" label="Header" max={100} help="If empty, “Authorization: Bearer” and the token." check={wrongTokenHeader} />
          <TextOf k="session_token_prefix" label="Text before the token" max={50} />
        </Pair>
        <KeptValues />
        <FormFold label="More settings">
          <LengthOf k="session_ttl" label="Sign in again after" units={["m", "h", "d"]} min={60} max={86_400 * 30} example="2 hours" help="If empty, when the other system refuses the token." />
          <Statuses />
          <TextOf k="session_expired_marker" label="Text that means “sign in again”" max={200} help="For systems that answer 200 although the session has ended." />
          <TextOf k="session_logout_url" label="Sign-out address" max={300} help="Called when the connection is removed or changed, so that old sessions do not stay open." check={wrongSignIn} />
          {textOf(config, "session_logout_url") && <ListOf k="session_logout_method" label="Method of the sign-out" options={METHODS} />}
        </FormFold>
      </Group>
    </>
  );
}
