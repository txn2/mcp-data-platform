import * as React from "react";

import type { FolderGrant, PersonaPage } from "@/api/admin/hooks/personaPages";
import type { EffectiveAccess } from "@/api/admin/types";
import { useNames } from "@/api/portal/hooks/names";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { SwitchField } from "@/components/ui/choice-field";
import { RuleChoice } from "@/components/ui/rule-parts";
import { Note } from "@/components/ui/say";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import type { PortalAccess } from "@/lib/portalAccess";
import { LEVELS, SWITCHES } from "@/lib/portalParts";
import { InnerLink } from "@/pages/connections/InnerLink";
import { Few } from "@/pages/connections/parts";
import { EXTERNAL_FILES, EXTERNAL_SWITCHES, effectiveOf, externalFiles, sayLevel, sayStill, SWITCH_SAYS, valuesOf, withExternalFiles, type LevelId, type PortalDraft, type SwitchId } from "./portalWords";

interface SettingsProps {
  p: PersonaPage;
  value: PortalDraft;
  report?: EffectiveAccess;
  grants: FolderGrant[];
  go: (path: string) => void;
  /** Left out where nothing can be changed. */
  onChange?: (value: PortalDraft) => void;
}

/** What these people see and do in the portal, part by part. What counts is shown, not only what is stored. */
export function PortalSettings(props: SettingsProps) {
  const { p, value, onChange } = props;
  const external = p.for === "external";
  const set = onChange && ((portal: PortalAccess) => onChange({ ...value, portal }));
  const levels = LEVELS.filter((l) => !external || l.id === "resources");
  const switches = SWITCHES.filter((s) => !external || EXTERNAL_SWITCHES.includes(s.id));
  return (
    <>
      <SectionCard title="Parts of the portal"><ul>{levels.map((l) => <Level key={l.id} {...props} id={l.id} label={l.label} onPortal={set} />)}</ul></SectionCard>
      <SectionCard title={external ? "What else they can do" : "On or off"}><ul>{switches.map((s) => <Switch key={s.id} {...props} id={s.id} label={s.label} onPortal={set} />)}</ul></SectionCard>
      {external ? <AlwaysClosed value={value} /> : <><WithOthers p={p} value={value} onChange={onChange} /><GlobalFolders {...props} /></>}
    </>
  );
}

type Part = Omit<SettingsProps, "onChange"> & { label: string; onPortal?: (portal: PortalAccess) => void };
const ROW = "border-b py-2.5 last:border-b-0";

function Level({ p, id, label, value, report, grants, onPortal }: Part & { id: LevelId }) {
  const files = p.for === "external" && id === "resources";
  const level: string = files ? externalFiles(value.portal) : effectiveOf(p, value).portal[id];
  const options = files ? EXTERNAL_FILES : LEVELS.find((l) => l.id === id)!.options;
  const choose = (next: string) => onPortal?.(files ? withExternalFiles(value.portal, next) : { ...value.portal, [id]: next });
  return (
    <li className={`grid justify-items-start gap-1.5 ${ROW}`}>
      <span className="font-medium">{label}</span>
      {onPortal ? <Levels label={label} value={level} options={options} onChange={choose} /> : <span>{options.find((o) => o.value === level)?.label}</span>}
      <span className="text-muted-foreground">{forProgram(p, sayLevel(p, id, level, grants.length))}</span>
      <Still text={sayStill(p, id, level, report)} />
    </li>
  );
}

/** Side by side where there is room, and a list on a phone. */
function Levels({ label, value, options, onChange }: { label: string; value: string; options: { value: string; label: string }[]; onChange: (value: string) => void }) {
  return (
    <>
      <RuleChoice label={label} value={value} options={options} onChange={onChange} className="max-xl:hidden" />
      <Select value={value} onValueChange={onChange}>
        <SelectTrigger aria-label={label} className="w-full sm:max-w-80 xl:hidden"><SelectValue /></SelectTrigger>
        <SelectContent>{options.map((o) => <SelectItem key={o.value} value={o.value}>{o.label}</SelectItem>)}</SelectContent>
      </Select>
    </>
  );
}

function Switch({ p, id, label, value, report, onPortal }: Part & { id: SwitchId }) {
  const on = Boolean(effectiveOf(p, value).portal[id]);
  return (
    <li className={ROW}>
      <OnOff label={label} help={forProgram(p, SWITCH_SAYS[id])} on={on} onChange={onPortal && ((next) => onPortal({ ...value.portal, [id]: next }))} />
      <Still text={sayStill(p, id, on ? "on" : "", report)} />
    </li>
  );
}

