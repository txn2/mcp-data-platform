import { lazy, Suspense, type ComponentType } from "react";

import { AddToProjectDialog } from "@/components/projects/AddToProjectDialog";
import { DeleteApplication } from "../forms/DeleteApplication";
import { EditSheet } from "../forms/EditSheet";
import { ExportSheet } from "../forms/ExportSheet";
import { RenameSheet } from "../forms/RenameSheet";
import { AddEnvironmentSheet } from "../environments/AddEnvironmentSheet";
import { EnvironmentSettingsSheet } from "../environments/EnvironmentSettingsSheet";
import { EnvironmentList } from "../environments/EnvironmentList";
import { OwnTables, RemoveEnvironment } from "../environments/EnvironmentQuestions";
import { PromoteSheet } from "../moves/PromoteSheet";
import { ReleaseSheet } from "../moves/ReleaseSheet";
import { RollbackSheet } from "../moves/RollbackSheet";
import { RemoveSignIn } from "../signin/RemoveSignIn";
import { SignedInPeople } from "../signin/SignedInPeople";
import { SignInSheet } from "../signin/SignInSheet";
import type { AppPage, Ask } from "./asks";

// It compares files, so it brings the drawing of differences along.
const PrepareSheet = lazy(() => import("../prepare/PrepareSheet").then((m) => ({ default: m.PrepareSheet })));

type Of<K extends Ask["is"]> = Extract<Ask, { is: K }>;
type Shown = AppPage & { onClose: () => void };

const PLAIN: Partial<Record<Ask["is"], ComponentType<Shown>>> = { release: ReleaseSheet, edit: EditSheet, rename: RenameSheet, delete: DeleteApplication, "add-environment": AddEnvironmentSheet };
const IN_ENVIRONMENT: Partial<Record<Ask["is"], ComponentType<Shown & { environment: string }>>> = {
  settings: EnvironmentSettingsSheet, "remove-environment": RemoveEnvironment, "own-tables": OwnTables, "sign-in": SignInSheet, "no-sign-in": RemoveSignIn, people: SignedInPeople,
};

/** The window or question that is open over the page. */
export function Asked({ asked, ...props }: Shown & { asked: Ask }) {
  const { application } = props.detail;
  const Plain = PLAIN[asked.is];
  if (Plain) return <Plain {...props} />;
  const { environment = "" } = asked as { environment?: string };
  const There = IN_ENVIRONMENT[asked.is];
  if (There) return <There key={environment} {...props} environment={environment} />;
  switch (asked.is) {
    case "project": return <AddToProjectDialog kind="application" items={[{ id: application.name, name: application.name }]} onClose={props.onClose} onNavigate={props.go} />;
    case "prepare": return <Suspense fallback={null}><PrepareSheet {...props} /></Suspense>;
    case "promote": return <PromoteSheet key={`${asked.from}-${asked.release}`} {...props} from={asked.from} release={asked.release} />;
    case "rollback": return <RollbackSheet key={`${environment}-${asked.to}`} {...props} environment={environment} to={(asked as Of<"rollback">).to} />;
    case "export": return <ExportSheet {...props} release={asked.release} />;
    default: return <EnvironmentList {...props} environment={environment} what={asked.is as "endpoints" | "automations"} />;
  }
}
