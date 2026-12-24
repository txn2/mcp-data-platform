import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, act, within, waitFor } from "@testing-library/react";
import type { Share } from "@/api/portal/types";

// What the dialog sends, captured at the hooks, so the tests assert on the
// request rather than on the rendered button alone.
const m = vi.hoisted(() => {
  const mutation = () => ({ mutate: vi.fn(), mutateAsync: vi.fn(() => Promise.resolve({})), isPending: false });
  return {
    sharing: { role: "owner", editors_share: true, owner_email: "owner@example.com" } as unknown,
    editorsShare: mutation(),
    shares: [] as unknown[],
    fileShares: [] as unknown[],
    createAsset: mutation(),
    createColl: mutation(),
    createPrompt: mutation(),
    createFile: mutation(),
    revoke: mutation(),
    revokeFile: mutation(),
    setPermission: mutation(),
    setFilePermission: mutation(),
    setLink: mutation(),
    removeLink: mutation(),
    channelShare: mutation(),
    fileChannel: mutation(),
    channels: [] as unknown[],
    personas: [] as { name: string; display_name: string; member_count?: number }[],
    directory: [] as { email: string; first_name?: string; last_name?: string; confirmed: boolean }[],
  };
});

vi.mock("@/api/portal/hooks", () => ({
  useAsset: () => ({ data: undefined }),
  useCollection: () => ({ data: undefined }),
  useAssetSharing: () => ({ data: m.sharing, isLoading: false }),
  useSetEditorsShare: () => m.editorsShare,
  useShares: (id: string) => ({ data: id ? m.shares : [], isLoading: false }),
  useCollectionShares: (id: string) => ({ data: id ? m.shares : [], isLoading: false }),
  usePromptShares: (id: string) => ({ data: id ? m.shares : [], isLoading: false }),
  useCreateShare: () => m.createAsset,
  useCreateCollectionShare: () => m.createColl,
  useCreatePromptShare: () => m.createPrompt,
  useRevokeShare: () => m.revoke,
  useSetSharePermission: () => m.setPermission,
  useSetGeneralLink: () => m.setLink,
  useRemoveGeneralLink: () => m.removeLink,
  usePortalChannels: () => ({ data: { channels: m.channels } }),
  useShareToChannel: () => m.channelShare,
  useSharePersonas: () => ({ data: { personas: m.personas } }),
  useDirectoryUsers: (q: string) => ({
    isSuccess: true,
    data: { users: m.directory.filter((u) => `${u.first_name ?? ""} ${u.last_name ?? ""} ${u.email}`.toLowerCase().includes(q.toLowerCase())) },
  }),
  useAccessRequests: () => ({ data: { requests: [] } }),
  useDecideAccessRequest: () => ({ mutateAsync: vi.fn(), isPending: false }),
}));

vi.mock("@/api/resources/hooks", () => ({ useResource: () => ({ data: undefined }) }));

vi.mock("@/api/resources/shares", () => ({
  useResourceShares: (id: string) => ({ data: id ? m.fileShares : [], isLoading: false }),
  useCreateResourceShare: () => m.createFile,
  useRevokeResourceShare: () => m.revokeFile,
  useSetResourceSharePermission: () => m.setFilePermission,
  usePostResourceToChannel: () => m.fileChannel,
}));

import { ShareDialog, type ShareTarget } from "./ShareDialog";
import { Toasts } from "@/components/ui/toast";
import { hushToast } from "@/lib/toast";
import { useAuthStore } from "@/stores/auth";

const OWNER = "owner@example.com";

function share(over: Partial<Share>): Share {
  return {
    id: "s", asset_id: "ast-1", token: "tok", created_by: OWNER, permission: "viewer", access_mode: "restricted",
    revoked: false, access_count: 0, created_at: "2026-10-01T12:00:00Z", ...over,
  };
}

function renderDialog(target: Partial<ShareTarget> = {}) {
  return render(
    <>
      <ShareDialog target={{ type: "asset", id: "ast-1", name: "Q3 revenue", ownerEmail: OWNER, ...target }} open onOpenChange={() => {}} />
      <Toasts />
    </>,
  );
}

