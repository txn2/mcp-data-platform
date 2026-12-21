import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { screen, fireEvent, cleanup, within } from "@testing-library/react";
import { renderWithQuery as render } from "@/test/applicationHarness";
import type {
  ScriptContract,
  ScriptRun,
  ScriptRunDetail,
} from "@/api/portal/hooks/scripts";
import type { ScriptVersion } from "@/api/admin/types";
import { ScriptDetailPage } from "./ScriptDetailPage";
import { formatWhen } from "./runFormat";

// The page composes four hooks over real child components, so every assertion
// here is what an owner actually reads on the page.
// The Flow tab (#1906) has its own tests; here it only has to mount.
// Vendor templates and library notices (#2880) answer empty here; their own
// tests cover them.
// The project tags and filter (#2990) read the caller's projects; none here.
vi.mock("@/api/portal/hooks/projects", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/portal/hooks/projects")>()),
  useProjects: () => ({ data: { projects: [] } }),
  useItemProjects: () => ({ data: { projects: [] } }),
  useItemsProjects: () => ({ data: {} }),
  useProjectCounts: () => ({ data: undefined }),
  useProjectKindItems: () => ({ data: [] }),
  useProjectKnowledge: () => ({ data: { pages: [] } }),
  useLinkToProject: () => ({ mutateAsync: vi.fn(), isPending: false }),
  useUnlinkItem: () => ({ mutate: vi.fn(), mutateAsync: vi.fn(), isPending: false }),
}));

vi.mock("@/api/portal/hooks/vendorTemplates", () => ({
  useVendorTemplates: () => ({ data: [] }),
  useVendorTemplate: () => ({ data: undefined, isLoading: true, isError: false }),
  useUseVendorTemplate: () => ({ mutateAsync: vi.fn(), isPending: false }),
  useVendorLibraries: () => ({ data: [] }),
}));

vi.mock("@/api/portal/hooks/scriptRuns", async (orig) => ({
  ...(await orig<typeof import("@/api/portal/hooks/scriptRuns")>()),
  useScriptRuns: () => ({ data: undefined }),
  useRecentScriptRuns: () => ({ data: undefined }),
}));
vi.mock("@/api/portal/hooks/scriptFlow", () => ({
  useScriptFlow: () => ({ isLoading: true }),
  useScriptRunFlow: () => ({ isLoading: false }),
}));

vi.mock("@/api/portal/hooks/scripts", () => ({
  useScriptContract: vi.fn(),
  usePortalScriptVersions: vi.fn(),
  useScriptRuns: vi.fn(),
  useScriptRun: vi.fn(),
  // The runs that have not ended (#1860); none unless a test says otherwise.
  useScriptLiveRuns: vi.fn(() => ({ data: { data: [], total: 0 }, isLoading: false, error: null })),
  // The source editor's and the run panel's hooks. Each has its own tests;
  // here they only have to answer, so the page composes with every section.
  useSaveScriptSource: vi.fn(),
  useValidateScriptSource: vi.fn(),
  useDryRunScript: vi.fn(),
  useScriptConnections: vi.fn(),
  useRunScript: vi.fn(),
  // The state card's hooks (#1537). The card has its own tests; here they only
  // have to answer, so the page composes with the section that carries state.
  useScriptState: vi.fn(),
  // The grants card (#1846) reads as "none kept" here; its own test covers it.
  useScriptGrants: vi.fn(() => ({ data: null, isLoading: false, error: null })),
  useAddScriptGrant: vi.fn(),
  useRemoveScriptGrant: vi.fn(),
  // The one-run-at-a-time checkbox (#1986); its own test covers it.
  useSetScriptExclusive: vi.fn(() => ({ mutate: vi.fn(), isPending: false })),
  // How its event runs stand (#2332); the webhook handler's test covers it.
  useScriptEventSummary: vi.fn(() => ({ data: undefined })),
  useSetScriptState: vi.fn(),
  useClearScriptState: vi.fn(),
  // The page size is the module's own constant, not a hook: the run history
  // states it when a result fills it.
  RUN_PAGE_SIZE: 25,
  // The run history's stop control (#1847), and the one predicate that says
  // a run is still in flight, which is a rule rather than a request.
  useCancelScriptRun: vi.fn(),
  useMarkRunLookedAt: () => ({ mutate: vi.fn(), reset: vi.fn(), isPending: false, isError: false }),
  isRunInFlight: (run?: { status: string }) => run?.status === "pending" || run?.status === "running",
}));

// The owner transfer's hook (#1404). The control has its own tests; here it
// only has to answer, so the page composes with the administrator's section.
vi.mock("@/api/portal/hooks/scriptOwner", () => ({
  useTransferScriptOwner: vi.fn(),
}));

// Removing the script (#1575) has its own tests; here the hook only has to
// answer, so the page composes with the section that offers the delete.
vi.mock("@/api/portal/hooks/scriptDelete", () => ({
  useDeleteScript: () => ({ mutateAsync: vi.fn(), isPending: false }),
}));

// Everything this script has produced (#1569) has its own tests; here it only
// has to answer, so the page renders without a query client. The fixture is one
// asset, which is what the section assertion below reads.
// The run's posts to channels (#1723) are covered in ScriptRunPosts.test.tsx;
// here a run posted nothing.
vi.mock("@/api/portal/hooks/channels", () => ({
  useRunPosts: () => ({ data: { posts: [] } }),
}));

vi.mock("@/api/portal/hooks/producers", () => ({
  useScriptProduced: () => ({
    data: {
      data: [
        {
          target_kind: "asset",
          target_id: "ast-001",
          name: "Q4 Revenue Dashboard",
          created: true,
          first_write_at: "2026-07-01T09:00:00Z",
          last_write_at: "2026-08-20T09:00:00Z",
          write_count: 41,
          last_version: 8,
        },
      ],
      total: 1,
    },
    isLoading: false,
    error: null,
  }),
}));

