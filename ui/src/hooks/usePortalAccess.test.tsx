import { describe, it, expect, afterEach } from "vitest";
import { renderHook, screen } from "@testing-library/react";
import { useAuthStore } from "@/stores/auth";
import { FULL_PORTAL, portalSectionOf, portalSectionVisible } from "@/lib/portalAccess";
import { SectionHiddenNotice } from "@/components/layout/RouteFallbacks";
import { SectionGate } from "@/components/layout/SectionGate";
import { renderWithQuery as render } from "@/test/serve";
import { usePortalAccess } from "./usePortalAccess";

// The caller's portal permissions as the pages read them (#2225).

afterEach(() => useAuthStore.setState({ user: null }));

function signIn(portal?: Record<string, unknown>) {
  useAuthStore.setState({
    user: {
      user_id: "u1",
      email: "a@example.com",
      roles: [],
      is_admin: false,
      portal,
    } as never,
  });
}

describe("usePortalAccess", () => {
  it("is every area at its highest level when /me sent no block, and the later settings unset", () => {
    signIn(undefined);
    const { result } = renderHook(() => usePortalAccess());
    expect(result.current).toEqual({ ...FULL_PORTAL, history: false, external_files: "none", verify_assets: false });
  });

  it("takes each area /me sent and fills the rest", () => {
    signIn({ assets: "shared", automations: false, external: true });
    const { result } = renderHook(() => usePortalAccess());
    expect(result.current.assets).toBe("shared");
    expect(result.current.automations).toBe(false);
    expect(result.current.external).toBe(true);
    expect(result.current.prompts).toBe(true);
  });

  it("returns the same object across renders while the block is unchanged", () => {
    signIn({ assets: "shared" });
    const { result, rerender } = renderHook(() => usePortalAccess());
    const first = result.current;
    rerender();
    expect(result.current).toBe(first);
  });
});

describe("who has the page Chat", () => {
  it("is everyone with feedback who is not of an external persona", () => {
    expect(portalSectionOf("/chat/cht_1")).toBe("/chat");
    expect(portalSectionVisible("/chat", FULL_PORTAL)).toBe(true);
    expect(portalSectionVisible("/chat", { ...FULL_PORTAL, feedback: false })).toBe(false);
    expect(portalSectionVisible("/chat", { ...FULL_PORTAL, external: true })).toBe(false);
  });
});

describe("SectionHiddenNotice", () => {
  it("names the section the persona does not include", () => {
    render(<SectionHiddenNotice section="Automations" path="/automations" />);
    expect(screen.getByText(/This section is not included in your permissions/)).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "You do not have access to Automations" }),
    ).toBeInTheDocument();
  });
});

describe("SectionGate", () => {
  it("renders the pages of a section the persona includes", () => {
    signIn({ automations: true });
    render(
      <SectionGate route="/automations/s1" adminRoute={false}>
        <p>the pages</p>
      </SectionGate>,
    );
    expect(screen.getByText("the pages")).toBeInTheDocument();
  });

  it("renders the notice, named by the navigation label, for one it does not", () => {
    signIn({ automations: false });
    render(
      <SectionGate route="/automations/s1" adminRoute={false}>
        <p>the pages</p>
      </SectionGate>,
    );
    expect(screen.queryByText("the pages")).not.toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "You do not have access to Automations" })).toBeInTheDocument();
  });

  it("leaves an administrator route and a route no area governs alone", () => {
    signIn({ automations: false, prompts: false });
    render(
      <>
        <SectionGate route="/automations" adminRoute>
          <p>admin pages</p>
        </SectionGate>
        <SectionGate route="/" adminRoute={false}>
          <p>assets</p>
        </SectionGate>
      </>,
    );
    expect(screen.getByText("admin pages")).toBeInTheDocument();
    expect(screen.getByText("assets")).toBeInTheDocument();
  });

  it("opens the Inbox to every persona, and one approval request to the people it names (#2907)", () => {
    signIn({ automations: false, feedback: false });
    render(
      <>
        <SectionGate route="/feedback" adminRoute={false}>
          <p>the inbox</p>
        </SectionGate>
        <SectionGate route="/approvals/apr_1" adminRoute={false}>
          <p>one request</p>
        </SectionGate>
        <SectionGate route="/approvals" adminRoute={false}>
          <p>the queue</p>
        </SectionGate>
      </>,
    );
    expect(screen.getByText("the inbox")).toBeInTheDocument();
    expect(screen.getByText("one request")).toBeInTheDocument();
    expect(screen.queryByText("the queue")).not.toBeInTheDocument();
  });
});
