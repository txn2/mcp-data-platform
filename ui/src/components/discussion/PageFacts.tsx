import { FolderOpen } from "lucide-react";

import { useDiscussionPlace, useFollow, useFollowing, type PageFile } from "@/api/portal/hooks/discussion";
import { useNames } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuLabel, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { FileName, FilePicture } from "@/components/ui/file";
import { openHere } from "@/components/ui/list-name";
import { PersonPicture } from "@/components/ui/values";
import { Scrolls } from "@/components/ui/scrolls";
import { whyNot } from "@/lib/discussion";
import { inBase } from "@/lib/inApp";
import { sayAddress } from "@/lib/person";
import { toast } from "@/lib/toast";

// What stands beside a work item or an epic about its discussion: the files
// attached to it, and who is told of new comments (#3595, #3596).

/** How it is laid out: the page's own way to show one fact. */
export type FactFrame = React.ComponentType<{ label: string; sub?: React.ReactNode; children: React.ReactNode }>;

interface PartProps {
  page: string;
  fact: FactFrame;
}

const FEW = 5;

/** Everything attached in the discussion, wherever in the project's library it is now. */
export function FilesFact({ page, fact: Fact, onNavigate }: PartProps & { onNavigate: (path: string) => void }) {
  const place = useDiscussionPlace({ type: "knowledge_page", id: page });
  if (!place) return null;
  const { files, folder, project_id } = place;
  const inFolder = `/projects/${encodeURIComponent(project_id)}/resources/${folder.split("/").map(encodeURIComponent).join("/")}`;
  return (
    <Fact label={files.length > 0 ? `Files ${files.length}` : "Files"} sub={files.length === 0 && "Files that are attached below are listed here."}>
      {files.length > 0 && (
        <span className="grid grid-cols-[minmax(0,1fr)] justify-items-start gap-1">
          {files.slice(0, FEW).map((f) => <OneFile key={f.resource_id} file={f} />)}
          <Button asChild variant="link" size="sm" className="px-0"><a href={inBase(inFolder)} onClick={openHere(() => onNavigate(inFolder))}><FolderOpen aria-hidden />{files.length > FEW ? `All ${files.length} in Resources` : "Open in Resources"}</a></Button>
        </span>
      )}
    </Fact>
  );
}

/** A file of a discussion, which opens in a tab of its own. */
export function OneFile({ file: f }: { file: Pick<PageFile, "resource_id" | "name"> }) {
  return (
    <a href={inBase(`/resources/${encodeURIComponent(f.resource_id)}`)} target="_blank" rel="noopener" className="flex max-w-full min-w-0 items-center gap-1.5 rounded-sm text-link outline-none hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring max-md:min-h-11">
      <FilePicture name={f.name} className="size-5" /><FileName name={f.name} />
    </a>
  );
}

const PICTURES = 5;

/** Who is told of new comments, and whether the reader is. */
export function FollowingFact({ page, fact: Fact, closed = false }: PartProps & { /** Nothing can be changed here now. */ closed?: boolean }) {
  const { data } = useFollowing(page);
  const follow = useFollow(page);
  const names = useNames(data?.people ?? []);
  if (!data) return null;
  const { people, following } = data;
  const nameOf = (email: string) => names[email.toLowerCase()] || sayAddress(email);
  const change = () => follow.mutate(!following, { onError: (e) => toast({ text: `It was not changed: ${whyNot(e)}` }) });
  return (
    <Fact label={`Following ${people.length}`} sub={following ? "You are told about new comments." : "You are told only when someone names you."}>
      <span className="flex flex-wrap items-center gap-1">
        {people.length > 0 && (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button type="button" variant="ghost" size="sm" className="px-1">
                <span className="sr-only">See who follows</span>
                <span aria-hidden className="flex items-center gap-0.5">
                  {people.slice(0, PICTURES).map((p) => <PersonPicture key={p} name={names[p.toLowerCase()]} email={p} />)}
                  {people.length > PICTURES && <span className="text-xs">+{people.length - PICTURES}</span>}
                </span>
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="start" className="w-68">
              <DropdownMenuLabel>Who follows</DropdownMenuLabel>
              <Scrolls label="Who follows" className="max-h-64 px-2 pb-1">
                <ul className="grid gap-1.5">{people.map((p) => <li key={p} className="flex min-w-0 items-center gap-2"><PersonPicture name={names[p.toLowerCase()]} email={p} /><span className="truncate"><bdi>{nameOf(p)}</bdi></span></li>)}</ul>
              </Scrolls>
            </DropdownMenuContent>
          </DropdownMenu>
        )}
        {!closed && <Button type="button" variant="link" size="sm" className="px-1" disabled={follow.isPending} onClick={change}>{following ? "Stop following" : "Follow"}</Button>}
      </span>
    </Fact>
  );
}
