import { createContext, useContext, useMemo, type ComponentType } from "react";

import { useSettingSections, type ListedSection } from "@/api/admin/hooks/settingSections";
import { Button } from "@/components/ui/button";
import { lazyAdminPage } from "@/components/layout/lazyPage";
import { SettingsPage as Frame } from "@/components/ui/settings";
import { SettingsSection } from "@/components/ui/settings-section";
import { useOwnHeading } from "@/lib/pageHeading";
import type { SettingsGroupOf, SettingsItem } from "@/lib/settings";
import { SEARCH_WORDS } from "./searchWords";
import { GoContext } from "./section/go";
import { endOf, isSection, SECTION_GROUPS, sectionPath, type SectionId } from "./sectionList";

/** What the open section is called, for its title while its code is fetched. */
const Title = createContext("");

const SectionLoading = () => <SettingsSection title={useContext(Title)} load="loading" onSave={nothing}>{null}</SettingsSection>;
const nothing = () => Promise.resolve();

const section = (load: () => Promise<{ default: () => React.ReactNode }>): ComponentType => lazyAdminPage<(props: object) => React.ReactNode>(load, SectionLoading);

const alerts = {
  "run-failures": section(() => import("./alerts/RunFailures").then((m) => ({ default: m.RunFailures }))),
  "api-changes": section(() => import("./alerts/ApiChanges").then((m) => ({ default: m.ApiChanges }))),
  "general-feedback": section(() => import("./alerts/GeneralFeedback").then((m) => ({ default: m.GeneralFeedback }))),
  "platform-feedback": section(() => import("./alerts/PlatformFeedback").then((m) => ({ default: m.PlatformFeedback }))),
  "application-databases": section(() => import("./alerts/AppDatabases").then((m) => ({ default: m.AppDatabases }))),
  "approvals-queue": section(() => import("./alerts/queues").then((m) => ({ default: m.Approvals }))),
  "knowledge-review": section(() => import("./alerts/queues").then((m) => ({ default: m.KnowledgeReview }))),
  "connection-revocations": section(() => import("./alerts/Revocations").then((m) => ({ default: m.Revocations }))),
  storage: section(() => import("./alerts/Storage").then((m) => ({ default: m.Storage }))),
  webhooks: section(() => import("./alerts/Webhooks").then((m) => ({ default: m.Webhooks }))),
};

const delivery = {
  email: section(() => import("./delivery/Email").then((m) => ({ default: m.Email }))),
  channels: section(() => import("./delivery/Channels").then((m) => ({ default: m.Channels }))),
};

const content = {
  maps: section(() => import("./content/Maps").then((m) => ({ default: m.Maps }))),
  sites: section(() => import("./content/Sites").then((m) => ({ default: m.Sites }))),
  "embed-hosts": section(() => import("./content/EmbedHosts").then((m) => ({ default: m.EmbedHosts }))),
  attributes: section(() => import("./attributeGroups/Attributes").then((m) => ({ default: m.Attributes }))),
  logs: section(() => import("./logs/Logs").then((m) => ({ default: m.Logs }))),
  resources: section(() => import("./content/Resources").then((m) => ({ default: m.Resources }))),
};

const platform = {
  "bot-checks": section(() => import("./botChecks/BotChecks").then((m) => ({ default: m.BotChecks }))),
  integrations: section(() => import("./deployment/Integrations").then((m) => ({ default: m.Integrations }))),
  references: section(() => import("./deployment/References").then((m) => ({ default: m.References }))),
  "file-scanner": section(() => import("./deployment/FileScanner").then((m) => ({ default: m.FileScanner }))),
  "refused-addresses": section(() => import("./deployment/RefusedAddresses").then((m) => ({ default: m.RefusedAddresses }))),
  personas: section(() => import("./access/Personas").then((m) => ({ default: m.Personas }))),
  "access-requests": section(() => import("./access/AccessRequests").then((m) => ({ default: m.AccessRequests }))),
  "draft-limits": section(() => import("./access/DraftLimits").then((m) => ({ default: m.DraftLimits }))),
};

const SECTIONS: Record<SectionId, ComponentType> = { ...delivery, ...alerts, ...content, ...platform };

const LABELS: Record<string, string> = Object.assign({}, ...SECTION_GROUPS.map((g) => g.sections));

/** The list of sections, with what is wrong in each now. */
function groupsOf(listed: ListedSection[] | undefined): SettingsGroupOf[] {
  const trouble = new Map(listed?.map((s) => [s.id, s.attention]));
  return SECTION_GROUPS.map(({ title, sections }) => ({
    title,
    items: Object.entries(sections).map(([id, label]): SettingsItem => {
      const { words, settings } = SEARCH_WORDS[id as SectionId];
      return { id, label, words, settings, trouble: trouble.get(id) };
    }),
  }));
}

/**
 * Settings: every section in one list that can be searched for one setting,
 * and the one that is open (#3502).
 */
export function SettingsPage({ route, onNavigate }: { route: string; onNavigate: (path: string, opts?: { replace?: boolean }) => void }) {
  const { data } = useSettingSections();
  const groups = useMemo(() => groupsOf(data?.sections), [data]);
  const end = endOf(route);
  const current = end || "email";
  // One setting that a link leads to (#3640). Its name leaves the address on arrival, so that the same link leads there again.
  const wanted = decodeURIComponent(route.split("#")[1] ?? "");
  const Open = isSection(current) ? SECTIONS[current] : undefined;
  return (
    <GoContext.Provider value={onNavigate}>
      <Frame groups={groups} current={current} onGo={(id) => onNavigate(sectionPath(id))} wanted={wanted} onArrived={() => onNavigate(sectionPath(current), { replace: true })}>
        {/* A key, so that nothing typed in one section is seen in the next. */}
        {Open ? <Title.Provider key={current} value={LABELS[current] ?? ""}><Open /></Title.Provider> : <NoSection end={end} onEmail={() => onNavigate(sectionPath("email"))} />}
      </Frame>
    </GoContext.Provider>
  );
}

function NoSection({ end, onEmail }: { end: string; onEmail: () => void }) {
  useOwnHeading();
  return (
    <div className="grid justify-items-start gap-3">
      <h1 data-settings-title tabIndex={-1} className="text-lg font-semibold outline-none">This settings page does not exist</h1>
      <p className="text-muted-foreground wrap-anywhere">No settings are called “{end}”. The page may have been renamed.</p>
      <Button type="button" onClick={onEmail}>Open Email</Button>
    </div>
  );
}
