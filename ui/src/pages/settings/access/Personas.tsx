import { useMemo, useState } from "react";

import { useRulePreview, type AccessChange, type Combine } from "@/api/admin/hooks/personaRule";
import { useSettingSection } from "@/api/admin/hooks/settingSections";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { Loading, Note } from "@/components/ui/say";
import { Setting, SettingsGroup } from "@/components/ui/settings-setting";
import { Who } from "@/components/ui/values";
import { GoTo } from "../section/go";
import { PLACES } from "../section/places";
import { Beside, Lines, Section } from "../section/Section";
import { Shortened } from "../section/Shortened";
import { useSection } from "../section/useSection";
import { peopleFound, rulePlan, sayAffected, sayHeld, type RuleForm } from "./personaRule";

const RULES: { value: Combine; label: string; help: string }[] = [
  { value: "priority", label: "Use only the persona with the highest priority", help: "Example: Priya’s roles give her Data engineer (priority 80) and Analyst (priority 20). She gets Data engineer only." },
  { value: "all", label: "Combine all personas", help: "Example: Priya gets both. An action is allowed if either persona allows it, even if the other one denies it. A person with a persona for people outside your company gets only that one." },
];

const SAME = [
  { id: "given", title: "Personas that an administrator assigned on the Users page are always added." },
  { id: "none", title: "People set to “No access” still have no access." },
];

const other = (c: Combine): Combine => (c === "all" ? "priority" : "all");

export function Personas() {
  // The rule that is not in use now: what changing to it does is asked once, and stands in the question too.
  const saved = useSettingSection<Partial<RuleForm>, object>("personas").data?.settings.combine ?? "priority";
  const [chosen, setChosen] = useState<Combine | null>(null);
  const preview = useRulePreview(other(saved), chosen !== null && chosen !== saved);
  const { data, isError } = preview;
  const plan = useMemo(() => rulePlan({ preview: data, failed: isError }), [data, isError]);
  const s = useSection(plan);
  const on = s.on;
  return (
    <Section
      of={s}
      title="Personas"
      about="How personas are applied when a person’s sign-in roles match more than one."
      works="Changes apply to everyone immediately"
      actions={<GoTo to={PLACES.personas} variant="outline">Open Personas</GoTo>}
      side={<Beside title="Not affected by this setting"><Lines lines={SAME} /></Beside>}
    >
      {() => {
        const field = on("combine");
        return (
          <SettingsGroup title="Priority">
            <Setting {...s.setting("combine")} wide>
              <RadioField beside {...field} onChange={(c) => { setChosen(c); field.onChange(c); }} options={RULES} />
              {s.dirty && <WhoChanges preview={preview} up={field.value === "all"} />}
            </Setting>
          </SettingsGroup>
        );
      }}
    </Section>
  );
}

const SEARCHED_FROM = 9;

/** Whose access changes with the save, by name. */
function WhoChanges({ preview: { data, isError, refetch }, up }: { preview: ReturnType<typeof useRulePreview>; up: boolean }) {
  const [text, setText] = useState("");
  if (isError) return <Note tone="warn"><b>The affected people could not be loaded.</b> You can still save. <Button type="button" variant="link" className="px-1" onClick={() => void refetch()}>Try again</Button></Note>;
  if (!data) return <Loading usual="">Checking who is affected…</Loading>;
  if (data.changes.length === 0) return <Note><b>No one is affected.</b> No one has roles for more than one persona.</Note>;
  const fits = peopleFound(data.changes, text);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2 pt-2">
      <div>
        <h3 className="font-semibold">{sayAffected(data)} after you save</h3>
        <p className="text-xs text-muted-foreground">Based on each person’s roles at their last sign-in.</p>
      </div>
      {data.changes.length >= SEARCHED_FROM && <SearchInput type="search" className="max-w-100" aria-label="Search people" placeholder="Search by person or persona" value={text} onChange={(e) => setText(e.target.value)} />}
      {fits.length === 0 && <p role="status">No people match “{text.trim().slice(0, 60)}”.</p>}
      <Shortened key={text} items={fits} first={8} step={25}>
        {(shown) => <ul>{shown.map((c) => <OnePerson key={c.email} change={c} up={up} />)}</ul>}
      </Shortened>
    </div>
  );
}

function OnePerson({ change: c, up }: { change: AccessChange; up: boolean }) {
  const gains = [c.gains_connections ?? [], c.gains_tool_names ?? []] as const;
  const loses = [c.loses_connections ?? [], c.loses_tool_names ?? []] as const;
  const parts = up ? ([["Gets", gains], ["Loses", loses]] as const) : ([["Loses", loses], ["Gets", gains]] as const);
  const some = parts.filter(([, [connections, tools]]) => connections.length + tools.length > 0);
  return (
    <li className="grid gap-x-4 gap-y-1 border-t py-2 wrap-anywhere @2xl:grid-cols-2">
      <div className="min-w-0">
        <Who email={c.email} />
        <p className="text-xs text-muted-foreground">{sayHeld(c)}</p>
      </div>
      <div className="grid min-w-0 content-start gap-1">
        {some.length === 0 && <span className="text-muted-foreground">No change for this person.</span>}
        {some.map(([word, [connections, tools]]) => (
          <div key={word}>
            <span className="text-xs text-muted-foreground">{word}</span>
            <Named one="Connection" many="Connections" names={connections} />
            <Named one="Tool" many="Tools" names={tools} />
          </div>
        ))}
      </div>
    </li>
  );
}

/** Three names at most, and the rest one press away. */
function Named({ one, many, names }: { one: string; many: string; names: string[] }) {
  const [all, setAll] = useState(false);
  if (names.length === 0) return null;
  const short = !all && names.length > 3;
  return (
    <p>
      {names.length === 1 ? one : many} {(short ? names.slice(0, 2) : names).join(", ")}
      {short && <> and <Button type="button" variant="link" className="px-0" onClick={() => setAll(true)}>{names.length - 2} more</Button></>}
    </p>
  );
}