// The endpoint handler's writes (#2171, #2441); its own test covers them.
vi.mock("@/api/portal/hooks/scriptEndpoint", () => ({
  useSetScriptEndpoint: vi.fn(() => ({ mutate: vi.fn(), isPending: false, error: null })),
  useSetScriptEndpointEnabled: vi.fn(() => ({ mutate: vi.fn(), isPending: false, error: null })),
}));

// What starts the script (#2435): a schedule and a webhook source here.
// ScriptHandlers.test.tsx covers the section; here it only has to answer, so
// the page composes with it. The shape helpers stay the module's own.
vi.mock("@/api/portal/hooks/scriptHandlers", async (orig) => ({
  ...(await orig<typeof import("@/api/portal/hooks/scriptHandlers")>()),
  useScriptHandlers: vi.fn(),
  useSaveHandler: vi.fn(() => ({ mutate: vi.fn(), isPending: false, error: null })),
  useSetHandlerEnabled: vi.fn(() => ({ mutate: vi.fn(), isPending: false, error: null })),
  useDeleteHandler: vi.fn(() => ({ mutateAsync: vi.fn(), isPending: false })),
}));

// The transfer control offers the known-users directory as type-ahead. It has
// its own tests; here it only has to answer, so the page renders without a
// query client.
vi.mock("@/api/portal/hooks", () => ({
  useDirectoryUsers: () => ({ data: undefined }),
}));

// The transfer section is an administrator's, so the page reads the auth
// store. Drive is_admin per test.
vi.mock("@/stores/auth", () => ({
  useAuthStore: (selector: (s: { isAdmin: () => boolean }) => unknown) =>
    selector({ isAdmin: () => admin }),
}));

let admin = false;

import {
  useCancelScriptRun,
  useDryRunScript,
  useScriptContract,
  usePortalScriptVersions,
  useRunScript,
  useScriptConnections,
  useScriptRun,
  useScriptRuns,
  useSaveScriptSource,
  useScriptState,
  useSetScriptState,
  useClearScriptState,
  useValidateScriptSource,
} from "@/api/portal/hooks/scripts";
import { useTransferScriptOwner } from "@/api/portal/hooks/scriptOwner";
import { useScriptHandlers } from "@/api/portal/hooks/scriptHandlers";

const mockContract = vi.mocked(useScriptContract);
const mockTransfer = vi.mocked(useTransferScriptOwner);
const mockVersions = vi.mocked(usePortalScriptVersions);
const mockRuns = vi.mocked(useScriptRuns);
const mockRun = vi.mocked(useScriptRun);
const mockHandlers = vi.mocked(useScriptHandlers);
const mockSaveSource = vi.mocked(useSaveScriptSource);
const mockValidateSource = vi.mocked(useValidateScriptSource);
const mockDryRun = vi.mocked(useDryRunScript);
const mockConnections = vi.mocked(useScriptConnections);
const mockRunScript = vi.mocked(useRunScript);
const mockCancel = vi.mocked(useCancelScriptRun);
const mockState = vi.mocked(useScriptState);
const mockSetState = vi.mocked(useSetScriptState);
const mockClearState = vi.mocked(useClearScriptState);

const onBack = vi.fn();
const onNavigate = vi.fn();

function query<T>(data: T, extra: Record<string, unknown> = {}) {
  return { data, isLoading: false, error: null, ...extra } as never;
}

const contract: ScriptContract = {
  id: "script-001",
  name: "daily-sales-report",
  display_name: "Daily Sales Report",
  description: "Yesterday's sales by region.",
  owner_email: "sarah.chen@example.com",
  status: "active",
  enabled: true,
  params: [
    { name: "report_date", type: "date", description: "The business date.", required: true },
  ],
  version: 2,
  schedules: [
    {
      cron_spec: "0 7 * * 1-5",
      timezone: "America/Los_Angeles",
      enabled: true,
      next_run_at: "2026-08-15T14:00:00Z",
    },
  ],
};

const version: ScriptVersion = {
  id: "sver-001-v2",
  script_id: "script-001",
  version: 2,
  display_name: "Daily Sales Report",
  description: "Yesterday's sales by region.",
  source: 'rows = platform.query(connection="acme-warehouse", sql="SELECT 1")\n',
  author: "sarah.chen@example.com",
  author_roles: ["analyst"],
  status: "applied",
  created_at: "2026-07-14T09:00:00Z",
};

const runs: ScriptRun[] = [
  {
    id: "run-001",
    status: "succeeded",
    trigger: "schedule",
    version: 2,
    fire_time: "2026-08-14T07:00:00Z",
    finished_at: "2026-08-14T07:00:08Z",
    duration_ms: 8_420,
    output_count: 1,
  },
  {
    id: "run-002",
    status: "failed",
    trigger: "schedule",
    version: 2,
    fire_time: "2026-08-13T07:00:00Z",
    finished_at: "2026-08-13T07:00:03Z",
    duration_ms: 3_110,
    error: "platform.query: relation does not exist",
    output_count: 0,
  },
  {
    id: "run-003",
    status: "skipped_overlap",
    trigger: "schedule",
    version: 2,
    fire_time: "2026-08-12T07:00:00Z",
    duration_ms: 0,
    output_count: 0,
  },
];

const runDetail: ScriptRunDetail = {
  id: "run-001",
  script_id: "script-001",
  version: 2,
  status: "succeeded",
  trigger: "schedule",
  duration_ms: 8_420,
  output_count: 2,
  fire_time: "2026-08-14T07:00:00Z",
  scheduled_for: "2026-08-14T07:00:00Z",
  started_at: "2026-08-14T07:00:00Z",
  finished_at: "2026-08-14T07:00:08Z",
  params: { report_date: "2026-08-13" },
  log: "querying acme-warehouse\nwrote asset version 42\n",
  metrics: { steps: 1_284, duration_ms: 8_420, queries: 1, exports: 1 },
  outputs: [
    {
      name: "daily-sales",
      destination: "portal",
      asset_id: "asset-1",
      asset_version: 42,
      format: "csv",
      row_count: 1_420,
      bytes: 98_304,
    },
    {
      name: "daily-sales",
      destination: "acme-crm-drop",
      bucket: "acme-exports",
      key: "sales/daily.csv",
      format: "csv",
      row_count: 1_420,
      bytes: 98_304,
    },
  ],
  attempt: 1,
  created_at: "2026-08-14T07:00:00Z",
};

