import { Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useBranding } from "@/api/portal/hooks";
import { ErrorBoundary } from "@/components/ErrorBoundary";
import { useIsMobile } from "@/hooks/useIsMobile";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { usePortalFavicon } from "@/hooks/usePortalFavicon";
import { askToLeave } from "@/lib/navigationGuard";
import { OwnHeading } from "@/lib/pageHeading";
import { portalSectionVisible } from "@/lib/portalAccess";
import { isAdminRoute, isKnownRoute } from "@/lib/portalRoutes";
import { cn } from "@/lib/utils";
import { useAuthStore } from "@/stores/auth";
import { useAddress } from "./address";
import { AdminPages } from "./AdminPages";
import { FindBox, onMac } from "./find/FindBox";
import { PhoneFind } from "./find/PhoneFind";
import { Toasts } from "@/components/ui/toast";
import { LeaveQuestion } from "./LeaveQuestion";
import { useBar } from "./nav/bar";
import { isNavActive, portalNavItems, type PortalSection } from "./nav/navItems";
import { AdminPanel, FavoritesPanel, panelOf, SectionsPanel } from "./nav/panels";
import { PhoneBar, Rail, type PanelName } from "./nav/Rail";
import { useRemembered } from "./nav/remembered";
import { DockedPanel, FloatingPanel } from "./nav/SidePanel";
import { useNavBadges } from "./nav/useNavBadges";
import { BuildNotice, OfflineNotice } from "./Notices";
import { PageArea } from "./PageArea";
import { PageHeading, useAbout } from "./PageHeading";
import { PageFailed, PageLoading } from "./PageStates";
import { ofOneThing, titleOf } from "./pageTitles";
import { PortalPages } from "./PortalPages";
import { AdminOnlyNotice, PageNotFound } from "./RouteFallbacks";
import { SectionGate } from "./SectionGate";
import { TopBar } from "./TopBar";
import { usePanel } from "./usePanel";

/** The section a route is in, or administration for those who have it. */
function sectionOf(route: string, sections: PortalSection[], isAdmin: boolean): string | undefined {
  if (isAdminRoute(route)) return isAdmin ? "/admin" : undefined;
  return sections.find((s) => isNavActive(s.path, route))?.path;
}

const PANEL_NAMES = { favorites: "Favorites", all: "All sections", admin: "Administration" } as const;

function panelTitle(name: PanelName, section: string | undefined): string {
  if (name !== "here") return PANEL_NAMES[name];
  return section === "/admin" ? "Administration" : (portalNavItems.find((s) => s.path === section)?.label ?? "");
}

/** What stands in a panel, whether it is a column or over the page. */
function PanelBody({ name, section, ...p }: { name: PanelName; section: string | undefined } & React.ComponentProps<typeof SectionsPanel>) {
  if (name === "favorites") return <FavoritesPanel at={p.at} onGo={p.onGo} />;
  if (name === "all") return <SectionsPanel {...p} />;
  if (name === "admin") return <AdminPanel at={p.at} onGo={p.onGo} />;
  const Here = panelOf(section)?.Panel;
  return Here && <Here at={p.at} onGo={p.onGo} />;
}

/** The columns of the frame: the bar, the panel when it stands beside it, the page. */
function columns(bare: boolean, docked: boolean): string {
  if (docked) return bare ? "md:grid-cols-[52px_240px_minmax(0,1fr)]" : "md:grid-cols-[84px_240px_minmax(0,1fr)]";
  return bare ? "md:grid-cols-[52px_minmax(0,1fr)]" : "md:grid-cols-[84px_minmax(0,1fr)]";
}

/** ⌘K, or Ctrl K, goes to the search field from anywhere but an open window. */
function useSearchShortcut(go: () => void) {
  const run = useRef(go);
  run.current = go;
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const held = onMac() ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey;
      if (!held || e.shiftKey || e.altKey || e.key.toLowerCase() !== "k" || e.defaultPrevented) return;
      if (document.querySelector('[role="dialog"][data-state="open"], [role="alertdialog"][data-state="open"]')) return;
      e.preventDefault();
      run.current();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
}

/** A page opened from the frame starts at its top, with its name read out. */
function useArrival(route: string) {
  const main = useRef<HTMLDivElement>(null);
  const was = useRef(route);
  useEffect(() => {
    if (was.current === route) return;
    was.current = route;
    // Only when the press that led here is gone, so typing is never interrupted.
    if (document.activeElement === document.body) main.current?.focus({ preventScroll: true });
  }, [route]);
  return main;
}

