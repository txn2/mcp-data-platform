import { useState } from "react";
import { Check, ChevronDown, Copy, Minus, Plus, SlidersHorizontal } from "lucide-react";
import { fetchTimeline, useTimelineChoices, type TimelineEntry, type TimelineQuery } from "@/api/portal/hooks/projectTimeline";
import { BottomSheet } from "@/components/patterns/BottomSheet";
import { FilterSelect } from "@/components/patterns/FilterSelect";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuCheckboxItem, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { formatUser } from "@/lib/formatUser";
import { LANES, PRESETS, unfiltered, type Preset, type TimelineState, type TimelineView } from "./timelineState";
import { actionLabel, markdownOf } from "./timelineWords";

interface Props {
  project: string;
  state: TimelineState;
  query: TimelineQuery;
  phone: boolean;
  /** Whether the project has sub-projects to include. */
  hasSubs: boolean;
  onState: (s: TimelineState) => void;
  onZoom: (into: boolean) => void;
}

// TimelineToolbar is how a timeline is shown and what it is narrowed to
// (#3159). Each filter offers what the entries the reader sees hold.
export function TimelineToolbar(props: Props) {
  const { project, state, query, phone, onState, onZoom } = props;
  const log = state.view === "log";
  return (
    <div className="flex flex-wrap items-center gap-2">
      <SegmentedControl<TimelineView>
        label="View"
        value={state.view}
        onChange={(view) => onState({ ...state, view })}
        options={[
          { value: "timeline", label: "Timeline", text: "Timeline" },
          { value: "log", label: "Log", text: "Log" },
        ]}
      />
      <SegmentedControl<Preset | "">
        label="Range"
        value={state.range ? "" : state.preset}
        onChange={(preset) => preset && onState({ ...state, preset, range: undefined })}
        options={PRESETS.filter((p) => !phone || p.key !== "quarter").map((p) => ({ value: p.key, label: p.label, text: p.label }))}
      />
      {phone ? <PhoneFilters {...props} /> : <Filters {...props} />}
      <span className="ml-auto flex gap-1">
        {log ? (
          <CopyLog project={project} query={query} />
        ) : (
          <>
            <Button type="button" variant="ghost" size="icon-sm" aria-label="Zoom out" onClick={() => onZoom(false)}>
              <Minus />
            </Button>
            <Button type="button" variant="ghost" size="icon-sm" aria-label="Zoom in" onClick={() => onZoom(true)}>
              <Plus />
            </Button>
          </>
        )}
      </span>
    </div>
  );
}

function Filters({ project, state, hasSubs, onState }: Props) {
  const { data } = useTimelineChoices(project, state.sub);
  const people = [...new Set([...(data?.people ?? []), ...(state.person ? [state.person] : [])])];
  return (
    <>
      <ChecksMenu
        name="Kind"
        value={state.kinds}
        options={LANES.filter((l) => data?.kinds.includes(l.kind) || state.kinds.includes(l.kind)).map((l) => ({ value: l.kind, label: l.label }))}
        onChange={(kinds) => onState({ ...state, kinds })}
      />
      {state.view === "log" && (
        <ChecksMenu
          name="Action"
          value={state.actions}
          options={[...new Set([...(data?.actions ?? []), ...state.actions])].map((a) => ({ value: a, label: actionLabel(a) }))}
          onChange={(actions) => onState({ ...state, actions })}
        />
      )}
      <FilterSelect
        label="Person"
        value={state.person}
        onChange={(person) => onState({ ...state, person })}
        options={[{ value: "", label: "Person: Anyone" }, ...people.map((p) => ({ value: p, label: formatUser(p, p.includes(":") ? undefined : p) }))]}
      />
      {hasSubs && (
        <label className="flex items-center gap-1.5 text-sm">
          <input type="checkbox" checked={state.sub} onChange={(e) => onState({ ...state, sub: e.target.checked })} />
          Include sub-projects
        </label>
      )}
    </>
  );
}

/** PhoneFilters folds the filters behind one button that counts the ones in force. */
function PhoneFilters(props: Props) {
  const { state, onState } = props;
  const [open, setOpen] = useState(false);
  const on = [state.kinds.length > 0, state.view === "log" && state.actions.length > 0, !!state.person, state.sub].filter(Boolean).length;
  return (
    <>
      <Button type="button" variant="outline" size="sm" onClick={() => setOpen(true)}>
        <SlidersHorizontal />
        {on ? `Filters: ${on}` : "Filters"}
      </Button>
      <BottomSheet
        open={open}
        onOpenChange={setOpen}
        title="Filters"
        footer={
          <>
            <Button type="button" variant="outline" className="h-12 flex-1" disabled={on === 0} onClick={() => onState({ ...unfiltered(state), preset: state.preset, range: state.range, sub: false })}>
              Clear all
            </Button>
            <Button type="button" className="h-12 flex-[2]" onClick={() => setOpen(false)}>
              Done
            </Button>
          </>
        }
      >
        <div className="flex flex-col items-start gap-4">
          <Filters {...props} />
        </div>
      </BottomSheet>
    </>
  );
}

/** ChecksMenu is a filter that holds any number of choices; none chosen is all of them. */
function ChecksMenu<T extends string>({ name, value, options, onChange }: { name: string; value: T[]; options: { value: T; label: string }[]; onChange: (v: T[]) => void }) {
  const one = options.find((o) => o.value === value[0])?.label;
  const said = value.length === 0 ? "Any" : value.length === 1 && one ? one : String(value.length);
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button type="button" variant="outline" size="sm">
          {name}: {said}
          <ChevronDown />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="max-h-80 overflow-y-auto">
        {options.length === 0 && <DropdownMenuItem disabled>Nothing yet</DropdownMenuItem>}
        {options.map((o) => (
          <DropdownMenuCheckboxItem
            key={o.value}
            checked={value.includes(o.value)}
            onSelect={(e) => e.preventDefault()}
            onCheckedChange={(on) => onChange(on === true ? [...value, o.value] : value.filter((v) => v !== o.value))}
          >
            {o.label}
          </DropdownMenuCheckboxItem>
        ))}
        {value.length > 0 && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem onSelect={() => onChange([])}>Clear</DropdownMenuItem>
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** The most entries one copy holds. */
const MOST = 2000;

/** CopyLog copies every entry the filters leave, whether or not the page has read it yet. */
function CopyLog({ project, query }: { project: string; query: TimelineQuery }) {
  const [said, setSaid] = useState("");
  const copy = async () => {
    setSaid("Copying…");
    try {
      const rows: TimelineEntry[] = [];
      let cursor: string | undefined;
      do {
        const page = await fetchTimeline(project, { ...query, limit: 200 }, cursor);
        rows.push(...page.entries);
        cursor = page.next_cursor;
      } while (cursor && rows.length < MOST);
      await navigator.clipboard.writeText(markdownOf(rows, window.location.origin));
      setSaid(cursor ? `Copied the latest ${rows.length}` : "Copied");
    } catch {
      setSaid("Could not copy");
    }
    setTimeout(() => setSaid(""), 3000);
  };
  return (
    <Button type="button" variant="outline" size="sm" disabled={said === "Copying…"} onClick={() => void copy()}>
      {said.startsWith("Copied") ? <Check /> : <Copy />}
      <span aria-live="polite">{said || "Copy as Markdown"}</span>
    </Button>
  );
}

