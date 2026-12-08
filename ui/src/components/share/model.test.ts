import { changeNote, removedText } from "./model";
import { readFileSync } from "node:fs";
import path from "node:path";
import { describe, it, expect } from "vitest";
import type { Share } from "@/api/portal/types";
import {
  accessEnds,
  generalMode,
  groupShares,
  guestNote,
  highlight,
  initials,
  isGeneralLink,
  MAX_EMAILED,
  opened,
  sharedWith,
  tellThem,
  tintFor,
  TINTS,
  toldAfter,
} from "./model";
import { postedWhere } from "./PostedToChannels";
import { destinations } from "./ChannelView";

const NOW = Date.parse("2026-10-25T12:00:00Z");

function share(over: Partial<Share>): Share {
  return {
    id: "s", asset_id: "a", token: "t", created_by: "o@example.com", permission: "viewer", access_mode: "authenticated",
    revoked: false, access_count: 0, created_at: "2026-10-01T12:00:00Z", ...over,
  };
}

describe("reading an item's shares (#2291)", () => {
  it("is the server's rule for the general link", () => {
    expect(isGeneralLink(share({}), NOW)).toBe(true);
    expect(isGeneralLink(share({ shared_with_email: "a@example.com" }), NOW)).toBe(false);
    expect(isGeneralLink(share({ origin: "channel_post" }), NOW)).toBe(false);
    expect(isGeneralLink(share({ posted_to: "#x (team)" }), NOW)).toBe(false);
    expect(isGeneralLink(share({ revoked: true }), NOW)).toBe(false);
    expect(isGeneralLink(share({ access_mode: "public", expires_at: "2026-10-24T00:00:00Z" }), NOW)).toBe(false);
  });

  it("sorts grants oldest first, keeps the newest link, and lists the others and the posts apart", () => {
    const g = groupShares(
      [
        share({ id: "g2", shared_with_email: "b@example.com", created_at: "2026-10-03T00:00:00Z" }),
        share({ id: "g1", shared_with_persona: "finance", created_at: "2026-10-02T00:00:00Z" }),
        share({ id: "l-old", created_at: "2026-09-01T00:00:00Z" }),
        share({ id: "l-new", created_at: "2026-10-01T00:00:00Z" }),
        share({ id: "p", origin: "channel_post", posted_to: "#general (team)" }),
        share({ id: "gone", shared_with_email: "c@example.com", revoked: true }),
      ],
      NOW,
    );
    expect(g.grants.map((s) => s.id)).toEqual(["g1", "g2"]);
    expect(g.link?.id).toBe("l-new");
    expect(g.otherLinks.map((s) => s.id)).toEqual(["l-old"]);
    expect(g.posts.map((s) => s.id)).toEqual(["p"]);
    expect(generalMode(g.link)).toBe("authenticated");
    expect(generalMode(share({ access_mode: "public" }))).toBe("public");
    expect(generalMode(undefined)).toBe("none");
  });
});

describe("the dialog's words (#2291)", () => {
  it("says how long access lasts only when it ends", () => {
    expect(accessEnds(undefined, NOW)).toBe("");
    expect(accessEnds("2026-10-28T13:00:00Z", NOW)).toBe("Access ends in 3 days");
    expect(accessEnds("2026-10-26T11:00:00Z", NOW)).toBe("Access ends in 23 hours");
    expect(accessEnds("2026-10-25T12:30:00Z", NOW)).toBe("Access ends within the hour");
    expect(accessEnds("2026-10-25T11:00:00Z", NOW)).toBe("Access has ended");
  });

  it("counts opens and recipients the way a person says them", () => {
    expect(opened(0)).toBe("");
    expect(opened(1)).toBe("opened once");
    expect(opened(4)).toBe("opened 4 times");
    expect(sharedWith(["Ann"])).toBe("Shared with Ann");
    expect(sharedWith(["Ann", "Bo"])).toBe("Shared with Ann and 1 other");
    expect(sharedWith(["Ann", "Bo", "Cy"])).toBe("Shared with Ann and 2 others");
  });

  it("tells a guest's sharer what the guest gets, a file's differently", () => {
    expect(guestNote(["d@x.org"], false)).toBe(
      "d@x.org doesn’t have an account. They’ll get an email with a link to view it. Guests can view but not edit.",
    );
    expect(guestNote(["d@x.org", "e@x.org"], true)).toMatch(/^2 people don’t have an account\. They’ll get an email, and can open it once they have an account\./);
  });

  it("marks a person by their initials in a tint that stays theirs", () => {
    expect(initials("Fiona May Field", "f@example.com")).toBe("FF");
    expect(initials("Fiona", "f@example.com")).toBe("F");
    expect(initials("", "dana@example.org")).toBe("D");
    expect(tintFor("fiona@example.com")).toBe(tintFor("fiona@example.com"));
    expect(TINTS).toContain(tintFor("anyone"));
    expect(highlight("Finance", "fin")).toEqual(["", "Fin", "ance"]);
    expect(highlight("Finance", "zz")).toEqual(["Finance", "", ""]);
  });
});

