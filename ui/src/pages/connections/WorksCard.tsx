import { LogIn, Pencil, Plug } from "lucide-react";

import type { ConnectionKind, ConnectionState, ListedConnection } from "@/api/admin/hooks/connectionList";
import { useOAuthClient } from "@/api/admin/hooks/connectionPage";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Status } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import { sayWhen } from "@/lib/values";
import { lostOf, LOST, type Lost } from "./signIn";
import { pageOf, sayReason, toneOf } from "./words";

// The first card of a connection: whether it works, why not, and the one thing
// to do about it (#3462).

const HOW: Record<ConnectionKind, string> = {
  api: "Sends one request. No data is changed.",
  graphql: "Sends one request. No data is changed.",
  mcp: "Loads the list of tools.",
  trino: "Runs a small query. No data is changed.",
  s3: "Lists the buckets.",
  appdb: "Opens the database and reads its version.",
};

type Says = [title: string, text: string];

const PLAIN: Partial<Record<ConnectionState, Says>> = {
  works: ["Working", ""],
  unknown: ["Status unknown", "No successful call or test in the last 24 hours."],
  refused: ["Key or password rejected", "The service responds but rejects the credentials. Calls fail."],
  not_renewed: ["Sign-in not renewed", "The portal tries again every few minutes. Calls work until the current sign-in expires."],
  no_schema: ["API schema missing", "Calls are rejected until a schema is available."],
  trouble: ["Working, needs attention", "Open Health for details."],
  sign_in_unknown: ["Sign-in status unknown", "The status could not be loaded. Calls may still work."],
};

/** The states whose sentence depends on the connection. */
const OWN: Partial<Record<ConnectionState, (c: ListedConnection) => Says>> = {
  down: (c) => ["Not responding", `Calls fail. ${c.last_answer_at ? `Last response: ${sayWhen(new Date(c.last_answer_at))}.` : "No response has been received yet."}`],
  waiting: ({ waiting_for: secrets = [] }) => (secrets.length > 1 ? [`${secrets.length} values are missing`, "Calls are rejected until the values are entered."] : ["A value is missing", "Calls are rejected until the value is entered."]),
  sign_in: (c) => (c.sign_in?.state === "never" ? ["Not signed in yet", "Calls fail until someone signs in."] : ["The sign-in expired", "Calls fail until someone signs in again."]),
  no_description: (c) => ["Working, but without an API description", `Calls to a known path work. Without an API description, people and assistants cannot find its operations.${c.can_change ? "" : " Add a description and set it in the configuration file."}`],
};

function saysOf(c: ListedConnection, lost: Lost): Says {
  if (lost) return [LOST[lost].title, "Calls fail until the portal is registered and someone signs in."];
  return PLAIN[c.state] ?? OWN[c.state]?.(c) ?? ["", ""];
}

interface Props {
  connection: ListedConnection;
  testing: boolean;
  onTest: () => void;
  signIn: { start: () => void; going: boolean; error?: string };
  go: (path: string) => void;
}

type MendProps = Pick<Props, "connection" | "signIn" | "go">;

/** The button that puts a state right, where there is one. */
const MENDS: Partial<Record<ConnectionState, (props: MendProps) => React.ReactNode>> = {
  not_renewed: ({ connection: c, go }) => <Button type="button" variant="outline" onClick={() => go(pageOf(c, "sign-in"))}>View sign-in</Button>,
  sign_in: ({ connection: c, signIn }) => <Button type="button" busy={signIn.going && "Opening…"} onClick={signIn.start}><LogIn aria-hidden />{c.sign_in?.state === "never" ? "Sign in" : "Sign in again"}</Button>,
  refused: ({ connection: c, go }) => c.can_change && <Button type="button" onClick={() => go(`${pageOf(c, "edit")}#sign-in`)}><Pencil aria-hidden />Edit key or password</Button>,
  no_schema: ({ connection: c, go }) => <Button type="button" onClick={() => go(pageOf(c, "schema"))}>Open Schema</Button>,
  trouble: ({ connection: c, go }) => <Button type="button" onClick={() => go(pageOf(c, "health"))}>Open Health</Button>,
  no_description: ({ connection: c, go }) => (
    <>
      {c.can_change && <Button type="button" onClick={() => go(`${pageOf(c, "edit")}#description`)}>Choose API description</Button>}
      <Button type="button" variant="outline" onClick={() => go("/admin/api-catalogs")}>Add API description</Button>
    </>
  ),
};

