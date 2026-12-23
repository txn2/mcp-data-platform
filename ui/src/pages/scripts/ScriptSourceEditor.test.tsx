import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import {
  render,
  screen,
  fireEvent,
  cleanup,
  act,
} from "@testing-library/react";
import type { ScriptContract, ScriptParam } from "@/api/portal/hooks/scripts";
import { ApiError } from "@/api/portal/client";
import { confirmLeave, hasUnsavedChanges } from "@/lib/navigationGuard";
import { ScriptSourceEditor } from "./ScriptSourceEditor";

// The editor's own behaviour is what matters here: what a save submits, and
// whether the page says what saving does. CodeMirror is stubbed to a textarea —
// it is the portal's shared editor with its own tests, and driving a
// contenteditable would test that library rather than this page.
vi.mock("@/components/SourceEditor", () => ({
  SourceEditor: ({
    content,
    contentType,
    onChange,
  }: {
    content: string;
    contentType: string;
    onChange: (v: string) => void;
  }) => (
    <textarea
      aria-label="Source text"
      data-content-type={contentType}
      value={content}
      onChange={(e) => onChange(e.target.value)}
    />
  ),
}));

// The Flow tab (#1906) has its own tests; here it only has to mount.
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
  useSaveScriptSource: vi.fn(),
  useValidateScriptSource: vi.fn(),
  useDryRunScript: vi.fn(),
  useRunScript: vi.fn(),
  useScriptConnections: vi.fn(),
  // The version history is folded into this section (#1406). It has its own
  // tests; here it only has to answer, so the reveal composes.
  usePortalScriptVersions: vi.fn(),
}));

import {
  useDryRunScript,
  usePortalScriptVersions,
  useRunScript,
  useSaveScriptSource,
  useScriptConnections,
  useValidateScriptSource,
} from "@/api/portal/hooks/scripts";

const mockSave = vi.mocked(useSaveScriptSource);
const mockValidate = vi.mocked(useValidateScriptSource);
const mockDryRun = vi.mocked(useDryRunScript);
const mockRun = vi.mocked(useRunScript);
const mockVersions = vi.mocked(usePortalScriptVersions);
const mockConnections = vi.mocked(useScriptConnections);
const save = vi.fn();
const validate = vi.fn();
const dryRun = vi.fn();
const run = vi.fn();

const source =
  'rows = platform.query(connection="acme", sql="SELECT 1")["rows"]\n';

const contract: ScriptContract = {
  id: "script-001",
  name: "daily-sales-report",
  display_name: "Daily Sales Report",
  status: "active",
  enabled: true,
  params: [],
  version: 2,
};

beforeEach(() => {
  vi.clearAllMocks();
  mockSave.mockReturnValue({ mutate: save, isPending: false } as never);
  mockValidate.mockReturnValue({ mutate: validate, isPending: false } as never);
  mockDryRun.mockReturnValue({ mutate: dryRun, isPending: false } as never);
  mockRun.mockReturnValue({ mutate: run, isPending: false } as never);
  mockVersions.mockReturnValue({
    data: { data: [], total: 0 },
    isLoading: false,
    error: null,
  } as never);
  mockConnections.mockReturnValue({
    data: undefined,
    isLoading: false,
    error: null,
  } as never);
});

afterEach(cleanup);

// openSource switches the card to its Source tab. Flow opens first (#1906),
// and the editor's controls act on the text, so they are on Source.
function openSource() {
  fireEvent.mouseDown(screen.getByRole("tab", { name: "Source" }));
}

function renderEditor(
  over: Partial<ScriptContract> = {},
  draftParams: ScriptParam[] = [],
) {
  render(
    <ScriptSourceEditor
      scriptId="script-001"
      contract={{ ...contract, ...over }}
      source={source}
      draftParams={draftParams}
    />,
  );
  openSource();
}

describe("ScriptSourceEditor: what it opens", () => {
  it("shows the live source as Python, which is what Starlark reads as", () => {
    renderEditor();
    const box = screen.getByLabelText("Source text");
    expect(box).toHaveValue(source);
    expect(box).toHaveAttribute("data-content-type", "text/x-python");
  });

  // Saving is the whole authority story now, so the page states it before the
  // save: the saved version is the version that runs, presenting the roles the
  // author holds at the save.
  it("says the saved version is the version that runs", () => {
    renderEditor();
    expect(
      screen.getByText(/Saving makes this the version that runs/),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/presenting the roles you hold when you save/),
    ).toBeInTheDocument();
  });
});

