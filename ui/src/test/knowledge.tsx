import { Suspense } from "react";
import type { HttpHandler } from "msw";

import { inApp } from "@/lib/inApp";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { KnowledgeRoutes } from "@/pages/knowledge/KnowledgeRoutes";
import { renderAt, serve } from "./serve";

/** Opens an address of the Knowledge section, answered from these handlers. */
export function openKnowledge(address: string, ...handlers: HttpHandler[]) {
  const sent = serve(...handlers, ...sharedHandlers);
  renderAt(address, ({ currentPath, onNavigate }) => {
    const path = inApp(currentPath);
    return (
      <Suspense>
        <KnowledgeRoutes route={path.split(/[?#]/)[0]!} currentPath={path} onNavigate={onNavigate} />
      </Suspense>
    );
  });
  return sent;
}
