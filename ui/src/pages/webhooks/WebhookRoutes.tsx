import { AddSource, EditSource } from "./editor/SourceEditor";
import { SourcePage } from "./source/SourcePage";
import { WebhooksPage } from "./WebhooksPage";
import { PAGE } from "./words";

interface Props {
  route: string;
  currentPath: string;
  onNavigate: (path: string, opts?: { replace?: boolean }) => void;
}

const ONE = /^\/admin\/webhooks\/([^/]+)(?:\/(edit))?$/;

/** The addresses under Webhooks: the page with its parts, one source, and the editor. */
export function WebhookRoutes({ route, currentPath, onNavigate }: Props) {
  if (route === PAGE) return <WebhooksPage currentPath={currentPath} onNavigate={onNavigate} />;
  const [, part, edit] = ONE.exec(route) ?? [];
  if (!part) return null; // The frame says that there is no such page.
  if (part === "new") return <AddSource currentPath={currentPath} onNavigate={onNavigate} />;
  const name = decodeURIComponent(part);
  if (edit) return <EditSource key={name} name={name} currentPath={currentPath} onNavigate={onNavigate} />;
  return <SourcePage key={name} name={name} onNavigate={onNavigate} />;
}
