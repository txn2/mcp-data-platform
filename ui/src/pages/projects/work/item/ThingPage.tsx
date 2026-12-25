import { useState } from "react";
import { Search } from "lucide-react";

import { useBoard, useWork, type Epic, type WorkItem } from "@/api/portal/hooks/work";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { usePlaceName } from "@/lib/goBack";
import { toProject, type PartProps } from "../../words";
import { EpicPage } from "./EpicPage";
import { ItemPage } from "./ItemPage";

const NO_EPICS: Epic[] = [];

type ThingProps = PartProps & { reference: string };

/** The page of the work item or the epic that an address names by its number. */
export function ThingPage(props: ThingProps) {
  const { project, reference, may, onNavigate } = props;
  const { data, error, isFetching, refetch } = useWork(project.id, reference);
  const { work_item: item, epic } = data ?? {};
  usePlaceName((item ?? epic)?.title);
  if (item) return <TheItem key={item.id} item={item} may={may} onNavigate={onNavigate} />;
  if (epic) return <TheEpic key={epic.id} epic={epic} may={may} onNavigate={onNavigate} />;
  if (!error) return <Reading />;
  if ((error as { status?: number }).status !== 404) return <Unread what="The work item" onRetry={() => { if (!isFetching) void refetch(); }} />;
  return (
    <Card className="px-5 py-0">
      <Say icon={Search} title="There is no work item with this number" actions={<Button type="button" onClick={() => onNavigate(toProject(project.id, "/work"))}>Go to Work</Button>}>It was deleted, or the number is not right. Look for it by a word from its title.</Say>
    </Card>
  );
}

const Reading = () => <Card className="px-4 py-1"><Loading label="Loading the work item" /></Card>;
const Unread = ({ what, onRetry }: { what: string; onRetry: () => void }) => <Card className="px-5 py-0"><NotLoaded what={what} still="Nothing has changed." onRetry={onRetry} /></Card>;

type Of<T> = Pick<PartProps, "may" | "onNavigate"> & T;

function TheItem({ item, ...more }: Of<{ item: WorkItem }>) {
  const { data: board } = useBoard(item.project, false);
  return <ItemPage item={item} epics={board?.epics ?? NO_EPICS} {...more} />;
}

function TheEpic({ epic, ...more }: Of<{ epic: Epic }>) {
  const [whole, setWhole] = useState(false);
  const { data: board, isError, refetch } = useBoard(epic.project, whole);
  if (board) return <EpicPage epic={epic} board={board} whole={whole} onWhole={setWhole} {...more} />;
  return isError ? <Unread what="The epic" onRetry={() => void refetch()} /> : <Reading />;
}