beforeEach(() => {
  vi.clearAllMocks();
  mockContract.mockReturnValue(query({ contract, owned: true }));
  mockVersions.mockReturnValue(query({ data: [version], total: 1 }));
  mockRuns.mockReturnValue(query({ data: runs, total: runs.length }));
  mockRun.mockReturnValue(query(runDetail));
  mockHandlers.mockReturnValue(
    query({
      handlers: [
        {
          handler: "sched-001",
          kind: "schedule",
          type: "schedule",
          name: "daily-sales-report",
          cron: "0 7 * * 1-5",
          timezone: "America/Los_Angeles",
          args: { report_date: "${fire_date}" },
          enabled: true,
          next_run_at: "2026-08-16T14:00:00Z",
          missed_fires: 0,
        },
        {
          handler: "wh-001",
          kind: "webhook",
          type: "webhook",
          name: "daily-sales-report",
          event_source: "shop-orders",
          enabled: true,
        },
      ],
      add: [
        { kind: "endpoint", allowed: false, reason: "An administrator adds an endpoint to a script that is not a form.", contract: "handle(req)" },
        { kind: "schedule", allowed: true, contract: "main()" },
        { kind: "webhook", allowed: true, contract: "main()" },
      ],
      sources: ["shop-orders"],
      max_per_kind: 20,
    }),
  );
  mockSaveSource.mockReturnValue({ mutate: vi.fn(), isPending: false } as never);
  mockValidateSource.mockReturnValue({ mutate: vi.fn(), isPending: false } as never);
  mockDryRun.mockReturnValue({ mutate: vi.fn(), isPending: false } as never);
  mockRunScript.mockReturnValue({ mutate: vi.fn(), isPending: false } as never);
  mockCancel.mockReturnValue({ mutate: vi.fn(), isPending: false, isSuccess: false, isError: false } as never);
  mockTransfer.mockReturnValue({ mutate: vi.fn(), isPending: false } as never);
  mockConnections.mockReturnValue(query(undefined));
  mockState.mockReturnValue(query({ state: { synced_through: "2026-08-13" }, revision: 41, run_id: "run-001" }));
  mockSetState.mockReturnValue({ mutate: vi.fn(), isPending: false } as never);
  mockClearState.mockReturnValue({ mutate: vi.fn(), isPending: false } as never);
});

afterEach(cleanup);

// openSource switches the code card to its Source tab. Flow opens first
// (#1906).
function openSource() {
  fireEvent.mouseDown(screen.getByRole("tab", { name: "Source" }));
}

function renderPage() {
  render(<ScriptDetailPage scriptId="script-001" onBack={onBack} onNavigate={onNavigate} />);
}

