import { useState } from "react";

import { useEnvironmentFacts } from "@/api/applications/environments";
import { useApplication } from "@/api/applications/one";
import { useSecretList } from "@/api/applications/secrets";
import type { ApplicationDetail } from "@/api/applications/types";
import { useVariables } from "@/api/applications/variables";
import { useName } from "@/api/portal/hooks/names";
import { DetailPage, type DetailTab } from "@/components/ui/detail";
import { usePlaceName } from "@/lib/goBack";
import { EMPTY_LIST } from "@/lib/list";
import { useAuthStore } from "@/stores/auth";
import { DiagramTab } from "./diagram/DiagramTab";
import { Overview } from "./overview/Overview";
import { Asked } from "./page/Asked";
import { neverReleased, type AppPage, type Ask } from "./page/asks";
import { HeaderActions } from "./page/HeaderActions";
import { RunningWork } from "./page/RunningWork";
import { PartsTab } from "./parts/PartsTab";
import { ReleasesTab } from "./releases/ReleasesTab";
import { SecretsTab } from "./secrets/SecretsTab";
import { VariablesTab } from "./variables/VariablesTab";
import { PAGE, pageOf, sayWhereItRuns, sentence, type Navigate, type Tab } from "./words";
import { plural } from "@/lib/values";

interface Props {
  app: string;
  tab: Tab;
  currentPath: string;
  onNavigate: Navigate;
}

const isMissing = (error: unknown) => (error as { status?: number } | null)?.status === 404;

/** The address holds the name, or the id where an older link is opened. An id says nothing to anyone. */
const nameIn = (app: string) => (/^[0-9a-f]{8}-[0-9a-f-]{27}$/i.test(app) ? "Application" : app);

const frameOf = ({ app, onNavigate }: Props) => ({ crumbs: [{ label: "Applications", onOpen: () => onNavigate(PAGE) }], name: nameIn(app), word: "application" });

/** One application: where it runs, what it is made of, and what puts it into use (#3369). */
export function ApplicationPage(props: Props) {
  const { data, error, refetch } = useApplication(props.app);
  usePlaceName(data?.application.name);
  if (!data && isMissing(error)) return <DetailPage {...frameOf(props)} name="Application not found" gone={{ kind: "deleted", by: "Or the link to it is incomplete." }} />;
  if (!data) return <DetailPage {...frameOf(props)} load={error ? "failed" : "loading"} onAgain={() => void refetch()} />;
  return <Whole {...props} detail={data} />;
}

const NEVER = "Never released";

/** A failed migration, or how many problems it has. Before its first release neither is said, because nobody uses it yet. */
function statusOf(detail: ApplicationDetail, failedIn: string | undefined) {
  const count = detail.findings?.length ?? 0;
  if (failedIn) return { word: `A migration failed in ${failedIn}`, tone: "bad" as const };
  if (count > 0) return { word: plural(count, "problem"), tone: "warn" as const };
  return neverReleased(detail) ? { word: NEVER, tone: "off" as const } : { word: "No problems", tone: "ok" as const };
}

/** What is wrong, each with the way to see it. */
const problemsOf = ({ detail, id, go }: AppPage) =>
  (detail.findings ?? []).map((f, i) => ({
    id: `${f.kind}-${i}`,
    title: f.blocks ? "It stops the next release." : "Problem.",
    text: sentence(f.message),
    trouble: true,
    act: "Show in the diagram",
    onAct: () => go(pageOf(id, "diagram", f.node ? `?show=${encodeURIComponent(f.node)}` : "")),
  }));

/** How many there are of what only the owner and administrators see. */
function useCounts({ id, mayEdit }: Pick<AppPage, "id" | "mayEdit">) {
  const variables = useVariables(id, mayEdit).data?.length;
  const secrets = useSecretList(id, EMPTY_LIST, mayEdit).all;
  return { variables, secrets };
}

function useTabs(page: AppPage, tab: Tab, currentPath: string): DetailTab[] {
  const { variables, secrets } = useCounts(page);
  const { application, parts, current_release } = page.detail;
  return [
    { id: "overview", label: "Overview", content: <Overview {...page} /> },
    { id: "parts", label: "Parts", count: parts.length, content: tab === "diagram" ? <DiagramTab {...page} currentPath={currentPath} /> : <PartsTab {...page} currentPath={currentPath} /> },
    { id: "releases", label: "Releases", count: Math.max(current_release?.number ?? 0, ...application.environments.map((e) => e.release)), content: <ReleasesTab {...page} currentPath={currentPath} /> },
    { id: "variables", label: "Variables", count: variables, content: <VariablesTab {...page} /> },
    { id: "secrets", label: "Secrets", count: secrets, content: <SecretsTab {...page} currentPath={currentPath} /> },
  ].map((t) => ({ ...t, count: t.count || undefined }));
}

/** Who reads the page, and so what is offered. */
function useMayEdit(owner: string) {
  const admin = useAuthStore((s) => s.isAdmin());
  const me = useAuthStore((s) => s.user?.email);
  return { admin, mayEdit: admin || owner === me };
}

function Whole({ detail, ...props }: Props & { detail: ApplicationDetail }) {
  const { tab, currentPath, onNavigate: go } = props;
  const { application: a } = detail;
  const [asked, ask] = useState<Ask | null>(null);
  const page: AppPage = { detail, id: a.id, ...useMayEdit(a.owner_email), go, ask };
  const owner = useName(a.owner_email) ?? a.owner_email;
  const tabs = useTabs(page, tab, currentPath);
  const failedIn = useEnvironmentFacts(a.id).data?.find((e) => e.failed)?.name;
  const status = statusOf(detail, failedIn);
  return (
    <>
      <DetailPage
        {...frameOf(props)}
        name={a.name}
        status={status}
        line={<>{status.word !== NEVER && <span>{sayWhereItRuns(a.environments)}</span>}<span>Owner: {owner}</span></>}
        actions={<HeaderActions {...page} />}
        notice={<RunningWork {...page} />}
        needs={tab === "overview" ? problemsOf(page) : undefined}
        tabs={tabs}
        tab={tab === "diagram" ? "parts" : tab}
        onTab={(id) => go(pageOf(a.id, id as Tab))}
      />
      {asked && <Asked {...page} asked={asked} onClose={() => ask(null)} />}
    </>
  );
}