describe("ScriptSourceEditor: saving", () => {
  it("asks before unsaved code is lost, and not once it is saved or reverted (#3552)", () => {
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
    renderEditor();
    expect(hasUnsavedChanges()).toBe(false);
    const type = (value: string) => fireEvent.change(screen.getByLabelText("Source text"), { target: { value } });
    type("print(1)\n");
    expect(confirmLeave()).toBe(false);
    expect(confirm).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole("button", { name: "Revert" }));
    expect(hasUnsavedChanges()).toBe(false);
    type("print(2)\n");
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    const { onSuccess } = save.mock.calls[0]![1] as { onSuccess: (r: unknown) => void };
    act(() => onSuccess({ applied: false, message: "saved" }));
    expect(hasUnsavedChanges()).toBe(false);
    confirm.mockRestore();
  });

  it("offers nothing to save until the code changes", () => {
    renderEditor();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Revert" })).toBeDisabled();

    fireEvent.change(screen.getByLabelText("Source text"), {
      target: { value: source + "print(1)\n" },
    });
    expect(screen.getByRole("button", { name: "Save" })).toBeEnabled();
  });

  it("submits the edited source", () => {
    renderEditor();
    fireEvent.change(screen.getByLabelText("Source text"), {
      target: { value: "print(2)\n" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(save).toHaveBeenCalledWith(
      { source: "print(2)\n" },
      expect.anything(),
    );
  });

  it("throws the edit away on revert", () => {
    renderEditor();
    fireEvent.change(screen.getByLabelText("Source text"), {
      target: { value: "print(2)\n" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Revert" }));
    expect(screen.getByLabelText("Source text")).toHaveValue(source);
    expect(save).not.toHaveBeenCalled();
  });

  // An applied edit IS the live source, so the editor follows the record: the
  // draft is dropped, and once the refetched contract carries the saved code
  // the server's own account of the save is on screen.
  it("drops the draft and reports the outcome when the edit applies", () => {
    const { rerender } = render(
      <ScriptSourceEditor
        scriptId="script-001"
        contract={contract}
        source={source}
        draftParams={[]}
      />,
    );
    openSource();
    fireEvent.change(screen.getByLabelText("Source text"), {
      target: { value: "print(2)\n" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    const onSuccess = save.mock.calls[0]![1].onSuccess as (r: unknown) => void;
    act(() =>
      onSuccess({
        applied: true,
        message: "Saved. This is the version that runs.",
      }),
    );
    // The applied edit is the record now, so the editor shows the live source.
    expect(screen.getByLabelText("Source text")).toHaveValue(source);

    // The invalidated contract refetches with the saved code as the source, and
    // the outcome message describes exactly the text on screen.
    rerender(
      <ScriptSourceEditor
        scriptId="script-001"
        contract={contract}
        source={"print(2)\n"}
        draftParams={[]}
      />,
    );
    expect(
      screen.getByText(/This is the version that runs/),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
  });

  it("says which saved functions already exist elsewhere (#2273)", () => {
    const save = vi.fn();
    mockSave.mockReturnValue({ mutate: save, isPending: false } as never);
    const { rerender } = render(
      <ScriptSourceEditor scriptId="script-001" contract={contract} source={source} draftParams={[]} />,
    );
    openSource();
    fireEvent.change(screen.getByLabelText("Source text"), { target: { value: "print(2)\n" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    const onSuccess = save.mock.calls[0]![1].onSuccess as (r: unknown) => void;
    act(() =>
      onSuccess({
        applied: true,
        message: "Saved. This is the version that runs.",
        shared_code: [{ function: "page_through", scripts: ["nightly-sync"], next: "" }],
      }),
    );
    rerender(<ScriptSourceEditor scriptId="script-001" contract={contract} source={"print(2)\n"} draftParams={[]} />);
    expect(screen.getByTestId("shared-code-notice").textContent).toContain("page_through is also in nightly-sync.");
  });

  it("reports a refusal in place, in the server's words", () => {
    renderEditor();
    fireEvent.change(screen.getByLabelText("Source text"), {
      target: { value: "def broken(:\n" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    const onError = save.mock.calls[0]![1].onError as (e: unknown) => void;
    act(() =>
      onError(new Error("the source does not parse, so it was not saved")),
    );
    expect(screen.getByText(/does not parse/)).toBeInTheDocument();
    // The edit is kept, so nothing typed is lost to a refusal.
    expect(screen.getByLabelText("Source text")).toHaveValue("def broken(:\n");
  });

  // A save refused because the edit changes what the automation does (#1942)
  // asks the person saving what it will now do differently, and saves again
  // with their words and their agreement.
  it("asks for the change in plain words when the edit changes what runs", () => {
    renderEditor();
    fireEvent.change(screen.getByLabelText("Source text"), {
      target: { value: "print(2)\n" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    const onError = save.mock.calls[0]![1].onError as (e: unknown) => void;
    act(() =>
      onError(
        new ApiError(409, "this version changes what the automation does", {
          differences: [
            {
              run: "srun_1",
              kind: "column",
              subject: "n",
              detail: 'output "daily" no longer has column "n"',
            },
          ],
        }),
      ),
    );
    expect(
      screen.getByText("This edit changes what the automation does"),
    ).toBeInTheDocument();
    expect(
      screen.getByText('output "daily" no longer has column "n"'),
    ).toBeInTheDocument();
    const agree = screen.getByRole("button", { name: "I agree, save" });
    expect(agree).toBeDisabled();

    fireEvent.change(screen.getByLabelText("What will it do differently?"), {
      target: { value: "The daily file drops the count." },
    });
    fireEvent.click(agree);
    expect(save).toHaveBeenLastCalledWith(
      {
        source: "print(2)\n",
        change_summary: "The daily file drops the count.",
        user_agreed: true,
      },
      expect.anything(),
    );
  });

  it("disables both controls while a save is in flight", () => {
    mockSave.mockReturnValue({ mutate: save, isPending: true } as never);
    renderEditor();
    fireEvent.change(screen.getByLabelText("Source text"), {
      target: { value: "print(2)\n" },
    });
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Revert" })).toBeDisabled();
  });
});

// Checking an edit before saving the version that runs (#1364). Both actions
// are on the editor because that is where the author is; neither one stores
// anything.
describe("ScriptSourceEditor: checking an edit", () => {
  it("reports the tests, their coverage and what the edit changes (#1939, #1942)", () => {
    renderEditor();
    fireEvent.click(screen.getByRole("button", { name: "Validate" }));
    act(() =>
      validate.mock.calls[0]![1].onSuccess({
        ok: false,
        findings: [],
        capabilities: [],
        connections: [],
        destinations: [],
        dynamic_connections: false,
        dynamic_destinations: false,
        save_refusal: "this version changes what the automation does",
        tests: {
          tests: [
            { name: "test_a", passed: true },
            {
              name: "test_b",
              passed: false,
              failure: "assert.eq: got 2, want 3",
              line: 9,
            },
          ],
          passed: 1,
          failed: 1,
          coverage: {
            statements: 10,
            covered: 8,
            percent: 80,
            missed_lines: [4, 5],
          },
        },
        differences: [
          {
            kind: "rows",
            subject: "w",
            detail: 'output "w" has 2 rows, where it had 3',
          },
        ],
      }),
    );
    expect(screen.getByText("Not saved yet")).toBeInTheDocument();
    expect(
      screen.getByText(/changes what the automation does/),
    ).toBeInTheDocument();
    expect(screen.getByText(/1 passed, 1 failed/)).toBeInTheDocument();
    expect(screen.getByText(/not reached: lines 4, 5/)).toBeInTheDocument();
    expect(
      screen.getByText(/test_b \(line 9\): assert.eq/),
    ).toBeInTheDocument();
    expect(
      screen.getByText('output "w" has 2 rows, where it had 3'),
    ).toBeInTheDocument();
  });

  it("validates the text on screen and reports what it would reach", () => {
    renderEditor();
    fireEvent.change(screen.getByLabelText("Source text"), {
      target: { value: "x = 2\n" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Validate" }));

    expect(validate).toHaveBeenCalledWith("x = 2\n", expect.anything());

    act(() =>
      validate.mock.calls[0]![1].onSuccess({
        ok: true,
        findings: [],
        capabilities: ["platform.query"],
        connections: ["warehouse"],
        destinations: [],
        dynamic_connections: false,
        dynamic_destinations: false,
      }),
    );
    expect(screen.getByText("Parses")).toBeInTheDocument();
    expect(screen.getByText("platform.query")).toBeInTheDocument();
    expect(screen.getByText("warehouse")).toBeInTheDocument();
    // The report names the version that keeps running until the edit is saved.
    expect(
      screen.getByText(/Version 2 keeps running until the edit is saved/),
    ).toBeInTheDocument();
  });

  it("names the tools a generic call reaches, and says nothing when there are none", () => {
    renderEditor();
    fireEvent.click(screen.getByRole("button", { name: "Validate" }));

    act(() =>
      validate.mock.calls[0]![1].onSuccess({
        ok: true,
        findings: [],
        capabilities: ["platform.call"],
        connections: ["util"],
        destinations: [],
        tools: ["api_invoke_endpoint", "trino_execute"],
        libraries: [{ name: "date-windows", version: 2 }],
        dynamic_connections: false,
        dynamic_destinations: false,
        dynamic_tools: false,
      }),
    );
    expect(screen.getByText("Tools")).toBeInTheDocument();
    // The library versions the source loads (#1941).
    expect(screen.getByText("Libraries")).toBeInTheDocument();
    expect(screen.getByText("lib:date-windows@2")).toBeInTheDocument();
    expect(
      screen.getByText("api_invoke_endpoint, trino_execute"),
    ).toBeInTheDocument();

    // A script that calls no tool by name has no Tools row at all: "none"
    // there would read as a claim about a list this script does not have.
    act(() =>
      validate.mock.calls[0]![1].onSuccess({
        ok: true,
        findings: [],
        capabilities: ["platform.query"],
        connections: ["warehouse"],
        destinations: [],
        tools: [],
        libraries: [],
        dynamic_connections: false,
        dynamic_destinations: false,
        dynamic_tools: false,
      }),
    );
    expect(screen.queryByText("Tools")).not.toBeInTheDocument();
    expect(screen.queryByText("Libraries")).not.toBeInTheDocument();
  });

  it("shows each finding with the correction, which is most of its value", () => {
    renderEditor();
    fireEvent.click(screen.getByRole("button", { name: "Validate" }));

    act(() =>
      validate.mock.calls[0]![1].onSuccess({
        ok: false,
        findings: [
          {
            severity: "error",
            line: 3,
            message: "while is not available",
            hint: "Loop over a list.",
          },
        ],
        capabilities: [],
        connections: [],
        destinations: [],
        dynamic_connections: false,
        dynamic_destinations: false,
      }),
    );
    expect(screen.getByText("Does not parse")).toBeInTheDocument();
    expect(screen.getByText(/while is not available/)).toBeInTheDocument();
    expect(screen.getByText("Loop over a list.")).toBeInTheDocument();
  });

  it("says a source the gates refuse needs changes, naming each rule", () => {
    renderEditor();
    fireEvent.click(screen.getByRole("button", { name: "Validate" }));

    act(() =>
      validate.mock.calls[0]![1].onSuccess({
        ok: false,
        findings: [
          {
            rule: "missing-docstring",
            severity: "error",
            line: 1,
            message: "`main` has no docstring",
            hint: "Open the body with a one-sentence docstring.",
          },
        ],
        capabilities: [],
        connections: [],
        destinations: [],
        dynamic_connections: false,
        dynamic_destinations: false,
      }),
    );
    expect(screen.getByText("Needs changes")).toBeInTheDocument();
    expect(screen.queryByText("Does not parse")).not.toBeInTheDocument();
    expect(screen.getByText(/missing-docstring/)).toBeInTheDocument();
    expect(
      screen.getByText(
        "This cannot be saved until the findings below are fixed.",
      ),
    ).toBeInTheDocument();
  });

  it("dry-runs the text on screen and reports what it would have written", () => {
    renderEditor();
    fireEvent.change(screen.getByLabelText("Source text"), {
      target: { value: "x = 3\n" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Dry run" }));

    expect(dryRun).toHaveBeenCalledWith(
      { source: "x = 3\n", params: {}, allow_writes: false },
      expect.anything(),
    );

    act(() =>
      dryRun.mock.calls[0]![1].onSuccess({
        run_id: "run_1",
        status: "succeeded",
        log: "computed 12 rows",
        metrics: { steps: 40, duration_ms: 250, queries: 1, exports: 1 },
        outputs: [
          {
            name: "daily",
            destination: "portal",
            format: "csv",
            row_count: 12,
            bytes: 300,
          },
          {
            name: "dash",
            destination: "portal",
            format: "html",
            row_count: 0,
            document: true,
            bytes: 512,
          },
        ],
        writes: [],
        writes_total: 0,
        message: "Nothing was persisted.",
      }),
    );
    expect(screen.getByText("succeeded")).toBeInTheDocument();
    expect(screen.getByText("Nothing was persisted.")).toBeInTheDocument();
    expect(screen.getByText(/would write 12 rows as csv/)).toBeInTheDocument();
    // A composed document is not a zero-row table and is not described as one.
    expect(
      screen.getByText(/would write a html document \(512 bytes\)/),
    ).toBeInTheDocument();
    expect(screen.getByText("computed 12 rows")).toBeInTheDocument();
  });

  it("reports a failed dry run with its log, which is the reason to have run it", () => {
    renderEditor();
    fireEvent.click(screen.getByRole("button", { name: "Dry run" }));

    act(() =>
      dryRun.mock.calls[0]![1].onSuccess({
        run_id: "run_2",
        status: "failed",
        error: "no such column: regoin",
        log: "half way",
        metrics: { steps: 12, duration_ms: 80, queries: 1, exports: 0 },
        outputs: [],
        writes: [],
        writes_total: 0,
        message: "The script raised this failure.",
      }),
    );
    expect(screen.getByText("failed")).toBeInTheDocument();
    expect(screen.getByText(/no such column: regoin/)).toBeInTheDocument();
    expect(screen.getByText("half way")).toBeInTheDocument();
  });

  it("asks for connections only when the live contract declares one", () => {
    renderEditor();
    expect(mockConnections).toHaveBeenCalledWith("script-001", false);

    cleanup();
    vi.clearAllMocks();
    mockSave.mockReturnValue({ mutate: save, isPending: false } as never);
    mockValidate.mockReturnValue({
      mutate: validate,
      isPending: false,
    } as never);
    mockDryRun.mockReturnValue({ mutate: dryRun, isPending: false } as never);
    mockConnections.mockReturnValue({
      data: undefined,
      isLoading: false,
      error: null,
    } as never);
    renderEditor(contract, [
      { name: "source", type: "connection", required: true },
    ]);
    expect(mockConnections).toHaveBeenCalledWith("script-001", true);
  });

  it("replaces the previous answer rather than stacking two reports on one editor", () => {
    renderEditor();
    fireEvent.click(screen.getByRole("button", { name: "Validate" }));
    act(() =>
      validate.mock.calls[0]![1].onSuccess({
        ok: true,
        findings: [],
        capabilities: [],
        connections: [],
        destinations: [],
        dynamic_connections: false,
        dynamic_destinations: false,
      }),
    );
    expect(screen.getByText("Parses")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Dry run" }));
    expect(screen.queryByText("Parses")).not.toBeInTheDocument();
  });

  it("reports a refused check in place, in the server's words", () => {
    renderEditor();
    fireEvent.click(screen.getByRole("button", { name: "Validate" }));

    act(() =>
      validate.mock.calls[0]![1].onError(new Error("script not found")),
    );
    expect(screen.getByText("script not found")).toBeInTheDocument();
  });
});

// A run and a dry run bind against the LIVE record's contract, which the detail
// route serves beside the source: it is the contract the code on screen was
// written against, and one form supplies both (#1406).
describe("ScriptSourceEditor: which contract a run binds", () => {
  it("builds the form from the live record's parameters", () => {
    renderEditor(
      { params: [{ name: "report_date", type: "date", required: true }] },
      [{ name: "region", type: "string", required: false }],
    );

    expect(screen.getByLabelText("region (optional)")).toBeInTheDocument();
    expect(screen.queryByLabelText("report_date")).not.toBeInTheDocument();
  });

  it("sends those values with the source it ran", () => {
    renderEditor({}, [{ name: "region", type: "string", required: true }]);
    fireEvent.change(screen.getByLabelText("region"), {
      target: { value: "west" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Dry run" }));

    expect(dryRun).toHaveBeenCalledWith(
      { source, params: { region: "west" }, allow_writes: false },
      expect.anything(),
    );
  });

  it("will not run or dry-run until a required value is supplied", () => {
    renderEditor({}, [{ name: "region", type: "string", required: true }]);

    expect(screen.getByRole("button", { name: "Dry run" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Run" })).toBeDisabled();
    expect(
      screen.getByText(/region is required before a run/),
    ).toBeInTheDocument();
  });
});

// Running the script is here rather than in a section of its own (#1406): a
// person debugging a script reads the code, runs it, and reads the output, and
// a button somewhere else on the page is a button somewhere other than the
// thing it executes.
describe("ScriptSourceEditor: running the saved version", () => {
  it("queues a run bound to the values on the one parameter form", () => {
    renderEditor({}, [{ name: "region", type: "string", required: true }]);
    fireEvent.change(screen.getByLabelText("region"), {
      target: { value: "west" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Run" }));

    expect(run).toHaveBeenCalledWith({ region: "west" }, expect.anything());
    // A run executes the SAVED version, so it sends no source: the text on
    // screen is what a dry run executes.
    expect(dryRun).not.toHaveBeenCalled();
  });

  it("reports what the queue said", () => {
    renderEditor();
    fireEvent.click(screen.getByRole("button", { name: "Run" }));
    act(() =>
      run.mock.calls[0]![1].onSuccess({ message: "Run queued as run-77." }),
    );

    expect(screen.getByText("Run queued as run-77.")).toBeInTheDocument();
  });

  it("reports a refused run in place, in the server's words", () => {
    renderEditor();
    fireEvent.click(screen.getByRole("button", { name: "Run" }));
    act(() =>
      run.mock.calls[0]![1].onError(new Error("the script is disabled")),
    );

    expect(screen.getByText("the script is disabled")).toBeInTheDocument();
  });

  // Run and Dry run sit side by side over one form, and the difference between
  // them is which text they execute. Somebody who edits, presses Run, and reads
  // output from the old code has been told nothing by a page that only said
  // "the saved version".
  it("names the version Run executes", () => {
    renderEditor();
    expect(
      screen.getByText(/Run executes version 2 — the latest saved one/),
    ).toBeInTheDocument();
  });

  it("says the edit on screen is not what Run executes", () => {
    renderEditor();
    expect(
      screen.queryByText(/The edit below is not saved/),
    ).not.toBeInTheDocument();

    fireEvent.change(screen.getByLabelText("Source text"), {
      target: { value: "print(1)\n" },
    });

    expect(
      screen.getByText(
        /The edit below is not saved, so Run still executes version 2/,
      ),
    ).toBeInTheDocument();
  });

  // The refusal is the run gate's own, carried on the contract and stated once
  // at the top of the page. A control that cannot work is worse than its
  // absence, so the button goes rather than being offered and failing.
  it("offers no Run at all on a script nothing would execute", () => {
    renderEditor({ refusal: "the script is disabled" });

    expect(
      screen.queryByRole("button", { name: "Run" }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByText(/there is no Run here until it is back in service/),
    ).toBeInTheDocument();
    // Editing, checking and saving are untouched: fixing the script is how it
    // comes back into service.
    expect(screen.getByRole("button", { name: "Dry run" })).toBeInTheDocument();
  });
});

// The version history is folded into this section behind a reveal (#1406). The
// editor above already holds the version that runs, so the history is the
// versions before it and is not what the page opens on.
describe("ScriptSourceEditor: the version history it folds in", () => {
  it("asks for nothing until the reveal is opened", () => {
    renderEditor();

    expect(mockVersions).not.toHaveBeenCalled();
    expect(
      screen.getByRole("button", { name: /Version history/ }),
    ).toHaveAttribute("aria-expanded", "false");
  });

  it("loads the versions once somebody opens it", () => {
    mockVersions.mockReturnValue({
      data: {
        data: [
          {
            id: "sver-1",
            script_id: "script-001",
            version: 1,
            source: "print('one')\n",
            author: "sarah.chen@example.com",
            author_roles: ["analyst"],
            status: "applied",
            created_at: "2026-07-14T09:00:00Z",
          },
        ],
        total: 1,
      },
      isLoading: false,
      error: null,
    } as never);
    renderEditor();
    fireEvent.click(screen.getByRole("button", { name: /Version history/ }));

    expect(mockVersions).toHaveBeenCalledWith("script-001", true);
    expect(screen.getByText("v1")).toBeInTheDocument();
    // Nothing opens by default: the version that runs is the text in the
    // editor above, and putting it on the page twice says nothing new.
    expect(screen.queryByText(/print\('one'\)/)).not.toBeInTheDocument();
  });
});

// The write barrier (#1664). A dry run refuses a platform.call that persists,
// so a landing pipeline is rehearsed without landing; the author lifts it for
// one run when a later step needs what an earlier one creates.
describe("ScriptSourceEditor: writing for real", () => {
  it("asks for no writes until the author ticks the control", () => {
    renderEditor();
    fireEvent.click(screen.getByLabelText(/Write for real/));
    fireEvent.click(screen.getByRole("button", { name: "Dry run" }));

    expect(dryRun).toHaveBeenCalledWith(
      { source, params: {}, allow_writes: true },
      expect.anything(),
    );
  });

  it("says which outputs a run allowed to write wrote, and where", () => {
    renderEditor();
    fireEvent.click(screen.getByLabelText(/Write for real/));
    fireEvent.click(screen.getByRole("button", { name: "Dry run" }));

    act(() =>
      dryRun.mock.calls[0]![1].onSuccess({
        run_id: "run_w",
        status: "succeeded",
        log: "",
        metrics: { steps: 40, duration_ms: 250, queries: 1, exports: 1 },
        outputs: [
          {
            name: "staging",
            destination: "resources",
            format: "jsonl",
            row_count: 3,
            bytes: 90,
            written: true,
            reference: "mcp:resource:res_1",
            table: "scratch.uploads.analyst_staging",
          },
        ],
        writes: [
          {
            tool: "manage_table",
            call: "manage_table action=register",
            count: 1,
          },
        ],
        writes_total: 1,
        message: "This dry run was run with allow_writes.",
      }),
    );
    expect(screen.getByText(/wrote 3 rows as jsonl/)).toBeInTheDocument();
    expect(screen.queryByText(/would write 3 rows/)).not.toBeInTheDocument();
    expect(screen.getByText("mcp:resource:res_1")).toBeInTheDocument();
    expect(
      screen.getByText("scratch.uploads.analyst_staging"),
    ).toBeInTheDocument();
  });

  it("clears the control after the run, so the next dry run is a rehearsal again", () => {
    renderEditor();
    const control = screen.getByLabelText(/Write for real/) as HTMLInputElement;
    fireEvent.click(control);
    fireEvent.click(screen.getByRole("button", { name: "Dry run" }));
    expect(control.checked).toBe(false);

    fireEvent.click(screen.getByRole("button", { name: "Dry run" }));
    expect(dryRun).toHaveBeenLastCalledWith(
      { source, params: {}, allow_writes: false },
      expect.anything(),
    );
  });

  it("names the call a refused dry run stopped at, and what to do about it", () => {
    renderEditor();
    fireEvent.click(screen.getByRole("button", { name: "Dry run" }));

    act(() =>
      dryRun.mock.calls[0]![1].onSuccess({
        run_id: "run_2",
        status: "failed",
        error:
          "Error in platform.call: manage_resource action=create persists outside this run",
        log: "starting",
        metrics: { steps: 12, duration_ms: 30, queries: 0, exports: 0 },
        outputs: [],
        writes: [],
        writes_total: 0,
        refused_write: {
          tool: "manage_resource",
          call: "manage_resource action=create",
        },
        message: "The dry run stopped at a call that persists.",
      }),
    );

    expect(screen.getByText(/This dry run stopped at/)).toBeInTheDocument();
    expect(
      screen.getByText("manage_resource action=create"),
    ).toBeInTheDocument();
    expect(screen.getByText(/Tick "Write for real"/)).toBeInTheDocument();
  });

  it("lists each call a run that was allowed to write persisted, and how often", () => {
    renderEditor();
    fireEvent.click(screen.getByRole("button", { name: "Dry run" }));

    act(() =>
      dryRun.mock.calls[0]![1].onSuccess({
        run_id: "run_3",
        status: "succeeded",
        log: "filed daily.csv",
        metrics: { steps: 900, duration_ms: 1200, queries: 1, exports: 0 },
        outputs: [],
        writes: [
          {
            tool: "manage_resource",
            call: "manage_resource action=create",
            count: 50,
          },
          {
            tool: "manage_table",
            call: "manage_table action=register",
            count: 1,
          },
        ],
        writes_total: 51,
        message: "This dry run was allowed to write.",
      }),
    );

    expect(screen.getByText("Persisted for real (51):")).toBeInTheDocument();
    expect(screen.getByText("50 times")).toBeInTheDocument();
    expect(screen.queryByText("1 times")).not.toBeInTheDocument();
    expect(
      screen.getByText("manage_resource action=create"),
    ).toBeInTheDocument();
    expect(
      screen.getByText("manage_table action=register"),
    ).toBeInTheDocument();
  });
});
