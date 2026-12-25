import { lazy, Suspense, useState } from "react";
import { Copy, Eye, EyeOff, History, Link, Play } from "lucide-react";

import { useShowing, useToolPage, type ToolPage as Tool } from "@/api/admin/hooks/tools";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { DetailPage, type DetailTab } from "@/components/ui/detail";
import { Loading, Note } from "@/components/ui/say";
import { copyLink, copyText } from "@/lib/copyLink";
import { usePlaceName } from "@/lib/goBack";
import { inBase } from "@/lib/inApp";
import { toast } from "@/lib/toast";
import { toolPath, type ToolTab } from "@/lib/toolPath";
import { InnerLink } from "@/pages/connections/InnerLink";
import { callsPath } from "@/pages/dashboard/address";
import { HideQuestion } from "./HideQuestion";
import { Overview } from "./overview/Overview";
import { EffectMark } from "./ToolMarks";
import { useTrying } from "./try/useTrying";
import { FILE_SAYS, isMissing, titleOf } from "./words";

const TryTab = lazy(() => import("./try/TryTab").then((m) => ({ default: m.TryTab })));
const ActivityTab = lazy(() => import("./activity/ActivityTab").then((m) => ({ default: m.ActivityTab })));
const EnrichmentTab = lazy(() => import("./enrichment/EnrichmentTab").then((m) => ({ default: m.EnrichmentTab })));
const VisibilityTab = lazy(() => import("./visibility/VisibilityTab").then((m) => ({ default: m.VisibilityTab })));

const LIST = "/admin/tools";
const NAMES: Record<ToolTab, string> = { overview: "Overview", try: "Try it", activity: "Activity", enrichment: "Enrichment", visibility: "Visibility" };

type Navigate = (path: string, opts?: { replace?: boolean }) => void;

function whyHidden({ hidden, read_only }: Tool) {
  if (read_only) return FILE_SAYS;
  return { rule: "A rule hides it", file: "The configuration file decides", name: undefined }[hidden?.why ?? "name"];
}

function Actions({ tool, tab, onHide, go }: { tool: Tool; tab: ToolTab; onHide: () => void; go: Navigate }) {
  const showing = useShowing();
  const show = () => showing.mutate({ action: "show", tools: [{ name: tool.name, title: titleOf(tool) }] }, { onError: (e) => toast({ text: `Not shown: ${e.message}` }) });
  return (
    <>
      {tab !== "try" && <Button type="button" variant="outline" onClick={() => go(toolPath(tool.name, "try"))}><Play aria-hidden />Try it</Button>}
      <ActionMenu
        label="More for this tool"
        groups={[
          [
            { id: "name", label: "Copy the name for assistants", icon: Copy, onSelect: () => copyText(tool.name, "The name") },
            { id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(inBase(toolPath(tool.name))) },
            ...(tool.counted ? [{ id: "calls", label: "See its calls", icon: History, onSelect: () => go(callsPath("24h", { tool: tool.name })) }] : []),
          ],
          [tool.hidden
            ? { id: "show", label: "Show to assistants", icon: Eye, reason: whyHidden(tool), onSelect: show }
            : { id: "hide", label: "Hide from assistants…", icon: EyeOff, reason: tool.read_only ? FILE_SAYS : undefined, onSelect: onHide }],
        ]}
      />
    </>
  );
}

/** Says why assistants are not told about it, and where to change that. */
function HiddenNote({ tool: { name, hidden }, go }: { tool: Tool; go: Navigate }) {
  if (!hidden) return null;
  const to = toolPath(name, "visibility");
  return (
    <Note tone="warn" title="Assistants are not told that this tool exists.">
      {hidden.why === "name" && <>Someone hid it. <InnerLink inText to={to} go={go}>Change this in Visibility</InnerLink></>}
      {hidden.why === "rule" && <>The rule <code className="text-code wrap-anywhere">{hidden.rule}</code> hides it, and every other tool whose name fits. <InnerLink inText to={to} go={go}>See the rule in Visibility</InnerLink></>}
      {hidden.why === "file" && "The server’s configuration file has a list of the tools that are shown, and this one is not on it."}
    </Note>
  );
}


interface Props {
  name: string;
  tab: ToolTab;
  currentPath: string;
  onNavigate: Navigate;
}

/** One tool: what assistants are told, trying it, how it is used and who sees it (#3442). */
export function ToolPage(props: Props) {
  const { name, onNavigate } = props;
  const { data, error, refetch } = useToolPage(name);
  usePlaceName(data && titleOf(data));
  const frame = { crumbs: [{ label: "Tools", onOpen: () => onNavigate(LIST) }], word: "tool" };
  if (!data && isMissing(error)) return <DetailPage {...frame} name="Tool" gone={{ kind: "unknown", why: "Its connection was removed, the server behind it stopped offering it, or the link is wrong." }} />;
  if (!data) return <DetailPage {...frame} name="Tool" load={error ? "failed" : "loading"} onAgain={() => void refetch()} />;
  return <Whole {...props} tool={data} onRead={() => refetch().then((r) => r.data)} />;
}

function Whole({ tool, tab, currentPath, onNavigate, onRead }: Props & { tool: Tool; onRead: () => Promise<Tool | undefined> }) {
  const [hiding, setHiding] = useState(false);
  const trying = useTrying(tool);
  const part = { tool, currentPath, onNavigate };
  const content: Record<ToolTab, React.ReactNode> = {
    overview: <Overview tool={tool} onRead={onRead} go={onNavigate} />,
    try: <TryTab {...part} trying={trying} />,
    activity: <ActivityTab {...part} />,
    enrichment: <EnrichmentTab {...part} />,
    visibility: <VisibilityTab {...part} onHide={() => setHiding(true)} />,
  };
  const shown = (Object.keys(NAMES) as ToolTab[]).filter((id) => id !== "enrichment" || tool.kind === "mcp");
  const tabs: DetailTab[] = shown.map((id) => ({ id, label: NAMES[id], content: <Suspense fallback={<Loading />}>{content[id]}</Suspense> }));
  return (
    <>
      <DetailPage
        crumbs={[{ label: "Tools", onOpen: () => onNavigate(LIST) }]}
        name={titleOf(tool)}
        word="tool"
        actions={<Actions tool={tool} tab={tab} onHide={() => setHiding(true)} go={onNavigate} />}
        about={
          <p className="flex flex-wrap items-center gap-x-3.5 gap-y-1 text-muted-foreground">
            <code className="text-code wrap-anywhere">{tool.name}</code><EffectMark effect={tool.effect} /><span className="wrap-anywhere">{tool.connection ? `From ${tool.connection}` : tool.kind_name}</span>
          </p>
        }
        notice={tab !== "visibility" && <HiddenNote tool={tool} go={onNavigate} />}
        tabs={tabs}
        tab={shown.includes(tab) ? tab : "overview"}
        onTab={(id) => onNavigate(toolPath(tool.name, id as ToolTab))}
      />
      {hiding && <HideQuestion tools={[tool]} counted={tool.counted} onClose={() => setHiding(false)} />}
    </>
  );
}
