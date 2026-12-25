import type { ReactNode } from "react";

import { lazyPage } from "@/components/layout/lazyPage";
import { PromptsPage } from "./list/PromptsPage";
import type { Home, Navigate } from "./parts/words";

const PromptPage = lazyPage(() => import("./page/PromptPage").then((m) => ({ default: m.PromptPage })));
const PromptForm = lazyPage(() => import("./edit/PromptForm").then((m) => ({ default: m.PromptForm })));
const AdminPrompts = lazyPage(() => import("./admin/AdminPrompts").then((m) => ({ default: m.AdminPrompts })));

const ONE = /^\/([^/]+)(\/edit)?$/;

interface Props {
  route: string;
  currentPath: string;
  onNavigate: Navigate;
}

/** The addresses under a list of prompts: the list, a new one, one prompt, and changing it. */
function Under({ route, home, list, onNavigate }: Props & { home: Home; list: ReactNode }) {
  const [, name, edit] = ONE.exec(route.slice(home.length)) ?? [];
  if (!name) return list;
  if (name === "new") return <PromptForm key="new" home={home} onNavigate={onNavigate} />;
  const id = decodeURIComponent(name);
  return edit ? <PromptForm key={id} id={id} home={home} onNavigate={onNavigate} /> : <PromptPage key={id} id={id} home={home} onNavigate={onNavigate} />;
}

export const PromptRoutes = (at: Props) => <Under {...at} home="/prompts" list={<PromptsPage currentPath={at.currentPath} onNavigate={at.onNavigate} />} />;

export const AdminPromptRoutes = (at: Props) => <Under {...at} home="/admin/prompts" list={<AdminPrompts currentPath={at.currentPath} onNavigate={at.onNavigate} />} />;
