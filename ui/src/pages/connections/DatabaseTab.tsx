import { lazy, Suspense } from "react";

import type { ListedConnection } from "@/api/admin/hooks/connectionList";
import { Loading } from "@/components/ui/say";

// The parts of an application database's page. Each is loaded when it is opened.

const PARTS = {
  health: lazy(() => import("@/pages/app-database/Health").then((m) => ({ default: m.Health }))),
  migrations: lazy(() => import("@/pages/app-database/Migrations").then((m) => ({ default: m.Migrations }))),
  maintenance: lazy(() => import("@/pages/app-database/Maintenance").then((m) => ({ default: m.Maintenance }))),
  console: lazy(() => import("@/pages/app-database/Console").then((m) => ({ default: m.Console }))),
};

export type DatabasePart = keyof typeof PARTS;

interface Props {
  connection: ListedConnection;
  part: DatabasePart;
  currentPath: string;
  go: (path: string, opts?: { replace?: boolean }) => void;
}

export function DatabaseTab({ connection, part, currentPath, go }: Props) {
  const Part = PARTS[part];
  const [path = "", search = ""] = currentPath.split(/\?|#/);
  const asked = new URLSearchParams(search);
  const onAsk = (change: Record<string, string | undefined>) => {
    const next = new URLSearchParams(search);
    for (const [key, value] of Object.entries(change)) {
      if (value === undefined) next.delete(key);
      else next.set(key, value);
    }
    go(`${path}${next.size ? `?${next}` : ""}`, { replace: true });
  };
  return <Suspense key={part} fallback={<Loading />}><Part connection={connection} go={go} asked={asked} onAsk={onAsk} /></Suspense>;
}