function OnOff({ label, help, on, onChange }: { label: string; help: string; on: boolean; onChange?: (on: boolean) => void }) {
  if (onChange) return <SwitchField label={label} help={help} value={on} onChange={onChange} />;
  return <div className="flex items-start justify-between gap-3"><span className="min-w-0"><span className="font-medium">{label}</span><span className="block text-muted-foreground">{help}</span></span><span>{on ? "On" : "Off"}</span></div>;
}

const Still = ({ text }: { text: string }) => (text ? <span className="block text-warn">{text}</span> : null);

/** A program is one thing, not people. */
function forProgram(p: PersonaPage, text: string): string {
  if (p.for !== "program") return text;
  return text
    .replace(/\bWithout it they\b/g, "Without it, the program").replace(/\bThey do not/g, "It does not").replace(/\bThey cannot/g, "It cannot")
    .replace(/\b(They|and|,) (open|make|add|replace|delete|read|write|change|look|see|rename|move|share)\b(?! \w+ing)/g, "$1 $2s")
    .replace(/\bThey\b/g, "It").replace(/\btheir own/g, "its own").replace(/\b(to|with) them\b/g, "$1 it");
}

function WithOthers({ p, value, onChange }: Pick<SettingsProps, "p" | "value" | "onChange">) {
  const now = effectiveOf(p, value);
  const share = p.for === "program" ? "Share what it owns with a person, a persona or a channel." : SWITCH_SAYS.sharing;
  return (
    <SectionCard title="With other people">
      <ul>
        <li className={ROW}><OnOff label="Sharing" help={share} on={now.sharing} onChange={onChange && ((sharing) => onChange({ ...value, sharing }))} /></li>
        <li className={ROW}><OnOff label="Messages to people" help={SWITCH_SAYS.messages} on={now.messages} onChange={onChange && ((messages) => onChange({ ...value, messages }))} /></li>
      </ul>
    </SectionCard>
  );
}

function GlobalFolders({ p, value, grants, go }: SettingsProps) {
  const names = useNames(grants.map((g) => g.created_by));
  if (grants.length === 0 || p.administrator) return null;
  const without = ["none", "shared"].includes(effectiveOf(p, value).portal.resources);
  return (
    <SectionCard title="Folders in Global that they can write to">
      <div className="grid gap-2">
        {without && <Note tone="warn" title="This has no effect now.">With this choice for Resources they cannot add files anywhere.</Note>}
        <Few items={grants} few={5} label="Folders in Global" idOf={(g) => g.id}>{(g) => <li className="border-b py-1.5 wrap-anywhere last:border-b-0"><span className="font-medium">{g.folder || "All of Global"}</span><span className="block text-muted-foreground">Allowed by {names[g.created_by.toLowerCase()] ?? g.created_by}</span></li>}</Few>
        <p className="text-muted-foreground">Change it at the folder: Resources, Global, Permissions. <InnerLink inText to="/admin/resources" go={go}>Open Resources</InnerLink></p>
      </div>
    </SectionCard>
  );
}

/** What stays closed whatever is chosen, and the choices that are kept for when the persona is made internal again. */
function AlwaysClosed({ value }: Pick<SettingsProps, "value">) {
  const [open, setOpen] = React.useState(false);
  const kept = valuesOf("internal", value).filter((v) => v.open && v.id !== "resources" && !EXTERNAL_SWITCHES.some((s) => s === v.id));
  return (
    <SectionCard title="Always closed to external people">
      <div className="grid justify-items-start gap-2">
        <p>Making and sharing anything, messages to people, the list of people, API keys of their own, and endpoints for people who are signed in. Knowledge, Catalog, APIs, Scratch tables, External files, Search, Prompts, Automations, Memory and Verify assets. Sites, except one that is shared with them. Every folder but their own.</p>
        {kept.length > 0 && <Button type="button" variant="link" className="px-0" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide the saved choices" : "Show the choices saved for later"}</Button>}
        {open && (
          <>
            <p className="text-muted-foreground">They count if the persona is made internal again.</p>
            <dl className="w-full">{kept.map((k) => <div key={k.id} className="flex justify-between gap-3 border-b py-1.5 last:border-b-0"><dt className="text-muted-foreground">{k.label}</dt><dd>{k.value}</dd></div>)}</dl>
          </>
        )}
      </div>
    </SectionCard>
  );
}
