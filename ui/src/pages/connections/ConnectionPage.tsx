import { useEffect, useState, type ReactNode } from "react";

import { useConnection, useTestConnection, type ConnectionKind, type ListedConnection, type OneConnection } from "@/api/admin/hooks/connectionList";
import { DetailPage, type DetailTab } from "@/components/ui/detail";
import { usePlaceName } from "@/lib/goBack";
import { toast } from "@/lib/toast";
import { AboutConnection, ConnectionActions, SetElsewhere } from "./ConnectionAbout";
import { DatabaseTab, type DatabasePart } from "./DatabaseTab";
import { DeleteConnection } from "./DeleteConnection";
import { EnrichmentTab } from "./enrichment/EnrichmentTab";
import { useRuleNeeds } from "./enrichment/useRuleNeeds";
import { HandlersTab } from "./handlers/HandlersTab";
import { OperationsTab } from "./OperationsTab";
import { useWithHealth } from "./health";
import { Beside } from "./parts";
import { sayTest } from "./sayTest";
import { SchemaTab } from "./schema/SchemaTab";
import { SettingsTab } from "./SettingsTab";
import { useSignIn } from "./signIn";
import { SignInTab } from "./SignInTab";
import { TestCallTab } from "./testcall/TestCallTab";
import { ToolsTab } from "./ToolsTab";
import { UsedBy } from "./UsedBy";
import { WorksCard } from "./WorksCard";
import { alsoOf, kindLabel, PAGE, pageOf, toneOf, wordOf } from "./words";

interface Props {
  kind: string;
  name: string;
  /** The part of the page: "sign-in", "settings". The overview has none. */
  part?: string;
  currentPath: string;
  onNavigate: (path: string, opts?: { replace?: boolean }) => void;
}

const OVERVIEW = "overview";

/** The parts of the page for each kind, between the sign-in and the handlers. */
const OWN: Record<ConnectionKind, [string, string][]> = {
  api: [["operations", "Operations"]],
  mcp: [["tools", "Tools"], ["enrichment", "Enrichment"]],
  graphql: [["schema", "Schema"]],
  appdb: [["health", "Health"], ["migrations", "Migrations"], ["maintenance", "Maintenance"], ["console", "Console"]],
  trino: [],
  s3: [],
};

const partsOf = (c: ListedConnection): [string, string][] => [
  [OVERVIEW, "Overview"],
  ...(c.sign_in ? [["sign-in", "Sign-in"] as [string, string]] : []),
  ...OWN[c.kind],
  ["handlers", "Handlers"],
  ["settings", "Settings"],
];

function useTesting(connection?: ListedConnection) {
  const test = useTestConnection();
  return {
    testing: test.isPending,
    run: () => connection && test.mutate(connection, {
      onSuccess: (answer) => toast({ text: sayTest(connection.name, answer) }),
      onError: (e) => toast({ text: `The connection could not be tested: ${e.message}` }),
    }),
  };
}

