import { useRef } from "react";
import { Eye, EyeOff } from "lucide-react";

import { useShowing, type ToolPage } from "@/api/admin/hooks/tools";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { useElementWidth } from "@/hooks/useElementWidth";
import { cn } from "@/lib/utils";
import { whyNot } from "@/lib/discussion";
import { toolPath } from "@/lib/toolPath";
import { plural } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { Few } from "@/pages/connections/parts";
import { titleOf } from "../words";
import { PersonaAccess } from "./PersonaAccess";
import { RULES_PATH } from "./rulesPath";

const FEW = 6;

type Go = (path: string) => void;

function OfRule({ tool: { hidden, also_hidden: others, read_only }, go }: { tool: ToolPage; go: Go }) {
  return (
    <>
      <p>The rule <code className="text-code wrap-anywhere">{hidden?.rule}</code> hides all tools with a matching name{others.length ? `, this one and ${plural(others.length, "other")}` : ". Currently only this tool matches"}.</p>
      <Few items={others} few={FEW} label="Other tools hidden by this rule" idOf={(t) => t.name}>{(t) => <li className="py-1"><InnerLink to={toolPath(t.name)} go={go}>{titleOf(t)}</InnerLink></li>}</Few>
      <p>{read_only ? "The rule is set in the configuration file of the server." : <>To show this tool, change the rule. <InnerLink inText to={RULES_PATH} go={go}>Open hidden tool rules</InnerLink></>}</p>
    </>
  );
}

function Why({ tool, go }: { tool: ToolPage; go: Go }) {
  const { hidden, read_only } = tool;
  if (!hidden) return read_only ? <p className="text-muted-foreground">This is set in the configuration file of the server and cannot be changed here.</p> : null;
  if (hidden.why === "rule") return <OfRule tool={tool} go={go} />;
  if (hidden.why === "file") return <p>The configuration file of the server lists the visible tools, and this tool is not in the list. It can be changed only in that file.</p>;
  return <p className="text-muted-foreground">{read_only ? "Hidden in the configuration file of the server." : "Only this tool is hidden, not other tools."}</p>;
}

const SAYS = {
  hidden: { word: "Hidden", icon: EyeOff, tone: "text-warn", text: "Assistants cannot see this tool." },
  shown: { word: "Visible", icon: Eye, tone: "text-ok", text: "Assistants can see this tool if their persona allows it." },
};

function Seen({ tool, onHide, go }: { tool: ToolPage; onHide: () => void; go: Go }) {
  const showing = useShowing();
  const { hidden, read_only } = tool;
  const { word, icon: Icon, tone, text } = SAYS[hidden ? "hidden" : "shown"];
  const show = () => showing.mutate({ action: "show", tools: [{ name: tool.name, title: titleOf(tool) }] });
  const settled = read_only || (hidden?.why ?? "name") !== "name";
  const button = hidden
    ? <Button type="button" variant="outline" busy={showing.isPending && "Showing…"} onClick={show}><Eye aria-hidden />Show to assistants</Button>
    : <Button type="button" variant="outline" onClick={onHide}><EyeOff aria-hidden />Hide from assistants…</Button>;
  return (
    <SectionCard title="Visibility for assistants" action={settled ? undefined : button}>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5">
        <p className={`flex items-center gap-1.5 font-semibold ${tone}`}><Icon aria-hidden className="size-4" />{word}</p>
        <p>{text}</p>
        <Why tool={tool} go={go} />
        {showing.isError && <Note tone="error" title="The tool could not be shown.">{whyNot(showing.error)} The tool is still hidden.</Note>}
        <p className="text-muted-foreground">Hiding does not block a tool. Assistants and automations that know the name can still use it if their persona allows it. To block it, edit the personas.</p>
      </div>
    </SectionCard>
  );
}

const BESIDE = 860;

/** Whether assistants are told about a tool, and which personas may use it (#3444). */
export function VisibilityTab({ tool, onHide, onNavigate }: { tool: ToolPage; onHide: () => void; onNavigate: Go }) {
  const box = useRef<HTMLDivElement>(null);
  const beside = useElementWidth(box, 1000) >= BESIDE;
  return (
    <div ref={box} className={cn("grid items-start gap-3.5", beside ? "grid-cols-[minmax(0,2fr)_minmax(0,3fr)]" : "grid-cols-[minmax(0,1fr)]")}>
      <Seen tool={tool} onHide={onHide} go={onNavigate} />
      <PersonaAccess access={tool.access} go={onNavigate} />
    </div>
  );
}
