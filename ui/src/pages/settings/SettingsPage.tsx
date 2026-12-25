import { lazy, Suspense, useMemo, type ComponentType, type LazyExoticComponent } from "react";

import { useSettingSections, type ListedSection } from "@/api/admin/hooks/settingSections";
import { Button } from "@/components/ui/button";
import { Loading } from "@/components/ui/say";
import { SettingsPage as Frame } from "@/components/ui/settings";
import { useOwnHeading } from "@/lib/pageHeading";
import type { SettingsGroupOf, SettingsItem } from "@/lib/settings";
import { SEARCH_WORDS } from "./searchWords";
import { GoContext } from "./section/go";
import { PLACES } from "./section/places";
import { endOf, isSection, SECTION_GROUPS, sectionPath, type SectionId } from "./sectionList";

const alerts = {
  "run-failures": lazy(() => import("./alerts/RunFailures").then((m) => ({ default: m.RunFailures }))),
  "api-changes": lazy(() => import("./alerts/ApiChanges").then((m) => ({ default: m.ApiChanges }))),
  "general-feedback": lazy(() => import("./alerts/GeneralFeedback").then((m) => ({ default: m.GeneralFeedback }))),
  "platform-feedback": lazy(() => import("./alerts/PlatformFeedback").then((m) => ({ default: m.PlatformFeedback }))),
  "application-databases": lazy(() => import("./alerts/AppDatabases").then((m) => ({ default: m.AppDatabases }))),
  "approvals-queue": lazy(() => import("./alerts/queues").then((m) => ({ default: m.Approvals }))),
  "knowledge-review": lazy(() => import("./alerts/queues").then((m) => ({ default: m.KnowledgeReview }))),
  "connection-revocations": lazy(() => import("./alerts/Revocations").then((m) => ({ default: m.Revocations }))),
  storage: lazy(() => import("./alerts/Storage").then((m) => ({ default: m.Storage }))),
  webhooks: lazy(() => import("./alerts/Webhooks").then((m) => ({ default: m.Webhooks }))),
};

const delivery = {
  email: lazy(() => import("./delivery/Email").then((m) => ({ default: m.Email }))),
  channels: lazy(() => import("./delivery/Channels").then((m) => ({ default: m.Channels }))),
};

const content = {
  maps: lazy(() => import("./content/Maps").then((m) => ({ default: m.Maps }))),
  sites: lazy(() => import("./content/Sites").then((m) => ({ default: m.Sites }))),
  "embed-hosts": lazy(() => import("./content/EmbedHosts").then((m) => ({ default: m.EmbedHosts }))),
  attributes: lazy(() => import("./attributeGroups/Attributes").then((m) => ({ default: m.Attributes }))),
  resources: lazy(() => import("./content/Resources").then((m) => ({ default: m.Resources }))),
};

const platform = {
  "bot-checks": lazy(() => import("./botChecks/BotChecks").then((m) => ({ default: m.BotChecks }))),
  integrations: lazy(() => import("./deployment/Integrations").then((m) => ({ default: m.Integrations }))),
  references: lazy(() => import("./deployment/References").then((m) => ({ default: m.References }))),
  "file-scanner": lazy(() => import("./deployment/FileScanner").then((m) => ({ default: m.FileScanner }))),
  "refused-addresses": lazy(() => import("./deployment/RefusedAddresses").then((m) => ({ default: m.RefusedAddresses }))),
  personas: lazy(() => import("./access/Personas").then((m) => ({ default: m.Personas }))),
  "access-requests": lazy(() => import("./access/AccessRequests").then((m) => ({ default: m.AccessRequests }))),
  "draft-limits": lazy(() => import("./access/DraftLimits").then((m) => ({ default: m.DraftLimits }))),
};

const SECTIONS: Record<SectionId, LazyExoticComponent<ComponentType>> = { ...delivery, ...alerts, ...content, ...platform };

const HISTORY: SettingsItem = { id: "delivery-history", label: "Delivery history", elsewhere: true, words: "sent emails messages log dashboard" };

/** The list of sections, with what is wrong in each now. */
function groupsOf(listed: ListedSection[] | undefined): SettingsGroupOf[] {
  const trouble = new Map(listed?.map((s) => [s.id, s.attention]));
  return SECTION_GROUPS.map(({ title, sections }) => ({
    title,
    items: Object.entries(sections).flatMap(([id, label]) => {
      const { words, settings } = SEARCH_WORDS[id as SectionId];
      const item: SettingsItem = { id, label, words, settings, trouble: trouble.get(id) };
      return id === "channels" ? [item, HISTORY] : [item];
    }),
  }));
}

/**
 * Settings: every section in one list that can be searched for one setting,
 * and the one that is open (#3502).
 */
export function SettingsPage({ route, onNavigate }: { route: string; onNavigate: (path: string) => void }) {
  const { data } = useSettingSections();
  const groups = useMemo(() => groupsOf(data?.sections), [data]);
  const end = endOf(route);
  const current = end || "email";
  const Open = isSection(current) ? SECTIONS[current] : undefined;
  return (
    <GoContext.Provider value={onNavigate}>
      <Frame groups={groups} current={current} onGo={(id) => onNavigate(id === HISTORY.id ? PLACES.deliveryHistory : sectionPath(id))}>
        {/* A key, so that nothing typed in one section is seen in the next. */}
        {Open ? <Suspense key={current} fallback={<Loading />}><Open /></Suspense> : <NoSection end={end} onEmail={() => onNavigate(sectionPath("email"))} />}
      </Frame>
    </GoContext.Provider>
  );
}

function NoSection({ end, onEmail }: { end: string; onEmail: () => void }) {
  useOwnHeading();
  return (
    <div className="grid justify-items-start gap-3">
      <h1 data-settings-title tabIndex={-1} className="text-lg font-semibold outline-none">There is no section at this address</h1>
      <p className="text-muted-foreground wrap-anywhere">The address ends in {end}. The section may have had another name before.</p>
      <Button type="button" onClick={onEmail}>Open Email</Button>
    </div>
  );
}