/** Coming back from the page of a service: says once that it worked, or starts again after one that did not. */
function useComingBack({ kind, name, currentPath, onNavigate }: Props, again: (code: string) => void) {
  const [path = "", search = ""] = currentPath.split(/\?|#/);
  const query = new URLSearchParams(search);
  const [done, code] = [query.get("signed_in"), query.get("sign_in_again")];
  useEffect(() => {
    if (!done && !code) return;
    const rest = new URLSearchParams(search);
    rest.delete("signed_in");
    rest.delete("sign_in_again");
    onNavigate(`${path}${rest.size ? `?${rest}` : ""}`, { replace: true });
    if (done) toast({ text: `Signed in to “${name}”.` });
    else if (code) again(code);
  }, [done, code, path, search, name, kind, onNavigate, again]);
}

/** What each part of the page shows. */
function contentOf(c: OneConnection, { testing, run }: ReturnType<typeof useTesting>, signIn: ReturnType<typeof useSignIn>, { part, currentPath, onNavigate: go }: Pick<Props, "part" | "currentPath" | "onNavigate">): Record<string, ReactNode> {
  return {
    [OVERVIEW]: <Beside side={<AboutConnection connection={c} go={go} />}><WorksCard connection={c} testing={testing} onTest={run} signIn={signIn} go={go} /><UsedBy connection={c} go={go} /></Beside>,
    "sign-in": <SignInTab connection={c} signIn={signIn} />,
    operations: <OperationsTab connection={c} go={go} />,
    schema: <SchemaTab connection={c} currentPath={currentPath} go={go} />,
    enrichment: <EnrichmentTab connection={c} currentPath={currentPath} go={go} />,
    tools: <ToolsTab connection={c} go={go} />,
    handlers: part === "test" ? <TestCallTab connection={c} go={go} /> : <HandlersTab connection={c} go={go} />,
    settings: <SettingsTab connection={c} go={go} />,
    ...Object.fromEntries(OWN.appdb.map(([id]) => [id, <DatabaseTab key={id} connection={c} part={id as DatabasePart} currentPath={currentPath} go={go} />])),
  };
}

const frameOf = ({ name, onNavigate }: Props) => ({ crumbs: [{ label: "Connections", onOpen: () => onNavigate(PAGE) }], name, word: "connection" });
const TESTING = { word: "Testing…", tone: "wait" } as const;

/** One connection: whether it works, what depends on it, and its parts (#3462). */
export function ConnectionPage(props: Props) {
  const { kind, name, onNavigate } = props;
  const { data, error, refetch } = useConnection(kind, name);
  const [deleted, setDeleted] = useState(false);
  usePlaceName(name);
  if (deleted || (!data && isMissing(error))) return <DetailPage {...frameOf(props)} gone={{ kind: "deleted", by: deleted ? "Its settings and secrets were deleted." : "It was deleted, or the link is incorrect." }} />;
  if (!data) return <DetailPage {...frameOf(props)} load={error ? "failed" : "loading"} onAgain={() => void refetch()} />;
  return <Whole {...props} connection={data} onDeleted={() => { setDeleted(true); onNavigate(pageOf(data), { replace: true }); }} />;
}

function Whole({ connection, onDeleted, ...props }: Props & { connection: OneConnection; onDeleted: () => void }) {
  const { part, onNavigate } = props;
  const c = useWithHealth(connection, part);
  const tests = useTesting(c);
  const [deleting, setDeleting] = useState(false);
  const signIn = useSignIn(c);
  useComingBack(props, signIn.again);
  const needs = useRuleNeeds(c, part, onNavigate);
  const content = contentOf(c, tests, signIn, props);
  const tabs: DetailTab[] = partsOf(c).map(([id, label]) => ({ id, label, content: content[id] }));
  return (
    <>
      <DetailPage
        {...frameOf(props)}
        status={tests.testing ? TESTING : { word: wordOf(c), tone: toneOf(c), why: alsoOf(c) && `also ${alsoOf(c)}` }}
        line={<span>{kindLabel(c.kind)}</span>}
        actions={<ConnectionActions connection={c} testing={tests.testing} onTest={tests.run} onDelete={() => setDeleting(true)} go={onNavigate} />}
        needs={needs}
        notice={<SetElsewhere connection={c} />}
        tabs={tabs}
        tab={tabOf(tabs, part)}
        onTab={(id) => onNavigate(pageOf(c, id === OVERVIEW ? undefined : id))}
      />
      {deleting && <DeleteConnection connection={c} onClose={() => setDeleting(false)} onDeleted={onDeleted} />}
    </>
  );
}

/** Trying a call belongs to the handlers. */
function tabOf(tabs: DetailTab[], part?: string): string {
  const tab = part === "test" ? "handlers" : part;
  return tabs.find((t) => t.id === tab)?.id ?? OVERVIEW;
}

const isMissing = (error: unknown) => (error as { status?: number } | null)?.status === 404;
