import type { ReactNode } from "react";

import { SectionFrame } from "@/components/patterns/SectionFrame";
import { useAuthStore } from "@/stores/auth";
import { baseOf } from "../routes";
import type { Navigate } from "../words";
import { automationsParts, type ListId } from "./automationsParts";

/** The title and the one row of tabs of every list of the section. The last two lists are for administrators. */
export function AutomationsFrame({ at, currentPath, ...rest }: {
  at: ListId;
  currentPath: string;
  /** What the list is for, where that depends on what it shows. */
  about?: string;
  onNavigate: Navigate;
  children: ReactNode;
}) {
  const admin = useAuthStore((s) => s.isAdmin());
  return <SectionFrame title="Automations" parts={automationsParts(baseOf(currentPath), admin)} open={at} {...rest} />;
}