/** type puts text in the search box and lets its debounce settle. */
async function type(text: string, box = screen.getAllByRole("combobox")[0]!) {
  vi.useFakeTimers();
  try {
    fireEvent.change(box, { target: { value: text } });
    await act(async () => {
      vi.advanceTimersByTime(300);
    });
  } finally {
    vi.useRealTimers();
  }
}

/** pick chooses the result whose text matches name. */
function pick(name: RegExp) {
  fireEvent.mouseDown(screen.getByRole("option", { name }));
}

/** openMenu opens a Radix menu from the keyboard: jsdom has no PointerEvent. */
function openMenu(trigger: HTMLElement) {
  fireEvent.keyDown(trigger, { key: "Enter" });
}

const BOX = "People, personas or an email address";
const chips = () => [...document.querySelectorAll<HTMLElement>("[data-slot=picker-chip]")];

/** answer presses a button of the question that is asked. */
async function answer(question: string, name: string) {
  fireEvent.click(within(await screen.findByRole("dialog", { name: question })).getByRole("button", { name }));
}

beforeEach(() => {
  act(() => hushToast());
  for (const k of Object.keys(m) as (keyof typeof m)[]) {
    const v = m[k] as { mutateAsync?: ReturnType<typeof vi.fn>; mutate?: ReturnType<typeof vi.fn> };
    v.mutateAsync?.mockClear();
    v.mutate?.mockClear();
  }
  m.shares = [];
  m.fileShares = [];
  m.channels = [];
  m.personas = [{ name: "finance", display_name: "Finance", member_count: 12 }];
  m.directory = [
    { email: OWNER, first_name: "Olive", last_name: "Owner", confirmed: true },
    { email: "fiona@example.com", first_name: "Fiona", last_name: "Field", confirmed: true },
    { email: "sam@example.com", first_name: "Sam", last_name: "Stone", confirmed: true },
  ];
  useAuthStore.setState({ user: { user_id: "u1", email: OWNER, roles: [] } as never });
});

