import { ChevronDown, Plus, Tag, X } from "lucide-react";

import type { FilterValue } from "@/api/list";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import type { ListState } from "@/lib/list";
import { sayCount } from "@/lib/values";
import { FindBox } from "../parts";
import { NewsMenu } from "./NewsMenu";
import { choose, showOf, SHOWS, tagOf } from "./topicWords";

interface ToolsProps {
  project: string;
  state: ListState;
  /** How many topics each choice shows, once that is known. */
  counts?: Record<string, FilterValue[]>;
  onState: (state: ListState) => void;
  onNew: () => void;
}

/** Finding a topic, which ones are shown, what the reader is told of, and starting one. */
export function TopicTools({ project, state, counts, onState, onNew }: ToolsProps) {
  const count = (value: string) => counts && ` ${sayCount(counts["show"]?.find((c) => c.value === value)?.count ?? 0)}`;
  return (
    <div className="flex flex-wrap items-center gap-2">
      <FindBox label="Search topics" value={state.q} onChange={(q) => onState({ ...state, q, page: 1 })} className="min-w-40 flex-1 md:max-w-70" />
      <Button type="button" className="md:order-last" onClick={onNew}><Plus aria-hidden />New topic</Button>
      <SegmentedControl
        label="Which topics are shown"
        value={showOf(state)}
        onChange={(v) => onState(choose(state, "show", v === "open" ? "" : v))}
        options={SHOWS.map((s) => ({ ...s, text: `${s.text}${count(s.value) ?? ""}` }))}
        className="max-md:w-full"
      />
      <TagChoice tags={counts?.["tag"] ?? []} value={tagOf(state)} onChange={(tag) => onState(choose(state, "tag", tag))} />
      <span className="ml-auto"><NewsMenu project={project} /></span>
    </div>
  );
}

const ALL = "all";

/** Shows the topics with one tag. */
function TagChoice({ tags, value, onChange }: { tags: FilterValue[]; value: string; onChange: (tag: string) => void }) {
  if (value) return <Button type="button" variant="outline" className="min-w-0 border-primary bg-selected" onClick={() => onChange("")}><Tag aria-hidden /><span className="truncate">{value}</span><X aria-hidden /><span className="sr-only">Show all tags</span></Button>;
  if (tags.length === 0) return null;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild><Button type="button" variant="outline"><Tag aria-hidden />Tag<ChevronDown aria-hidden className="size-3.5" /></Button></DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="max-h-80 w-56 overflow-y-auto">
        <DropdownMenuRadioGroup value={ALL} onValueChange={(v) => onChange(v === ALL ? "" : v)}>
          <DropdownMenuRadioItem value={ALL}>All tags</DropdownMenuRadioItem>
          {tags.map((t) => <DropdownMenuRadioItem key={t.value} value={t.value}><span className="min-w-0 flex-1 wrap-anywhere">{t.value}</span><span className="text-xs text-muted-foreground">{sayCount(t.count)}</span></DropdownMenuRadioItem>)}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
