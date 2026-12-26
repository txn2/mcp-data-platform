import { removedText } from "./model";
import { readFileSync } from "node:fs";
import path from "node:path";
import { describe, it, expect } from "vitest";
import type { Share } from "@/api/portal/types";
import {
  accessEnds,
  endOf,
  expiresIn,
  tooMany,
  whoOpens,
  wider,
  generalMode,
  groupShares,
  guestNote,
  isGeneralLink,
  MAX_EMAILED,
  opened,
  sharedWith,
  tellThem,
} from "./model";
import { postedWhere } from "./postedWhere";
import { destinations } from "./destinations";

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
    expect(accessEnds("2026-10-28T13:00:00Z", NOW)).toBe("Access expires in 3 days");
    expect(accessEnds("2026-10-26T11:00:00Z", NOW)).toBe("Access expires in 23 hours");
    expect(accessEnds("2026-10-25T12:30:00Z", NOW)).toBe("Access expires within the hour");
    expect(accessEnds("2026-10-25T11:00:00Z", NOW)).toBe("Access expired");
  });

  it("counts opens and recipients the way a person says them", () => {
    expect(opened(0)).toBe("not opened yet");
    expect(opened(1)).toBe("opened 1 time");
    expect(opened(4)).toBe("opened 4 times");
    expect(sharedWith(["Ann"])).toBe("Shared with Ann");
    expect(sharedWith(["Ann", "Bo"])).toBe("Shared with Ann and 1 other");
    expect(sharedWith(["Ann", "Bo", "Cy"])).toBe("Shared with Ann and 2 others");
  });

  it("tells a guest's sharer what the guest gets, a file's differently", () => {
    expect(guestNote(["d@x.org"], false)).toBe("d@x.org does not have an account yet. They will get an email with a link and can only view.");
    expect(guestNote(["d@x.org", "e@x.org"], true)).toBe("2 of these addresses do not have an account yet. They will get an email and can open this after they have an account.");
    expect(guestNote(["d@x.org"], false, true)).toContain("Everyone else on the list can edit.");
  });

  it("never says that fewer people can open the link than can", () => {
    expect(whoOpens("public", { alone: true, general: true })).toBe("Anyone with this link can open it without signing in.");
    expect(whoOpens("authenticated", { alone: true, general: true })).toBe("Anyone with an account here can open this link.");
    expect(whoOpens("none", { alone: false, general: true })).toBe("Only the people and personas above can open this link.");
    expect(whoOpens("none", { alone: true, general: false })).toBe("Only you can open this link. Add someone first.");
  });

  it("counts the posted and older links that let in more than General access", () => {
    const groups = { posts: [share({ access_mode: "public" }), share({})], otherLinks: [share({ access_mode: "public" })] };
    expect(wider(groups, "none")).toEqual({ public: 2, authenticated: 1 });
    expect(wider(groups, "authenticated")).toEqual({ public: 2, authenticated: 0 });
    expect(wider(groups, "public")).toEqual({ public: 0, authenticated: 0 });
  });

  it("keeps a link that has ended in view until there is another", () => {
    const old = share({ id: "ended", access_mode: "public", expires_at: "2026-10-24T00:00:00Z" });
    expect(groupShares([old], NOW)).toMatchObject({ link: undefined, ended: { id: "ended" }, otherLinks: [] });
    expect(groupShares([old, share({ id: "new" })], NOW)).toMatchObject({ link: { id: "new" }, ended: undefined });
    expect(groupShares([{ ...old, revoked: true }], NOW).ended).toBeUndefined();
  });

  it("sends an end as the length of time the server takes", () => {
    expect(expiresIn({ after: "168h", date: "" }, NOW)).toBe("168h");
    const at = new Date(NOW + 90 * 60_000);
    const local = new Date(at.getTime() - at.getTimezoneOffset() * 60_000).toISOString().slice(0, 16);
    expect(expiresIn({ after: "date", date: local }, NOW)).toBe("5400s");
    expect(endOf({ after: "date", date: "" }, NOW)).toBeNull();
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
    expect(tellThem({ people: 1, guests: 0 }, true)).toBe("They will be notified in their Inbox and by email.");
    expect(tellThem({ people: 260, guests: 0 }, true)).toBe("Up to 260 people will be notified in their Inbox. Emails are sent to the first 200.");
    expect(tellThem({ people: 1, guests: 1 }, true)).toBe("They will get an email.");
    expect(tellThem({ people: 1, guests: 0 }, false)).toBe("They will not be notified. They can find it under Shared with me.");
    expect(tellThem({ people: 2, guests: 1 }, false)).toContain("No one will be notified. Guests need the email, because it contains their link.");
  });

  it("adds 50 at a time", () => {
    expect(tooMany(50)).toBe("");
    expect(tooMany(52)).toBe("You can add up to 50 at a time. Remove 2, or add a persona.");
  });
});

describe("what a change of access says (#2947)", () => {
  it("names what still lets someone in", () => {
    expect(removedText("Lee", undefined)).toBe("Removed Lee");
    expect(removedText("Lee", { status: "revoked", still_opens: ["it is in a collection shared with them"] })).toBe("Removed Lee. They still have access: it is in a collection shared with them.");
    expect(removedText("Lee", { status: "revoked", still_opens: ["they are the owner", "it is available to anyone with the link"] })).toBe(
      "Removed Lee. They still have access: they are the owner; it is available to anyone with the link.",
    );
    expect(removedText("Lee", { status: "revoked", unchecked: true })).toContain("could not be checked");
  });
});