describe("the Share view (#2291)", () => {
  it("opens on who has access, with one obvious way out", () => {
    m.channels = [{ name: "team", kind: "slack", mode: "", carries: "", targets: [{ id: "C1", name: "general" }] }];
    renderDialog();
    expect(screen.getByRole("heading", { name: "Share “Q3 revenue”" })).toBeInTheDocument();
    expect(screen.getByRole("combobox", { name: BOX })).toHaveFocus();
    expect(screen.getByText("Olive Owner (you)")).toBeInTheDocument();
    expect(screen.getByText("Owner")).toBeInTheDocument();
    expect(screen.getByText("Nobody else can open this yet.")).toBeInTheDocument();
    expect(screen.getByText("Only you can open this link. Add someone first, or change general access.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "General access: Only people added" })).toBeInTheDocument();
    for (const name of ["Copy link", "Post to a channel", "Done"]) expect(screen.getByRole("button", { name })).toBeInTheDocument();
    for (const name of [/create link/i, /^share$/i, /^post$/i]) expect(screen.queryByRole("button", { name })).not.toBeInTheDocument();
  });

  it("lists groups and people for two letters, and picking one starts adding", async () => {
    renderDialog();
    await type("fi");
    const list = screen.getByRole("listbox");
    expect(within(list).getByRole("option", { name: /Finance.*Persona · 12 people/ })).toBeInTheDocument();
    expect(within(list).getByRole("option", { name: /Fiona Field.*fiona@example\.com/ })).toBeInTheDocument();
    pick(/Fiona Field/);
    expect(chips()).toHaveLength(1);
    expect(screen.getByRole("checkbox", { name: /Tell them/ })).toBeChecked();
    expect(screen.getByTestId("tell-them")).toHaveTextContent("They will be notified in their Inbox, and by email if they have email turned on.");
    expect(screen.getByLabelText("Message")).toBeInTheDocument();
    expect(screen.getByText(/Up to 500 characters/)).toBeInTheDocument();
  });

  it("invites an address with no account as a guest who can only view", async () => {
    renderDialog();
    await type("dana@client.example.org");
    pick(/dana@client\.example\.org/);
    expect(chips()[0]).toHaveTextContent("dana@client.example.org· Guest");
    expect(screen.getByTestId("guest-note")).toHaveTextContent(
      "dana@client.example.org has no account here. They get an email with a link, and can only view.",
    );
    expect(screen.queryByRole("button", { name: /What they can do/ })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Share" }));
    await waitFor(() =>
      expect(m.createAsset.mutateAsync).toHaveBeenCalledWith({ assetId: "ast-1", shared_with_email: "dana@client.example.org", permission: "viewer" }),
    );
  });

  it("shares with three at once and says so", async () => {
    renderDialog();
    await type("fiona");
    pick(/Fiona Field/);
    const more = screen.getAllByRole("combobox")[0]!;
    await type("sam", more);
    pick(/Sam Stone/);
    await type("finance", more);
    pick(/Finance/);
    expect(chips()).toHaveLength(3);
    fireEvent.change(screen.getByLabelText("Message"), { target: { value: "  for Friday  " } });
    fireEvent.click(screen.getByRole("button", { name: "Share with 3" }));
    await waitFor(() => expect(m.createAsset.mutateAsync).toHaveBeenCalledTimes(3));
    expect(m.createAsset.mutateAsync).toHaveBeenCalledWith({ assetId: "ast-1", shared_with_persona: "finance", permission: "viewer", message: "for Friday" });
    expect(await screen.findByText("Shared with Fiona Field and 2 others. They were told.")).toBeInTheDocument();
    expect(screen.getByRole("combobox", { name: BOX })).toBeInTheDocument();
  });

  it("keeps a refused recipient with the server's words, and shares the rest", async () => {
    m.createAsset.mutateAsync.mockImplementation(((body: { shared_with_email?: string }) =>
      body.shared_with_email === "sam@example.com" ? Promise.reject(new Error("no persona of that name")) : Promise.resolve({})) as never);
    renderDialog();
    await type("fiona");
    pick(/Fiona Field/);
    await type("sam", screen.getAllByRole("combobox")[0]!);
    pick(/Sam Stone/);
    fireEvent.click(screen.getByRole("button", { name: "Share with 2" }));
    expect(await screen.findByTestId("share-refusal")).toHaveTextContent("Sam Stone was not added. no persona of that name");
    expect(screen.getByRole("button", { name: "Try again" })).toBeInTheDocument();
    expect(chips()).toHaveLength(1);
    m.createAsset.mutateAsync.mockImplementation((() => Promise.resolve({})) as never);
  });

  it("says how many a large persona reaches (#2906)", async () => {
    m.personas = [{ name: "finance", display_name: "Finance", member_count: 412 }];
    renderDialog();
    await type("finance");
    pick(/Finance/);
    expect(screen.getByTestId("tell-them")).toHaveTextContent("Up to 412 people get it in their Inbox. Email goes to the first 200, if they have email turned on.");
    fireEvent.click(screen.getByRole("button", { name: "Share" }));
    expect(await screen.findByText("Shared with Finance. They were told.")).toBeInTheDocument();
  });

  it("treats a pasted address as the person it belongs to, not as a guest", async () => {
    renderDialog();
    const box = screen.getByRole("combobox", { name: BOX });
    fireEvent.paste(box, { clipboardData: { getData: () => "fiona@example.com, dana@client.example.org" } });
    await waitFor(() => expect(chips()).toHaveLength(2));
    await waitFor(() => expect(chips()[0]).toHaveTextContent(/^FFFiona Field$|^Fiona Field$/));
    expect(screen.getByTestId("guest-note")).toHaveTextContent("dana@client.example.org has no account here.");
  });

  it("asks before several chosen people are lost, and shares with nobody left in the box", async () => {
    renderDialog();
    await type("fiona");
    pick(/Fiona Field/);
    await type("sam");
    pick(/Sam Stone/);
    await type("nobody at all");
    fireEvent.click(screen.getByRole("button", { name: "Share with 2" }));
    expect(m.createAsset.mutateAsync).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await answer("Leave without sharing?", "Leave");
    await waitFor(() => expect(chips()).toHaveLength(0));
  });

  it("shows the link in a box when the browser refuses to copy it", async () => {
    renderDialog();
    fireEvent.click(screen.getByRole("button", { name: "Copy link" }));
    expect(await screen.findByRole("textbox", { name: "Link" })).toHaveValue(`${window.location.origin}/portal/assets/ast-1`);
  });

  it("tells nobody and sends no message when Tell them is off", async () => {
    renderDialog();
    await type("fiona");
    pick(/Fiona Field/);
    fireEvent.change(screen.getByLabelText("Message"), { target: { value: "kept" } });
    fireEvent.click(screen.getByRole("checkbox", { name: /Tell them/ }));
    expect(screen.getByTestId("tell-them")).toHaveTextContent("They are not told. They find it under Shared with me.");
    expect(screen.queryByLabelText("Message")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Share" }));
    await waitFor(() =>
      expect(m.createAsset.mutateAsync).toHaveBeenCalledWith({ assetId: "ast-1", shared_with_email: "fiona@example.com", permission: "viewer", notify: false }),
    );
  });
});

describe("changing who has access (#2291)", () => {
  const fiona = share({ id: "g1", shared_with_email: "fiona@example.com", permission: "viewer" });

  it("changes a grant's permission at once", () => {
    m.shares = [fiona];
    renderDialog();
    openMenu(screen.getByRole("button", { name: "What Fiona Field can do: Can view" }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: /Can edit/ }));
    expect(m.setPermission.mutateAsync).toHaveBeenCalledWith({ shareId: "g1", permission: "editor" });
  });

  it("removes access, and Undo puts it back without a second email", async () => {
    m.shares = [share({ ...fiona, permission: "editor" })];
    renderDialog();
    openMenu(screen.getByRole("button", { name: /What Fiona Field can do/ }));
    fireEvent.click(screen.getByRole("menuitem", { name: "Remove access" }));
    expect(m.revoke.mutateAsync).toHaveBeenCalledWith("g1");
    fireEvent.click(await screen.findByRole("button", { name: "Undo" }));
    expect(m.createAsset.mutateAsync).toHaveBeenCalledWith({ assetId: "ast-1", shared_with_email: "fiona@example.com", permission: "editor", notify: false });
  });

  it("shows a guest's row with what a guest can do", () => {
    m.shares = [share({ id: "g2", shared_with_email: "dana@client.example.org" })];
    renderDialog();
    expect(screen.getByText("Guest, no account")).toBeInTheDocument();
    openMenu(screen.getByRole("button", { name: /What dana@client\.example\.org can do/ }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: /Can edit.*Needs an account first/ }));
    expect(m.setPermission.mutateAsync).not.toHaveBeenCalled();
  });

  it("names a group by its people, and keeps an old grant's countdown", () => {
    const soon = new Date(Date.now() + 3 * 24 * 3600 * 1000 + 3600 * 1000).toISOString();
    m.shares = [share({ id: "g3", shared_with_persona: "finance", expires_at: soon })];
    renderDialog();
    expect(screen.getByText("Persona · 12 people · Access ends in 3 days")).toBeInTheDocument();
  });
});

describe("editors sharing an asset (#2940)", () => {
  const EDITOR = "sam@example.com";
  const lee = share({ id: "lee", shared_with_email: "lee@example.com", created_by: EDITOR, mine: true });
  const group = share({ id: "grp", shared_with_persona: "finance", mine: false, created_at: "2026-10-02T12:00:00Z" });
  afterEach(() => {
    m.sharing = { role: "owner", editors_share: true, owner_email: OWNER };
    m.shares = [];
  });

  it("the owner turns it off, and sees whom an editor added", () => {
    m.shares = [lee, group];
    renderDialog();
    expect(screen.getAllByTestId("access-row")[1]).toHaveTextContent("Added by Sam Stone");
    fireEvent.click(screen.getByRole("button", { name: /More sharing settings/ }));
    fireEvent.click(screen.getByRole("checkbox", { name: /Editors can add people/ }));
    expect(m.editorsShare.mutate).toHaveBeenCalledWith(false, expect.anything());
  });

  it("an editor adds viewers, and removes only whom they added", async () => {
    useAuthStore.setState({ user: { user_id: "sam", email: EDITOR, roles: [], is_admin: false } });
    m.sharing = { role: "editor", editors_share: true, owner_email: OWNER };
    m.shares = [lee, group];
    m.directory = [{ email: "ann@example.com", first_name: "Ann", last_name: "Bell", confirmed: true }];
    renderDialog();
    const rows = screen.getAllByTestId("access-row");
    expect(rows[1]).toHaveTextContent("Added by you");
    expect(within(rows[2]!).queryByRole("button")).toBeNull();
    expect(screen.queryByText("General access")).toBeNull();
    expect(screen.queryByText("More sharing settings")).toBeNull();
    const menu = screen.getByRole("button", { name: /What lee@example.com can do/ });
    fireEvent.keyDown(menu, { key: "Enter" });
    expect(screen.getAllByRole("menuitem").map((i) => i.textContent)).toEqual(["Remove access"]);
    fireEvent.keyDown(screen.getByRole("menuitem"), { key: "Escape" });
    await type("ann", screen.getByRole("combobox", { hidden: true, name: BOX }));
    pick(/Ann Bell/);
    expect(screen.getByText(`People you add can view. ${OWNER}, the owner, decides who can edit.`)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /What they can do/ })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Share" }));
    await waitFor(() => expect(m.createAsset.mutateAsync).toHaveBeenCalledWith({ assetId: "ast-1", shared_with_email: "ann@example.com", permission: "viewer" }));
  });

  it("an editor whose owner shares alone is told whom to ask", () => {
    m.sharing = { role: "none", editors_share: false, owner_email: OWNER };
    renderDialog();
    expect(screen.getByText("Only the owner, Olive Owner, can add people.")).toBeInTheDocument();
    expect(screen.getByText("Copying this link does not give anyone new access. Olive Owner, the owner, decides who can open this.")).toBeInTheDocument();
    expect(screen.queryByRole("combobox")).toBeNull();
  });
});

describe("sharing with someone who has access (#2947)", () => {
  afterEach(() => {
    m.shares = [];
    m.revoke.mutateAsync.mockImplementation(() => Promise.resolve({}));
  });

  it("says so in the list, and leaves the change to People with access", async () => {
    m.shares = [share({ id: "lee", shared_with_email: "lee@example.com", permission: "editor" })];
    m.directory = [{ email: "lee@example.com", first_name: "Lee", last_name: "Park", confirmed: true }];
    renderDialog();
    await type("lee");
    expect(screen.getByRole("option", { name: /Lee Park.*Can edit already/ })).toHaveAttribute("aria-disabled", "true");
    pick(/Lee Park/);
    expect(chips()).toHaveLength(0);
    openMenu(screen.getByRole("button", { name: "What Lee Park can do: Can edit", hidden: true }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: /Can view/ }));
    await waitFor(() => expect(m.setPermission.mutateAsync).toHaveBeenCalledWith({ shareId: "lee", permission: "viewer" }));
  });

  it("lists a person once, removes every share with them, and says what still opens it", async () => {
    m.shares = [
      share({ id: "one", shared_with_email: "lee@example.com" }),
      share({ id: "two", shared_with_email: "Lee@example.com", permission: "editor", created_at: "2026-10-02T12:00:00Z" }),
    ];
    m.revoke.mutateAsync.mockImplementation(() => Promise.resolve({ status: "revoked", still_opens: ["the finance group has access"] }));
    renderDialog();
    expect(screen.getAllByTestId("access-row")).toHaveLength(2);
    fireEvent.keyDown(screen.getByRole("button", { name: /can do: Can edit/ }), { key: "Enter" });
    fireEvent.click(screen.getByRole("menuitem", { name: "Remove access" }));
    expect(await screen.findByText(/They can still open this: the finance group has access\./)).toBeInTheDocument();
    expect(m.revoke.mutateAsync.mock.calls.map((c) => (c as unknown[])[0])).toEqual(["one", "two"]);
  });

  it("does the same for a collection (#3187)", async () => {
    m.shares = [share({ id: "lee", shared_with_email: "lee@example.com" })];
    m.directory = [{ email: "lee@example.com", first_name: "Lee", last_name: "Park", confirmed: true }];
    m.revoke.mutateAsync.mockImplementation(() => Promise.resolve({ status: "revoked", still_opens: ["the finance group has access"] }));
    renderDialog({ type: "collection", id: "c1" });
    fireEvent.keyDown(screen.getByRole("button", { name: /can do: Can view/ }), { key: "Enter" });
    fireEvent.click(screen.getByRole("menuitem", { name: "Remove access" }));
    expect(await screen.findByText(/They can still open this: the finance group has access\./)).toBeInTheDocument();
    await type("lee");
    expect(screen.getByRole("option", { name: /Lee Park.*Can view already/ })).toHaveAttribute("aria-disabled", "true");
  });
});