function Mend({ lost, ...props }: MendProps & { lost: Lost }) {
  if (lost) return <Button type="button" onClick={() => props.go(pageOf(props.connection, "sign-in"))}>View sign-in</Button>;
  return MENDS[props.connection.state]?.(props);
}

function Missing({ secrets, go }: { secrets: string[]; go: Props["go"] }) {
  return (
    <ul>
      {secrets.map((name) => (
        <li key={name} className="flex items-center gap-3 border-b py-2 last:border-b-0">
          <span className="min-w-0 flex-1 wrap-anywhere">{name}<span className="block text-xs text-muted-foreground">Secret without a value</span></span>
          <Button type="button" variant={secrets.length === 1 ? "default" : "outline"} aria-label={`Enter value of ${name}`} onClick={() => go(`/admin/secrets/${encodeURIComponent(name)}`)}>Enter value</Button>
        </li>
      ))}
    </ul>
  );
}

const said = "text-code max-h-40 overflow-auto rounded-md bg-muted p-2.5 font-mono whitespace-pre-wrap wrap-anywhere";

/** What the other system said when it did not work. */
function Refusal({ connection: c }: Pick<Props, "connection">) {
  const tested = c.last_test?.ok === false ? c.last_test.error : "";
  return <pre tabIndex={0} aria-label="Error message" className={said}>{tested || sayReason(c.problems.find((p) => p.state === c.state)?.reason)}</pre>;
}

function LastAnswer({ connection: c }: Pick<Props, "connection">) {
  return (
    <>
      {c.last_answer_at && <p>Last response: <When at={c.last_answer_at} />.</p>}
      {c.last_test?.ok && <p className="text-muted-foreground">{c.last_test.detail}</p>}
    </>
  );
}

/** What is known of how it stands, under its title. */
function Heard({ connection, text, go }: Pick<Props, "connection" | "go"> & { text: string }) {
  const { state } = connection;
  return (
    <>
      {text && <p>{text}</p>}
      {(state === "down" || state === "refused") && <Refusal connection={connection} />}
      {state === "works" && <LastAnswer connection={connection} />}
      {state === "waiting" && <Missing secrets={connection.waiting_for ?? []} go={go} />}
    </>
  );
}

function EndsSoon({ connection: c, go }: Pick<Props, "connection" | "go">) {
  const at = c.sign_in?.ends_at;
  if (!c.sign_in?.ends_soon || !at || c.state === "sign_in") return null;
  return <Note tone="warn" title={<>You need to sign in again. The sign-in expires <When at={at} />.</>}>After that, calls fail. <Button type="button" variant="link" className="px-1" onClick={() => go(pageOf(c, "sign-in"))}>View sign-in</Button></Note>;
}

const UNTESTED: Partial<Record<ConnectionState, string>> = { waiting: "Enter the missing value to test the connection.", sign_in: "Sign in to test the connection." };

/** Whether the service still knows the portal, asked only where that may be why nobody is signed in. */
function useLost(c: ListedConnection): Lost {
  const signedOut = c.state === "sign_in";
  const client = useOAuthClient(c, signedOut && c.kind === "mcp");
  return signedOut ? lostOf(client.data?.registration, c.sign_in?.state === "never") : "";
}

/** Whether it works, why not, and what to do. */
export function WorksCard({ connection: c, testing, onTest, signIn, go }: Props) {
  const lost = useLost(c);
  const [title, text] = saysOf(c, lost);
  const untested = UNTESTED[c.state];
  const shown = testing ? { word: "Testing…", tone: "wait" as const } : { word: title, tone: toneOf(c) };
  return (
    <SectionCard title={<Status {...shown} />}>
      <div className="grid gap-2.5" aria-live="polite">
        {!testing && <Heard connection={c} text={text} go={go} />}
        <EndsSoon connection={c} go={go} />
        {signIn.error && <Note tone="error" title="The sign-in page could not be opened.">{signIn.error}</Note>}
        <div className="flex flex-wrap gap-2">
          <Mend connection={c} lost={lost} signIn={signIn} go={go} />
          {!untested && <Button type="button" variant={c.state === "unknown" ? "default" : "outline"} busy={testing && "Testing…"} onClick={onTest}><Plug aria-hidden />Test</Button>}
        </div>
        <p className="text-xs text-muted-foreground">{untested ?? HOW[c.kind]}</p>
      </div>
    </SectionCard>
  );
}