describe("ScriptDetailPage: the details", () => {
  it("states what will execute, on what schedule, and what it takes", () => {
    renderPage();
    expect(screen.getByText("Daily Sales Report")).toBeInTheDocument();
    // The badge is the run gate's answer: the latest saved version runs.
    expect(screen.getByText("Runs v2")).toBeInTheDocument();
    expect(screen.getByText("v2, the latest saved version")).toBeInTheDocument();
    // The cadence in words, as every other surface states it (#1407): the
    // expression is read and written in the schedule handler below. Scoped
    // to Details: the handler's row states the same cadence.
    const details = within(screen.getByRole("heading", { name: "Details" }).closest("div[data-slot=card]")!);
    expect(details.getByText("Every weekday at 7:00 AM, America/Los_Angeles")).toBeInTheDocument();
    // The parameters are read in the same section as the facts (#1406), not in
    // a card of their own below them. Scoped to that table: the schedule
    // handler below also names the parameter, because that is the box its
    // binding goes in.
    expect(details.getByText("report_date")).toBeInTheDocument();
    expect(details.getByText("required")).toBeInTheDocument();
    // The webhook source is a handler now (#2434), not a fact of its own.
    expect(details.queryByText("Events")).not.toBeInTheDocument();
  });

  // #2434: a script fires on several schedules. Details names each, and the
  // next run is the soonest fire among the ones not paused.
  it("states every schedule, and the soonest next fire of the ones not paused", () => {
    mockContract.mockReturnValue(
      query({
        contract: {
          ...contract,
          schedules: [
            { cron_spec: "0 7 * * 1-5", timezone: "UTC", enabled: true, next_run_at: "2026-08-17T07:00:00Z" },
            { cron_spec: "0 18 * * *", timezone: "UTC", enabled: true, next_run_at: "2026-08-15T18:00:00Z" },
            { cron_spec: "0 1 * * *", timezone: "UTC", enabled: false, next_run_at: "2026-08-15T01:00:00Z" },
          ],
        },
        owned: true,
      }),
    );
    renderPage();
    const details = within(screen.getByRole("heading", { name: "Details" }).closest("div[data-slot=card]")! as HTMLElement);
    expect(details.getByText("Schedules")).toBeInTheDocument();
    // One line each, so none is cut off behind another.
    for (const line of ["Every weekday at 7:00 AM, UTC", "Every day at 6:00 PM, UTC", "Every day at 1:00 AM, UTC — paused"]) {
      expect(details.getByText(line)).toBeInTheDocument();
    }
    expect(details.getByText("Next run").nextElementSibling).toHaveTextContent(formatWhen("2026-08-15T18:00:00Z"));
  });

  it("says a script with no schedule runs on demand, with no next run", () => {
    mockContract.mockReturnValue(query({ contract: { ...contract, schedules: [] }, owned: true }));
    renderPage();
    const details = within(screen.getByRole("heading", { name: "Details" }).closest("div[data-slot=card]")! as HTMLElement);
    expect(details.getByText("Schedule")).toBeInTheDocument();
    expect(details.getByText("on demand")).toBeInTheDocument();
    expect(details.getByText("Next run").nextElementSibling).toHaveTextContent("—");
  });

  // The Handlers section lists what starts the script, each by its type.
  it("lists the script's handlers, each with its type, target and state", () => {
    renderPage();
    const handlers = within(screen.getByTestId("script-handlers"));
    const rows = handlers.getAllByTestId("handler-row");
    expect(rows.map((r) => r.textContent)).toEqual([
      "ScheduleEvery weekday at 7:00 AM, America/Los_AngelesOn",
      "WebhookEach event of shop-ordersOn",
    ]);
    expect(handlers.getByRole("button", { name: /Add handler/ })).toBeInTheDocument();
  });

  // The section used to be titled "Contract", which is the platform's word for
  // it and not a word anybody debugging a script would reach for (#1406).
  it("calls the summary facts what they are", () => {
    renderPage();
    expect(screen.getByRole("heading", { name: "Details" })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Contract" })).not.toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Parameters" })).not.toBeInTheDocument();
  });

  // The order is the order somebody debugging a script reads in: what it is,
  // when it fires, what it says about itself, the code, and what the code has
  // been doing. Source and run history are adjacent on purpose — an error in
  // the history is answered by the text above it (#1406).
  it("orders the sections for the person debugging the script", () => {
    renderPage();
    const sections = screen
      .getAllByRole("heading", { level: 3 })
      .map((h) => h.textContent);
    expect(sections).toEqual([
      "Details",
      // What starts it (#2435): its schedules, endpoints and webhook
      // sources, in one section.
      "Handlers",
      "About",
      "Run history",
      "Files written (1)",
      "State",
      // Removing the script is last, because it is the last thing anybody does
      // to one (#1575).
      "Delete",
    ]);
  });

  // Running the script lives with the code it executes (#1406). There is no
  // "Run now" section any more, and no second parameter form to fill.
  it("runs the script from the section that holds its code", () => {
    renderPage();
    // The code is between what the script says about itself and what it has
    // been doing: Flow first, with Source beside it (#1906).
    const code = screen.getByTestId("script-code");
    const about = screen.getByRole("heading", { name: "About" });
    const history = screen.getByRole("heading", { name: "Run history" });
    expect(about.compareDocumentPosition(code) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(code.compareDocumentPosition(history) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(within(code).getByRole("tab", { name: "Flow" })).toHaveAttribute("aria-selected", "true");
    openSource();
    const source = within(code);
    expect(source.getByRole("button", { name: "Run" })).toBeInTheDocument();
    expect(source.getByRole("button", { name: "Dry run" })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Run now" })).not.toBeInTheDocument();
  });

  it("carries the gate's own refusal when nothing will run the script", () => {
    mockContract.mockReturnValue(
      query({
        contract: { ...contract, enabled: false, refusal: "the script is disabled" },
        owned: true,
      }),
    );
    renderPage();
    expect(screen.getByText("Not running")).toBeInTheDocument();
    expect(screen.getByText("the script is disabled")).toBeInTheDocument();
  });

  it("says a script takes no parameters rather than showing an empty table", () => {
    mockContract.mockReturnValue(query({ contract: { ...contract, params: [] }, owned: true }));
    renderPage();
    expect(screen.getByText(/takes no parameters/)).toBeInTheDocument();
  });

  it("reports a script that could not be loaded", () => {
    mockContract.mockReturnValue(query(undefined, { error: new Error("boom") }));
    renderPage();
    expect(screen.getByText(/could not be loaded/)).toBeInTheDocument();
    // Named as the section is (#1933).
    expect(screen.getByRole("heading", { name: "Automation" })).toBeInTheDocument();
  });

  // The description used to be the page header's subtitle, which is a one-line
  // slot, so a page of markdown arrived as one run-on line and authors wrote
  // one-line captions to fit it (#1369). It is a document now, and it renders
  // in the section the owner also writes it in.
  it("renders the description as a document rather than as a header caption", () => {
    mockContract.mockReturnValue(
      query({
        contract: { ...contract, description: "## What it produces\n\nOne CSV." },
        owned: true,
      }),
    );
    renderPage();

    expect(screen.getByRole("heading", { level: 2, name: "What it produces" })).toBeInTheDocument();
    expect(screen.queryByText(/## What it produces/)).not.toBeInTheDocument();
  });
});

describe("ScriptDetailPage: what an owner may read", () => {
  // #1866: a script's definition is readable by everyone, because it is how a
  // resource they were given was produced; acting on it stays the owner's.
  it("shows a caller who does not own the script its source read only, and nothing to act with", () => {
    mockContract.mockReturnValue(
      query({ contract, owned: false, source: "rows = platform.query(sql)\n" }),
    );
    mockVersions.mockReturnValue(query({ data: [version], total: 1 }));
    renderPage();
    expect(screen.getByRole("tab", { name: "Flow" })).toHaveAttribute("aria-selected", "true");
    openSource();
    const readOnly = screen.getByTestId("script-source-readonly");
    expect(readOnly).toHaveTextContent("rows = platform.query(sql)");
    expect(readOnly).toHaveTextContent("Read only.");
    // The history is the definition over time; the author's roles are not
    // shown, because the route withholds them from this reader.
    fireEvent.click(screen.getByRole("button", { name: /Version history/ }));
    fireEvent.click(screen.getByText("v2"));
    expect(screen.queryByText(/the roles its author held at the save/)).not.toBeInTheDocument();
    expect(screen.queryByText(/deny-all persona/)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Validate|Run now|Save/ })).not.toBeInTheDocument();
    // How its runs have gone is every reader's (#1994); acting on them is not.
    expect(screen.getByText("Run history")).toBeInTheDocument();
    // The state is the runs' input and belongs to the owner (#1537).
    expect(screen.queryByRole("heading", { name: "State" })).not.toBeInTheDocument();
    // And so is removing it (#1575): the control carries the same reach the
    // route enforces, so a reader who is offered it is one the route admits.
    expect(screen.queryByRole("button", { name: "Delete script" })).not.toBeInTheDocument();
  });

  // A reader who neither owns the script nor asked for a run reads how it went
  // and not what it was given or printed (#1994).
  it("shows a reader a withheld run's outcome and not its log, parameters or controls", () => {
    mockContract.mockReturnValue(query({ contract, owned: false, source: "x = 1\n" }));
    mockRun.mockReturnValue(
      query({
        ...runDetail,
        withheld: true,
        status: "failed",
        error: "Trino could not be reached (timeout); expected to pass on its next run.",
        cause: "upstream",
        log: undefined,
        params: undefined,
        requested_by: undefined,
      }),
    );
    renderPage();

    fireEvent.click(screen.getByRole("row", { name: /succeeded/ }));
    expect(screen.getAllByText(/expected to pass on its next run/).length).toBeGreaterThan(0);
    expect(screen.getByText(/What this run was given, printed and wrote is the script owner's/)).toBeInTheDocument();
    expect(screen.queryByText("Requested by")).not.toBeInTheDocument();
    // The definition's parameter list stays; the run's own values do not.
    expect(screen.queryByText("Parameters", { selector: "dt" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Stop run|Cancel run/ })).not.toBeInTheDocument();
  });

  // Removing a script is the owner's and an administrator's, which is the rule
  // the tool's delete already applies (#1575). It was the one verb in a
  // script's life that sent a person out of the portal and into an agent
  // session.
  it("offers the delete to a reader the script belongs to", () => {
    renderPage();

    expect(screen.getByRole("button", { name: "Delete script" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 3, name: "Delete" })).toBeInTheDocument();
  });

  // The state a script carries between runs is read with its runs (#1537): the
  // card is the owner's, and the details say what the source does with it.
  it("states what the script does with its state, and offers the state to its owner", () => {
    mockContract.mockReturnValue(
      query({
        contract: { ...contract, state: { reads_state: true, saves_state: true, revision: 41 } },
        owned: true,
      }),
    );
    renderPage();
    expect(screen.getByText("carried between runs, revision 41")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "State" })).toBeInTheDocument();
    expect(mockState).toHaveBeenCalledWith("script-001", true);
  });

  // A reader who does not own the script gets its definition (#2027): what the
  // source does with state, and not the revision, which is not "nothing saved".
  it("says only what the source does with state when the revision is withheld", () => {
    mockContract.mockReturnValue(
      query({
        contract: { ...contract, runs_withheld: true, state: { reads_state: true, saves_state: true, revision: 0 } },
        owned: false,
      }),
    );
    renderPage();
    expect(screen.getByText("carried between runs")).toBeInTheDocument();
    expect(screen.queryByText(/nothing saved yet/)).toBeNull();
  });

  it("says a script keeps no state when its source neither reads nor saves any", () => {
    mockContract.mockReturnValue(
      query({
        contract: { ...contract, state: { reads_state: false, saves_state: false, revision: 0 } },
        owned: true,
      }),
    );
    renderPage();
    expect(screen.getByText("keeps none")).toBeInTheDocument();
  });

  // Moving a script to somebody else is the one control on this page that is
  // not the owner's own (#1404).
  it("offers the owner transfer to an administrator and to nobody else", () => {
    renderPage();
    expect(screen.queryByRole("button", { name: "Transfer ownership" })).not.toBeInTheDocument();

    admin = true;
    cleanup();
    renderPage();

    expect(screen.getByRole("button", { name: "Transfer ownership" })).toBeInTheDocument();
    expect(screen.getByText(/only person who edits it, runs it, schedules it, and reads its runs/)).toBeInTheDocument();
    // It comes after everything the owner reads and does (#1406), and before
    // the delete, which is last on the page for every reader (#1575).
    expect(
      screen.getAllByRole("heading", { level: 3 }).map((h) => h.textContent),
    ).toEqual([
      "Details",
      "Handlers",
      "About",
      "Run history",
      "Files written (1)",
      "State",
      "Owner",
      "Delete",
    ]);
    admin = false;
  });

  // The version history is folded into Source behind a reveal (#1406): the
  // editor already holds the version that runs, so what the history adds is
  // the versions before it.
  it("opens a version's source and the roles a run of it presents", () => {
    renderPage();
    openSource();
    fireEvent.click(screen.getByRole("button", { name: /Version history/ }));
    fireEvent.click(screen.getByText("v2"));

    expect(screen.getByText(/rows = platform\.query/)).toBeInTheDocument();
    // The authority line: a run presents the roles its author held at the save.
    expect(screen.getByText("analyst")).toBeInTheDocument();
    expect(screen.getByText(/the roles its author held at the save/)).toBeInTheDocument();
  });

  it("says a version whose author held no roles could call nothing", () => {
    mockVersions.mockReturnValue(
      query({ data: [{ ...version, author_roles: [] }], total: 1 }),
    );
    renderPage();
    openSource();
    fireEvent.click(screen.getByRole("button", { name: /Version history/ }));
    fireEvent.click(screen.getByText("v2"));

    expect(screen.getByText("no roles")).toBeInTheDocument();
    expect(screen.getByText(/deny-all persona and could call nothing/)).toBeInTheDocument();
  });
});

describe("ScriptDetailPage: the run history", () => {
  it("shows every terminal state a run can end in", () => {
    renderPage();
    expect(screen.getByText("succeeded")).toBeInTheDocument();
    expect(screen.getByText("failed")).toBeInTheDocument();
    expect(screen.getByText("Skipped (overlap)")).toBeInTheDocument();
    // A failure says why in the listing rather than sending every reader into
    // the run to find out.
    expect(screen.getByText(/relation does not exist/)).toBeInTheDocument();
  });

  it("opens one run's log, parameters, and outputs", () => {
    renderPage();
    fireEvent.click(screen.getAllByRole("row", { name: /succeeded/ })[0]!);
    expect(screen.getByText(/wrote asset version 42/)).toBeInTheDocument();
    expect(screen.getByText("report_date=2026-08-13")).toBeInTheDocument();
    expect(screen.getByText("1284 steps · 1 queries · 1 exports")).toBeInTheDocument();
  });

  // #2057: an export a run wrote under on_truncation "warn" is incomplete, and a
  // scheduled run's response is read by nobody, so the run's outputs say so.
  it("marks an output an export limit cut", () => {
    mockRun.mockReturnValue(
      query({
        ...runDetail,
        outputs: [
          {
            name: "contacts",
            tool: "trino_export",
            destination: "portal",
            asset_id: "asset-9",
            asset_version: 1,
            format: "csv",
            row_count: 100_000,
            bytes: 2_815_247,
            truncated: true,
            limit_applied: 100_000,
            limit_source: "deployment",
            limit_unit: "rows",
          },
          { ...runDetail.outputs![0]! },
        ],
      }),
    );
    renderPage();
    fireEvent.click(screen.getAllByRole("row", { name: /succeeded/ })[0]!);
    const badges = screen.getAllByText("Incomplete");
    expect(badges).toHaveLength(1);
    expect(badges[0]).toHaveAttribute("title", "Incomplete: truncated at 100,000 rows");
  });

  // #3183: a test that replays this run cannot match those calls by what was sent.
  it("says which connections the run's recording leaves the arguments of out", () => {
    mockRun.mockReturnValue(query({ ...runDetail, arguments_not_kept_on: ["translate", "crm"] }));
    renderPage();
    fireEvent.click(screen.getAllByRole("row", { name: /succeeded/ })[0]!);
    const note = screen.getByTestId("recording-leaves-out-arguments");
    expect(note).toHaveTextContent("This run's recording leaves out some arguments");
    expect(note).toHaveTextContent(
      "Calls on translate and crm are recorded without what was sent. A test that replays this run matches those calls by their order.",
    );
  });

  // #1405: the cross-script Runs listing links to one run, and that address
  // lands on the run it named rather than on a history the reader has to find
  // it in again.
  it("opens the run the address names, without a click", () => {
    render(
      <ScriptDetailPage
        scriptId="script-001"
        openRunId="run-001"
        onBack={onBack}
        onNavigate={onNavigate}
      />,
    );
    expect(screen.getByText(/wrote asset version 42/)).toBeInTheDocument();
  });

  // The address is read every time it names a different run, not only when
  // this page first mounts: following one run link and then another leaves the
  // history mounted, and a run that stayed closed because the section already
  // existed reads exactly like one that never opened.
  it("opens the run the address names when the address changes", () => {
    mockRun.mockImplementation((_scriptId, runId) =>
      query({ ...runDetail, id: String(runId), log: `log of ${String(runId)}` }),
    );
    const { rerender } = render(
      <ScriptDetailPage
        scriptId="script-001"
        openRunId="run-002"
        onBack={onBack}
        onNavigate={onNavigate}
      />,
    );
    expect(screen.getByText(/log of run-002/)).toBeInTheDocument();

    rerender(
      <ScriptDetailPage
        scriptId="script-001"
        openRunId="run-001"
        onBack={onBack}
        onNavigate={onNavigate}
      />,
    );
    expect(screen.getByText(/log of run-001/)).toBeInTheDocument();
    expect(screen.queryByText(/log of run-002/)).not.toBeInTheDocument();
  });

  // #1847: a running run says how far it has got on its row, and opening it
  // offers to stop it beside the log printed so far.
  it("shows a running run's progress and stops it on request", () => {
    const running = {
      ...runs[0]!, id: "run-live", status: "running", duration_ms: 0,
      progress: { message: "entities", done: 120, total: 500, at: "2026-08-14T07:00:05Z" },
    };
    mockRuns.mockReturnValue(query({ data: [running], total: 1 }));
    mockRun.mockReturnValue(query({ ...runDetail, ...running, log: "started\n", outputs: [] }));
    const mutate = vi.fn();
    mockCancel.mockReturnValue({ mutate, isPending: false, isSuccess: false, isError: false } as never);
    renderPage();

    expect(screen.getByText("120 of 500 · entities")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("row", { name: /running/ }));
    // The run's log: the line it printed, read as the whole of the log block.
    expect(screen.getByText("started", { selector: "pre" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Stop run" }));
    expect(mutate).toHaveBeenCalledWith("run-live");
  });

  it("offers to cancel a queued run and says when a stop was already asked for", () => {
    const queued = { ...runs[0]!, id: "run-q", status: "pending", duration_ms: 0 };
    mockRuns.mockReturnValue(query({ data: [queued], total: 1 }));
    mockRun.mockReturnValue(query({ ...runDetail, ...queued, log: undefined, outputs: [] }));
    renderPage();
    fireEvent.click(screen.getByRole("row", { name: /pending/ }));
    expect(screen.getByRole("button", { name: "Cancel run" })).toBeInTheDocument();
    expect(screen.getByText("Nothing printed yet.")).toBeInTheDocument();
    cleanup();

    const stopping = { ...queued, status: "running", cancel_requested: true };
    mockRuns.mockReturnValue(query({ data: [stopping], total: 1 }));
    mockRun.mockReturnValue(query({ ...runDetail, ...stopping, cancel_requested_by: "jane@example.com", outputs: [] }));
    renderPage();
    expect(screen.getByText("Stopping")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("row", { name: /running/ }));
    expect(screen.getByText(/as jane@example.com asked/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Stop run|Cancel run/ })).not.toBeInTheDocument();
  });

  // #1860: a run whose worker stopped reporting never reads as running. Its
  // row says the worker is gone, and opening it names the holder, the lease,
  // and how the earlier attempt ended.
  it("shows a run whose worker stopped reporting, with its holder and attempts", () => {
    const orphan = {
      ...runs[0]!, id: "run-o", status: "running", duration_ms: 0, liveness: "unresponsive" as const,
    };
    mockRuns.mockReturnValue(query({ data: [orphan], total: 1 }));
    mockRun.mockReturnValue(query({
      ...runDetail, ...orphan, outputs: [], log: undefined, attempt: 2, reclaims: 1,
      locked_by: "worker-7f3a91c2d4e5b608", locked_until: "2026-08-14T09:12:00Z",
      heartbeat_at: "2026-08-14T08:54:00Z",
      attempts: [{ attempt: 1, worker: "worker-0c1d", ended_at: "2026-08-14T08:51:00Z", outcome: "lease_expired" }],
    }));
    renderPage();

    expect(screen.getByText("worker not responding")).toBeInTheDocument();
    expect(screen.getAllByText(/stopped reporting/).length).toBeGreaterThan(0);
    fireEvent.click(screen.getByRole("row", { name: /worker not responding/ }));
    expect(screen.getByText("worker-7f3a91c2d4e5b608")).toBeInTheDocument();
    expect(screen.getByText(/worker stopped reporting \(lease expired\)/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Stop run" })).toBeInTheDocument();
  });

  // #1859: a failure caused by an upstream that was briefly unavailable says
  // the next run should succeed, and a run reports the memory it held (#1861).
  it("says an upstream failure is temporary and reports the peak memory", () => {
    const failed = {
      ...runs[0]!, id: "run-u", status: "failed", error: "upstream request: context deadline exceeded",
      cause: "upstream" as const, retryable: true,
    };
    mockRuns.mockReturnValue(query({ data: [failed], total: 1 }));
    mockRun.mockReturnValue(query({
      ...runDetail, ...failed, outputs: [],
      metrics: { ...runDetail.metrics, peak_memory_bytes: 48 * 1024 * 1024 },
    }));
    renderPage();

    expect(screen.getByText(/the next run should succeed/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("row", { name: /failed/ }));
    expect(screen.getByText(/peak 48 MiB held/)).toBeInTheDocument();
  });

  // #1845: the value a run handed back is shown with the run, and a finished
  // run offers nothing to stop.
  it("shows the result a run returned", () => {
    mockRun.mockReturnValue(query({ ...runDetail, result: { total: 42 } }));
    renderPage();
    fireEvent.click(screen.getAllByRole("row", { name: /succeeded/ })[0]!);
    expect(screen.getByText("Result")).toBeInTheDocument();
    expect(screen.getByText(/"total": 42/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Stop run|Cancel run/ })).not.toBeInTheDocument();
  });

  it("counts canceled runs in the summary", () => {
    mockRuns.mockReturnValue(query({ data: [...runs, { ...runs[0]!, id: "run-c", status: "canceled" }], total: 3 }));
    renderPage();
    expect(screen.getByText("1 canceled")).toBeInTheDocument();
  });

  it("links a portal asset and never a delivered object", () => {
    renderPage();
    fireEvent.click(screen.getAllByRole("row", { name: /succeeded/ })[0]!);

    // The asset is still served by the platform, so it is reachable.
    fireEvent.click(screen.getByRole("button", { name: "daily-sales" }));
    expect(onNavigate).toHaveBeenCalledWith("/assets/asset-1");

    // The delivered copy is named but not offered as a link: those bytes left
    // the platform and nothing here will serve them back.
    expect(screen.getByText(/delivered to acme-exports\/sales\/daily.csv/)).toBeInTheDocument();
  });

  // A history capped at the page size says so: a script that runs every half
  // hour must not read as though its history began this morning.
  it("states the cap when the history fills a page", () => {
    const many = Array.from({ length: 25 }, (_, i) => ({ ...runs[0]!, id: `run-${i}` }));
    mockRuns.mockReturnValue(query({ data: many, total: many.length }));
    renderPage();
    expect(screen.getByText(/Showing the 25 most recent runs/)).toBeInTheDocument();
  });

  it("does not claim a cap on a history that fits", () => {
    renderPage();
    expect(screen.queryByText(/most recent runs/)).not.toBeInTheDocument();
  });

  it("says a script has never run rather than showing an empty table", () => {
    mockRuns.mockReturnValue(query({ data: [], total: 0 }));
    renderPage();
    expect(screen.getByText(/never run/)).toBeInTheDocument();
  });

  it("reports a truncated log as truncated", () => {
    mockRun.mockReturnValue(query({ ...runDetail, log_truncated: true }));
    renderPage();
    fireEvent.click(screen.getAllByRole("row", { name: /succeeded/ })[0]!);
    expect(screen.getByText(/log was truncated at capture/)).toBeInTheDocument();
  });

  it("says a run printed nothing rather than showing an empty log box", () => {
    mockRun.mockReturnValue(query({ ...runDetail, log: undefined }));
    renderPage();
    fireEvent.click(screen.getAllByRole("row", { name: /succeeded/ })[0]!);
    expect(screen.getByText("This run printed nothing.")).toBeInTheDocument();
  });

  // #1362: the table laid out six columns and needed horizontal room it does
  // not have. Trigger and version repeat down the whole column, so they are
  // folded into the row they qualify rather than each holding a column open.
  it("carries the run in four columns, with the repeating fields folded in", () => {
    renderPage();
    const runTable = screen.getByRole("columnheader", { name: "Run" }).closest("table")!;
    expect(
      within(runTable).getAllByRole("columnheader").map((h) => h.textContent),
    ).toEqual(["Run", "Status", "Duration", "Produced"]);
    expect(within(runTable).getAllByText("Schedule · v2").length).toBe(runs.length);
  });

  // A bare count needs its noun to mean anything, and the noun is what a reader
  // scanning this column is looking for.
  it("names what a run produced rather than printing a bare count", () => {
    renderPage();
    expect(screen.getByText("1 output")).toBeInTheDocument();
    expect(screen.getAllByText("nothing").length).toBe(2);
  });

  // A table cell does not wrap by default, so a Starlark traceback sat on one
  // line and the page scrolled sideways to read the message somebody opened
  // the history for (#1406).
  it("wraps a failure message rather than holding the page open sideways", () => {
    renderPage();
    const failure = screen.getByText(/relation does not exist/);
    expect(failure.className).toContain("whitespace-normal");
    expect(failure.className).not.toContain("whitespace-nowrap");

    fireEvent.click(screen.getAllByRole("row", { name: /succeeded/ })[0]!);
    const detail = screen.getByText("Requested by").closest("td")!;
    expect(detail.className).toContain("whitespace-normal");
  });

  // The expanded detail and the failure line span the table however wide it is;
  // a stale span would leave either sitting in the first column.
  it("spans the whole table with the failure line and the expanded run", () => {
    renderPage();
    const failure = screen.getByText(/relation does not exist/);
    expect(failure.getAttribute("colspan")).toBe("4");
    fireEvent.click(screen.getAllByRole("row", { name: /succeeded/ })[0]!);
    expect(
      screen.getByText("Requested by").closest("td")?.getAttribute("colspan"),
    ).toBe("4");
  });
});

// A library (#1941) is never run or scheduled itself, so its page carries none
// of what belongs to running, and says instead how it is loaded and by whom.
describe("ScriptDetailPage: a library", () => {
  const library: ScriptContract = {
    id: "script-006",
    name: "date-windows",
    display_name: "Date Windows",
    description: "The reporting windows the sales automations share.",
    owner_email: "sarah.chen@example.com",
    status: "active",
    enabled: true,
    params: [],
    version: 2,
    refusal:
      'the script is a library, which other scripts load as load("lib:<name>@<version>", ...) and which is never run or scheduled itself; run its tests with manage_script command=test',
    library: true,
    loads: [],
    used_by: [
      {
        script_id: "script-001",
        name: "daily-sales-report",
        display_name: "Daily Sales Report",
        owner_email: "sarah.chen@example.com",
        version: 2,
      },
    ],
  };

  function renderLibrary(
    contract: ScriptContract = library,
    owned = true,
    basePath?: string,
  ) {
    mockContract.mockReturnValue(query({ contract, owned, source: "def f():\n    return 1\n" }));
    render(
      <ScriptDetailPage
        scriptId="script-006"
        onBack={onBack}
        onNavigate={onNavigate}
        basePath={basePath}
      />,
    );
  }

  it("is badged a library rather than as a script that is not running", () => {
    renderLibrary();

    expect(screen.getByText("Library")).toBeInTheDocument();
    expect(screen.queryByText("Not running")).not.toBeInTheDocument();
    expect(screen.queryByText(/never run or scheduled itself/)).not.toBeInTheDocument();
  });

  it("carries no schedule, runs, outputs, state or run access, and says who loads it", () => {
    renderLibrary();

    const sections = screen.getAllByRole("heading", { level: 3 }).map((h) => h.textContent);
    expect(sections).toEqual(["Details", "About", "Used by", "Delete"]);
  });

  it("states its version and no schedule, next run or parameters", () => {
    renderLibrary();

    const details = within(
      screen.getByRole("heading", { name: "Details" }).closest("div[data-slot=card]")! as HTMLElement,
    );
    expect(details.getByText("v2, the latest saved version")).toBeInTheDocument();
    expect(details.queryByText("Schedule")).not.toBeInTheDocument();
    expect(details.queryByText("Next run")).not.toBeInTheDocument();
    expect(details.queryByText("Parameters")).not.toBeInTheDocument();
  });

  it("offers no Run and no Dry run beside its code, and no run form", () => {
    renderLibrary();

    openSource();
    const code = within(screen.getByTestId("script-code"));
    expect(code.queryByRole("button", { name: "Run" })).not.toBeInTheDocument();
    expect(code.queryByRole("button", { name: "Dry run" })).not.toBeInTheDocument();
    expect(code.getByRole("button", { name: "Validate" })).toBeInTheDocument();
    expect(code.getByRole("button", { name: "Save" })).toBeInTheDocument();
    expect(code.queryByText("Write for real")).not.toBeInTheDocument();
    expect(code.getByText(/This is a library: other scripts load it by version/)).toBeInTheDocument();
  });

  it("lists the scripts that load it, each opening its own page", () => {
    renderLibrary();

    expect(screen.getByTestId("library-load-line")).toHaveTextContent(
      'load("lib:date-windows@2", ...)',
    );
    const row = screen.getByTestId("used-by-script-001");
    expect(row).toHaveTextContent("Daily Sales Report");
    expect(row).toHaveTextContent("version 2");
    fireEvent.click(row);
    expect(onNavigate).toHaveBeenCalledWith("/automations/script-001");
  });

  it("opens a loading script under the administrator's section from there", () => {
    renderLibrary(library, true, "/admin/automations");

    fireEvent.click(screen.getByTestId("used-by-script-001"));
    expect(onNavigate).toHaveBeenCalledWith("/admin/automations/script-001");
  });

  it("says plainly when nothing loads it", () => {
    renderLibrary({ ...library, used_by: [] });

    expect(screen.getByText("No automation loads this library.")).toBeInTheDocument();
  });

  it("calls itself a library, never a script, where it has no description and when it is moved (#1970)", () => {
    admin = true;
    renderLibrary({ ...library, description: "" });

    expect(screen.getByText(/^This library has no description\. Write what its functions do/)).toBeInTheDocument();
    expect(screen.getByText(/This library belongs to/)).toHaveTextContent("Its owner is the only person who edits it.");
    expect(screen.queryByText(/a run presents the access you hold now/)).not.toBeInTheDocument();
    expect(screen.queryByText(/This script/)).not.toBeInTheDocument();
    admin = false;
    cleanup();

    renderLibrary({ ...library, description: "" }, false);
    expect(screen.getByText("This library has no description.")).toBeInTheDocument();
  });

  it("shows a reader who does not own it who loads it, and that changing it is the owner's", () => {
    renderLibrary(library, false);

    expect(screen.getByRole("heading", { name: "Used by" })).toBeInTheDocument();
    openSource();
    expect(screen.getByTestId("script-source-readonly")).toHaveTextContent(
      "Read only. Changing this library is sarah.chen@example.com's and an administrator's.",
    );
  });
});