/** The frame around every page: the bar on top, the bar on the left, the panel beside it, and what a phone gets instead (#3290). */
export function AppShell() {
  const { currentPath, route, redirecting, navigate, goBack } = useAddress();
  const isAdmin = useAuthStore((s) => s.isAdmin());
  const logout = useAuthStore((s) => s.logout);
  const portal = usePortalAccess();
  const phone = useIsMobile();
  usePortalFavicon();
  // Reads the deployment's reference scheme, which every reference the
  // portal copies or shows is written under (#2776).
  useBranding();

  const sections = useMemo(() => portalNavItems.filter((s) => portalSectionVisible(s.path, portal)), [portal]);
  const badges = useNavBadges(isAdmin, !portal.external);
  const bar = useBar();
  const [bare, setBare] = useRemembered("sidebar-collapsed", false);
  const section = sectionOf(route, sections, isAdmin);
  const panel = usePanel(route, section);
  const here = panelOf(section);
  const about = useAbout(route);
  const main = useArrival(route);

  const field = useRef<HTMLInputElement>(null);
  const [finding, setFinding] = useState(false);
  useSearchShortcut(() => (phone ? setFinding(true) : field.current?.focus()));

  const { close } = panel;
  const go = useCallback((path: string) => {
    close();
    navigate(path);
  }, [close, navigate]);
  const signOut = () => askToLeave(logout);

  const drawn = (name: PanelName) => (
    <PanelBody name={name} section={section} sections={sections} at={currentPath} badges={badges} bar={bar} phone={phone} isAdmin={isAdmin} onGo={go} onOpen={(p) => panel.step(p, "all")} />
  );
  const from = panel.from;

  return (
    // dvh, not vh: on a phone 100vh is the height with the browser's own
    // toolbars hidden, so the page's bottom sat under them (#2390). The side
    // insets keep the page off a landscape phone's notch (viewport-fit=cover).
    <div
      className={cn(
        "grid h-dvh grid-rows-[48px_minmax(0,1fr)] pr-[env(safe-area-inset-right)] pl-[env(safe-area-inset-left)] max-md:grid-cols-[minmax(0,1fr)] max-md:grid-rows-[48px_minmax(0,1fr)_auto]",
        columns(bare, panel.docked),
      )}
    >
      <a href="#page" className="absolute -top-16 left-2 z-50 rounded-md bg-primary px-3 py-2 text-primary-foreground focus:top-1.5 max-md:hidden" onClick={(e) => { e.preventDefault(); main.current?.focus(); }}>Go to the page</a>
      <TopBar search={phone ? undefined : <FindBox field={field} onGo={go} />} help={about} onGo={go} onSignOut={signOut} />
      {!phone && <Rail sections={sections} at={currentPath} badges={badges} isAdmin={isAdmin} open={panel.over} onOpen={panel.toggle} onGo={go} chosen={bar.paths} bare={bare} onBare={setBare} />}
      {panel.docked && <DockedPanel title={panelTitle("here", section)} onHide={panel.hide}>{drawn("here")}</DockedPanel>}
      <div ref={main} id="page" tabIndex={-1} className="flex min-h-0 min-w-0 flex-col overflow-hidden outline-none">
        <OfflineNotice />
        <BuildNotice />
        <Page currentPath={currentPath} route={route} redirecting={redirecting} navigate={navigate} goBack={goBack} beside={panel.hidden && here ? { label: here.button, onOpen: panel.show } : undefined} about={about} />
      </div>
      {phone && <PhoneBar sections={sections} at={currentPath} badges={badges} open={panel.over} onOpen={panel.toggle} onGo={go} onSearch={() => setFinding(true)} />}
      <FloatingPanel title={panel.over && panelTitle(panel.over, section)} wide={panel.over === "all"} bare={bare} onClose={close} onBack={from ? () => panel.step(from, null) : undefined}>
        {panel.over && drawn(panel.over)}
      </FloatingPanel>
      <PhoneFind open={phone && finding} onClose={() => setFinding(false)} onGo={go} />
      <LeaveQuestion />
      <Toasts />
    </div>
  );
}

/** The tab an address names in its hash. */
function tabOf(path: string): string | undefined {
  const at = path.indexOf("#");
  return at >= 0 ? path.slice(at + 1) : undefined;
}

/** Administration, for administrators. The server refuses everybody else too. */
function Administration(props: Omit<React.ComponentProps<typeof AdminPages>, "adminAssetId">) {
  const isAdmin = useAuthStore((s) => s.isAdmin());
  if (!isAdmin) return <AdminOnlyNotice />;
  return <AdminPages {...props} adminAssetId={props.route.match(/^\/admin\/assets\/(.+)$/)?.[1]} />;
}

type PageProps = Pick<ReturnType<typeof useAddress>, "currentPath" | "route" | "redirecting" | "navigate" | "goBack"> & {
  beside?: { label: string; onOpen: () => void };
  about: ReturnType<typeof useAbout>;
};

/** The page itself, or what stands in for it. */
function Page({ currentPath, route, redirecting, navigate, goBack, beside, about }: PageProps) {
  const isAdmin = useAuthStore((s) => s.isAdmin());
  const [ownHeading, setOwnHeading] = useState(false);
  const initialTab = tabOf(currentPath);
  const adminRoute = isAdminRoute(route);
  // A path that is being redirected is not a missing one, or somebody whose
  // link works would see a refusal for a moment. An unknown path under /admin
  // is not singled out for a non-admin, who gets the notice every path there
  // gets rather than a list of which administrator pages are real (#1359).
  const noAccess = adminRoute && !isAdmin;
  const notFound = !redirecting && !isKnownRoute(route) && !noAccess;
  const refused = notFound || noAccess;
  const title = ownHeading ? undefined : titleOf({ route, notFound, noAccess });
  return (
    <PageArea>
      <PageHeading title={title} quiet={refused || ofOneThing(route)} beside={beside} about={refused ? undefined : about} />
      {/* Both stay inside the page, so the frame is still there and works.
          Suspense holds the space while the page's code arrives; the boundary
          catches code that never does, or a page that fails while it is drawn,
          and is reset by going somewhere else. */}
      <ErrorBoundary resetKey={route} fallback={<PageFailed onHome={() => navigate("/")} />} reloadOnChunkError>
        <Suspense fallback={<PageLoading />}>
          <OwnHeading.Provider value={setOwnHeading}>
            {notFound && <PageNotFound route={route} onNavigate={navigate} />}
            <SectionGate route={route} adminRoute={adminRoute}>
              {adminRoute
                ? <Administration route={route} currentPath={currentPath} initialTab={initialTab} onNavigate={navigate} onBack={goBack} />
                : <PortalPages route={route} currentPath={currentPath} initialTab={initialTab} navigate={navigate} goBack={goBack} />}
            </SectionGate>
          </OwnHeading.Provider>
        </Suspense>
      </ErrorBoundary>
    </PageArea>
  );
}
