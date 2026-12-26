import type { ReactNode } from "react";

import { PageHeader } from "@/components/patterns/PageHeader";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { CallsList } from "../calls/CallsList";
import { CallPage } from "../calls/page/CallPage";
import { SessionsList } from "../sessions/SessionsList";
import { SessionPage } from "../sessions/page/SessionPage";
import { Overview } from "./Overview";
import { ACTIVITY_ROUTE, MY_CALLS_ROUTE, MY_SESSIONS_ROUTE, myCallIdFrom, mySessionIdFrom } from "./routes";

type Navigate = (path: string, opts?: { replace?: boolean }) => void;

const TABS = [
  { path: ACTIVITY_ROUTE, label: "Overview" },
  { path: MY_SESSIONS_ROUTE, label: "Sessions" },
  { path: MY_CALLS_ROUTE, label: "Calls" },
];

/** The reader's own activity: the numbers, the sessions and calls they are made of, and one of either. Each is an address of its own. */
export function ActivityRoutes({ route, currentPath, onNavigate }: { route: string; currentPath: string; onNavigate: Navigate }) {
  const session = mySessionIdFrom(route);
  if (session) return <SessionPage key={session} all={false} id={session} currentPath={currentPath} onNavigate={onNavigate} />;
  const call = myCallIdFrom(route);
  if (call) return <CallPage all={false} id={call} onNavigate={onNavigate} />;
  const at = { currentPath, onNavigate };
  if (route === MY_SESSIONS_ROUTE) return <Part path={route} onNavigate={onNavigate}><SessionsList {...at} /></Part>;
  if (route === MY_CALLS_ROUTE) return <Part path={route} onNavigate={onNavigate}><CallsList {...at} /></Part>;
  return route === ACTIVITY_ROUTE ? <Part path={route} onNavigate={onNavigate}><Overview {...at} /></Part> : null;
}

function Part({ path, onNavigate, children }: { path: string; onNavigate: Navigate; children: ReactNode }) {
  return (
    <>
      <PageHeader title="Activity" />
      <Tabs value={path} onValueChange={onNavigate} className="gap-3">
        <TabsList aria-label="Parts of Activity">
          {TABS.map((t) => <TabsTrigger key={t.path} value={t.path}>{t.label}</TabsTrigger>)}
        </TabsList>
        <TabsContent value={path}>{children}</TabsContent>
      </Tabs>
    </>
  );
}
