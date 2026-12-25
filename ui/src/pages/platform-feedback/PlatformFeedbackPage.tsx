import { Server, Settings } from "lucide-react";

import { useWeek, type FeedbackWeek } from "@/api/admin/hooks/platformFeedback";
import { PageHeader } from "@/components/patterns/PageHeader";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Note, Say } from "@/components/ui/say";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { sayCount } from "@/lib/values";
import { AskedTab } from "./AskedTab";
import { PostPage } from "./PostPage";
import { PostsTab } from "./PostsTab";
import { ASKED, BASE, LISTS, SETTINGS, type Go } from "./words";

interface Props {
  route: string;
  currentPath: string;
  onNavigate: Go;
}

const TABS = [LISTS.blocked.path, LISTS.improvement.path, ASKED];

const withCount = (name: string, n?: number) => (n === undefined ? name : `${name} ${sayCount(n)}`);

function Parts({ at, week, go }: { at: string; week?: FeedbackWeek; go: Go }) {
  return (
    <Tabs value={at} onValueChange={(path) => go(path)} activationMode="manual">
      <TabsList aria-label="Parts of Platform feedback">
        <TabsTrigger value={LISTS.blocked.path}>{withCount(LISTS.blocked.name, week?.open.blocked)}</TabsTrigger>
        <TabsTrigger value={LISTS.improvement.path}>{withCount(LISTS.improvement.name, week?.open.improvement)}</TabsTrigger>
        <TabsTrigger value={ASKED}>How often asked</TabsTrigger>
      </TabsList>
    </Tabs>
  );
}

/** What AI agents report about the platform itself, and how often they are asked to (#3498 to #3500). */
function Lists({ route, currentPath, onNavigate }: Props) {
  const { data: week } = useWeek();
  if (week && !week.recorded) {
    return (
      <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
        <PageHeader title="Platform feedback" />
        <Card className="px-5 py-0"><Say icon={Server} title="Agents cannot report anything on this server">It has no database to keep the posts in.</Say></Card>
      </div>
    );
  }
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
      <PageHeader title="Platform feedback" actions={<Button type="button" variant="outline" onClick={() => onNavigate(SETTINGS)}><Settings aria-hidden />Settings</Button>} />
      <Parts at={route} week={week} go={onNavigate} />
      {week && !week.enabled && (
        <Note tone="warn" title="Platform feedback is turned off">
          Agents are not told about it, and cannot report anything.
          <div className="mt-2"><Button type="button" variant="outline" onClick={() => onNavigate(SETTINGS)}>Turn it on in Settings</Button></div>
        </Note>
      )}
      {route === ASKED
        ? <AskedTab currentPath={currentPath} onNavigate={onNavigate} />
        : <PostsTab key={route} kind={route === BASE ? "blocked" : "improvement"} week={week} currentPath={currentPath} onNavigate={onNavigate} />}
    </div>
  );
}

function decoded(text: string) {
  try {
    return decodeURIComponent(text);
  } catch {
    return text;
  }
}

/** The lists of Platform feedback, or one post of them. */
export function PlatformFeedbackPage(props: Props) {
  if (TABS.includes(props.route)) return <Lists {...props} />;
  const id = decoded(props.route.slice(BASE.length + 1));
  return <PostPage key={id} id={id} currentPath={props.currentPath} onNavigate={props.onNavigate} />;
}