describe("General access (#2291)", () => {
  function chooseMode(from: string, to: string) {
    openMenu(screen.getByRole("button", { name: `General access: ${from}` }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: new RegExp(to) }));
  }

  it("makes the one link anyone can open, with the default lifetime, only once asked", async () => {
    renderDialog();
    chooseMode("Only people added", "Anyone with the link");
    const question = await screen.findByRole("dialog", { name: "Let anyone with the link open this?" });
    expect(question).toHaveTextContent("can view Q3 revenue without signing in, and can forward it");
    expect(m.setLink.mutateAsync).not.toHaveBeenCalled();
    await answer("Let anyone with the link open this?", "Turn on");
    expect(m.setLink.mutateAsync).toHaveBeenCalledWith({ target: { type: "asset", id: "ast-1" }, access_mode: "public", expires_in: "24h" });
  });

  it("changes the same link to signed-in people, and removes it for Only people added", async () => {
    m.shares = [share({ id: "l1", access_mode: "public", expires_at: "2099-01-01T12:00:00Z", notice_text: "Board only" })];
    const { unmount } = renderDialog();
    expect(screen.getByTestId("general-sentence")).toHaveTextContent("No sign-in. Anyone the link is forwarded to can open it.");
    expect(screen.getByRole("button", { name: "Copy link" }).className).toContain("bg-primary");
    expect(screen.getByTestId("link-settings")).toHaveTextContent(/Link stops working\w+ \d+, (2099|2098)/);
    chooseMode("Anyone with the link", "Anyone who can sign in");
    expect(m.setLink.mutateAsync).not.toHaveBeenCalled();
    await answer("Ask people to sign in?", "Ask for sign-in");
    expect(m.setLink.mutateAsync).toHaveBeenCalledWith({ target: { type: "asset", id: "ast-1" }, access_mode: "authenticated" });
    unmount();

    m.shares = [share({ id: "l1", access_mode: "authenticated" })];
    renderDialog();
    chooseMode("Anyone who can sign in", "Only people added");
    expect(m.removeLink.mutateAsync).not.toHaveBeenCalled();
    await answer("Stop the link working?", "Stop the link");
    expect(m.removeLink.mutateAsync).toHaveBeenCalledWith({ type: "asset", id: "ast-1" });
  });

  it("edits the banner the shared page shows", () => {
    m.shares = [share({ id: "l1", access_mode: "authenticated", notice_text: "Proprietary" })];
    renderDialog();
    expect(screen.getByTestId("banner-text")).toHaveTextContent("Proprietary");
    fireEvent.click(screen.getByRole("button", { name: "Edit the notice on the shared page" }));
    fireEvent.change(screen.getByLabelText("Notice on the shared page"), { target: { value: "Board only " } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(m.setLink.mutateAsync).toHaveBeenCalledWith({
      target: { type: "asset", id: "ast-1" }, access_mode: "authenticated", notice_text: "Board only", hide_expiration: false,
    });
  });

  it("lists links made before an item had one, apart from the general one", async () => {
    m.shares = [
      share({ id: "old", access_mode: "authenticated", created_at: "2026-09-01T12:00:00Z", access_count: 4 }),
      share({ id: "new", access_mode: "authenticated", created_at: "2026-10-01T12:00:00Z" }),
    ];
    renderDialog();
    fireEvent.click(screen.getByRole("button", { name: /More sharing settings.*1 older link/ }));
    expect(screen.getByTestId("other-link")).toHaveTextContent("Anyone who can sign inOpened 4 times");
    fireEvent.click(within(screen.getByTestId("other-link")).getByRole("button", { name: /Stop link/ }));
    expect(m.revoke.mutateAsync).not.toHaveBeenCalled();
    await answer("Stop this older link?", "Stop the link");
    expect(m.revoke.mutateAsync).toHaveBeenCalledWith("old");
  });
});

async function chooseChannel() {
  await type("general", screen.getByRole("combobox", { name: "Channel" }));
  pick(/#general.*Slack/);
}

describe("posting to a channel (#2291)", () => {
  beforeEach(() => {
    m.channels = [{ name: "team", kind: "slack", mode: "", carries: "", targets: [{ id: "C1", name: "general" }] }];
  });

  it("posts from its own view and returns to the Share view", async () => {
    m.channelShare.mutate.mockImplementation(((_b: unknown, h: { onSuccess: (r: unknown) => void }) => h.onSuccess({ queued: 1 })) as never);
    renderDialog();
    fireEvent.click(screen.getByRole("button", { name: "Post to a channel" }));
    expect(screen.getByRole("heading", { name: "Post to a channel" })).toBeInTheDocument();
    await chooseChannel();
    fireEvent.change(screen.getByLabelText("Message above the link"), { target: { value: "Numbers are in" } });
    expect(screen.getByTestId("post-preview")).toHaveTextContent("Numbers are in");
    expect(screen.getByText(/Everyone in the channel sees the title and picture/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Post to #general" }));
    expect(m.channelShare.mutate).toHaveBeenCalledWith(
      { assetId: "ast-1", channel: "team", target: "C1", message: "Numbers are in", access_mode: "authenticated", expires_in: undefined },
      expect.anything(),
    );
    expect(await screen.findByText("Posted to #general")).toBeInTheDocument();
    expect(screen.getByRole("combobox", { name: BOX })).toBeInTheDocument();
    m.channelShare.mutate.mockReset();
  });

  it("lists a post and stops its link after the confirm", async () => {
    m.shares = [share({ id: "p1", access_mode: "authenticated", origin: "channel_post", posted_to: "#general (team)", access_count: 1 })];
    renderDialog();
    fireEvent.click(screen.getByRole("button", { name: /More sharing settings.*1 channel post/ }));
    const row = screen.getByTestId("posted-row");
    expect(row).toHaveTextContent("#general");
    expect(row).toHaveTextContent(/Slack · posted .+ · opened 1 time/);
    fireEvent.click(within(row).getByRole("button", { name: /Stop link/ }));
    expect(await screen.findByRole("dialog", { name: "Stop the link posted in #general?" })).toHaveTextContent("its link stops working");
    expect(m.revoke.mutateAsync).not.toHaveBeenCalled();
    await answer("Stop the link posted in #general?", "Stop the link");
    expect(m.revoke.mutateAsync).toHaveBeenCalledWith("p1");
  });

  it("keeps the form and says why when the post is refused", async () => {
    m.channelShare.mutate.mockImplementation(((_b: unknown, h: { onError: (e: unknown) => void }) => h.onError(new Error("the bot left the channel"))) as never);
    renderDialog();
    fireEvent.click(screen.getByRole("button", { name: "Post to a channel" }));
    await chooseChannel();
    fireEvent.click(screen.getByRole("button", { name: "Post to #general" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("the bot left the channel");
    expect(screen.getByRole("heading", { name: "Post to a channel" })).toBeInTheDocument();
    m.channelShare.mutate.mockReset();
  });
});

describe("what each kind of item offers (#2291)", () => {
  beforeEach(() => {
    m.channels = [{ name: "team", kind: "slack", mode: "", carries: "", targets: [{ id: "C1", name: "general" }] }];
  });

  it("a collection has general access and no channel", () => {
    renderDialog({ type: "collection", id: "c1" });
    expect(screen.getByRole("button", { name: /General access/ })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Post to a channel" })).not.toBeInTheDocument();
  });

  it("a prompt has neither", () => {
    renderDialog({ type: "prompt", id: "p1" });
    expect(screen.queryByRole("button", { name: /General access/ })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Post to a channel" })).not.toBeInTheDocument();
  });

  it("a file has no general access, and is posted for the people who can open it", () => {
    m.fileShares = [share({ id: "f1", resource_id: "r1", shared_with_email: "fiona@example.com" })];
    renderDialog({ type: "resource", id: "r1" });
    expect(screen.queryByRole("button", { name: /General access/ })).not.toBeInTheDocument();
    openMenu(screen.getByRole("button", { name: /What Fiona Field can do/ }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: /Can edit/ }));
    expect(m.setFilePermission.mutateAsync).toHaveBeenCalledWith({ shareId: "f1", permission: "editor" });
    fireEvent.click(screen.getByRole("button", { name: "Post to a channel" }));
    fireEvent.keyDown(screen.getByRole("combobox", { name: /Who can open the link/ }), { key: "Enter" });
    expect(screen.getByRole("option", { name: "Only people with access" })).toBeInTheDocument();
  });
});