describe("where a post went (#2291)", () => {
  const channels = [
    { name: "team", kind: "slack", mode: "", carries: "", targets: [{ id: "C1", name: "general" }] },
    { name: "ops-mail", kind: "email", mode: "", carries: "", targets: [] },
    { name: "hooks", kind: "webhook", mode: "", carries: "", targets: [] },
  ];

  it("reads an asset's post, a file's, and a channel's own", () => {
    expect(postedWhere("#general (team)", channels)).toEqual({ channel: "#general", kind: "Slack" });
    expect(postedWhere("C1 on team", channels)).toEqual({ channel: "#general", kind: "Slack" });
    expect(postedWhere("ops-mail", channels)).toEqual({ channel: "ops-mail", kind: "Email" });
    expect(postedWhere("hooks", channels)).toEqual({ channel: "#hooks", kind: "Webhook" });
    expect(postedWhere("gone", channels)).toEqual({ channel: "#gone", kind: "" });
  });

  it("offers a bot whose chat channels could not be read, disabled with why", () => {
    const out = destinations([
      ...channels,
      { name: "mm", kind: "mattermost", mode: "", carries: "", targets: [], targets_error: "token expired" },
      { name: "silent", kind: "slack", mode: "", carries: "", targets: [] },
    ]);
    expect(out.map((d) => `${d.label} · ${d.kind}`)).toEqual(["ops-mail · Email", "mm · Mattermost", "#general · Slack", "#hooks · Webhook"]);
    expect(out.find((d) => d.channel === "mm")?.unavailable).toBe("token expired");
  });

  it("offers each chat channel of a shared bot once, through the channel addressed to it (#2770)", () => {
    const bot = [
      { id: "ops", name: "Ops" },
      { id: "sales", name: "Sales" },
      { id: "town", name: "Town Square" },
    ];
    const mm = (name: string, target?: string) => ({ name, kind: "mattermost", mode: "", carries: "", target, targets: bot });
    const out = destinations([
      mm("mm-sales", "sales"),
      mm("mm-ops", "ops"),
      mm("mm-bot"),
      { name: "team", kind: "slack", mode: "", carries: "", target: "ops", targets: [{ id: "ops", name: "Ops" }] },
    ]);
    expect(out.map((d) => `${d.label} · ${d.kind}`)).toEqual([
      "#Ops · Mattermost",
      "#Sales · Mattermost",
      "#Town Square · Mattermost",
      "#Ops · Slack",
    ]);
    const via = Object.fromEntries(out.filter((d) => d.kind === "Mattermost").map((d) => [d.target, d.channel]));
    expect(via).toEqual({ ops: "mm-ops", sales: "mm-sales", town: "mm-sales" });
    expect(new Set(out.map((d) => d.key)).size).toBe(out.length);
  });
});

describe("Tell them (#2906)", () => {
  it("is the cap pkg/notification emails one share's people to", () => {
    const enqueue = readFileSync(path.resolve(__dirname, "../../../../pkg/notification/enqueue.go"), "utf8");
    expect(/const maxFanout = (\d+)/.exec(enqueue)?.[1]).toBe(String(MAX_EMAILED));
  });

  it("says who a share tells and how", () => {
    expect(tellThem([{ name: "Ann" }], true)).toBe("They get it in their Inbox, and by email where their own settings allow.");
    expect(tellThem([{ name: "Finance", count: 12 }], true)).toBe(
      "All 12 people in Finance get it in their Inbox, and by email where their own settings allow.",
    );
    expect(tellThem([{ name: "Solo", count: 1 }], true)).toBe(
      "All 1 person in Solo get it in their Inbox, and by email where their own settings allow.",
    );
    expect(tellThem([{ name: "Everyone", count: 260 }], true)).toBe(
      "All 260 people in Everyone get it in their Inbox. Email goes to 200 of them at most, so 60 or more see it in their Inbox only.",
    );
    expect(tellThem([{ name: "Ann" }, { name: "Finance", count: 12 }], true)).toBe(
      "They get it in their Inbox, and by email where their own settings allow.",
    );
    expect(tellThem([{ name: "Ann" }], false)).toBe("Nobody is told. They find it in Shared with me.");
  });

  it("says after the share who was told", () => {
    expect(toldAfter([{ name: "Ann" }], true)).toBe("Ann was told.");
    expect(toldAfter([{ name: "Finance", count: 40 }], true)).toBe("All 40 people were told.");
    expect(toldAfter([{ name: "Solo", count: 1 }], true)).toBe("The 1 person was told.");
    expect(toldAfter([{ name: "Ann" }, { name: "Bo" }], true)).toBe("Everyone was told.");
    expect(toldAfter([{ name: "Ann" }], false)).toBe("");
    expect(toldAfter([], true)).toBe("");
  });
});

describe("what a change of access says (#2947)", () => {
  it("names what still lets someone in", () => {
    expect(removedText("Lee", undefined)).toBe("Removed Lee");
    expect(removedText("Lee", { status: "revoked", still_opens: ["through a collection"] })).toBe("Removed Lee. They can still open this through a collection.");
    expect(removedText("Lee", { status: "revoked", still_opens: ["they own it", "anyone with its link can"] })).toBe(
      "Removed Lee. They can still open this: they own it; anyone with its link can.",
    );
    expect(removedText("Lee", { status: "revoked", unchecked: true })).toContain("could not be checked");
  });
  it("marks only a lowering", () => {
    expect(changeNote("Lee", "viewer", "editor")).toEqual({ text: "Lee can view this now. Saving changes that to Can edit.", lowers: false });
    expect(changeNote("Lee", "editor", "viewer").lowers).toBe(true);
  });
});
