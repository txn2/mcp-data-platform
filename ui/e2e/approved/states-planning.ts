import type { ApprovedState } from "./states";

// Start dates (#3591), the dates of a project (#3592), and planned work on
// its Timeline (#3594). The projects are in src/mocks/data/planStore.ts.

const kept = { "mock-plan": "1" };
const HARBOR = "/portal/projects/prj_harbor";
const NEW = { name: /^(New date)$/ };

export const planning: ApprovedState[] = [
  { ticket: 3594, name: "timeline-planned", path: `${HARBOR}/timeline?view=time`, shows: "Landlord inspection", kept, height: 1500, tall: 2000 },
  { ticket: 3594, name: "timeline-planned-90-days", path: `${HARBOR}/timeline?view=time&range=90`, shows: "Yearly audit", kept, height: 1300, tall: 1900 },
  { ticket: 3594, name: "timeline-planned-7-days", path: `${HARBOR}/timeline?view=time&range=7`, shows: "Order the tills", kept, height: 1300, tall: 1900 },
  { ticket: 3594, name: "timeline-planned-list", path: `${HARBOR}/timeline?view=log`, shows: "Coming up", kept, height: 1500, tall: 1900 },
  { ticket: 3594, name: "timeline-no-dates", path: "/portal/projects/prj_undated/timeline?view=time", shows: "have no dates", kept, tall: 1100 },
  { ticket: 3594, name: "timeline-longest-names", path: "/portal/projects/prj_names/timeline?view=time", shows: "Coming up", kept, height: 1200, tall: 1900 },
  { ticket: 3592, name: "dates-in-details", path: `${HARBOR}/details`, shows: "Landlord inspection", kept, height: 1300, tall: 2400 },
  { ticket: 3592, name: "dates-none", path: "/portal/projects/prj_undated/details", shows: "Add the days your work is planned around", kept, height: 1300, tall: 2400 },
  { ticket: 3592, name: "dates-of-a-sub-project", path: "/portal/projects/prj_permits/details", shows: "From the project", kept, height: 1300, tall: 2400 },
  { ticket: 3592, name: "dates-for-a-viewer", path: "/portal/projects/prj_pier/details", shows: "Landlord inspection", kept, height: 1300, tall: 2400 },
  { ticket: 3592, name: "date-new", path: `${HARBOR}/details`, shows: "Landlord inspection", kept, then: (page) => page.getByRole("button", NEW).click() },
  { ticket: 3592, name: "date-change", path: `${HARBOR}/details`, shows: "Landlord inspection", kept, then: (page) => page.getByRole("button", { name: "Change Supplier closed" }).click() },
  { ticket: 3591, name: "work-item-with-start", path: `${HARBOR}/work/OPS-12`, shows: "Order the tills", kept, height: 1100, tall: 1500 },
  { ticket: 3591, name: "work-item-set-dates", path: `${HARBOR}/work/OPS-12`, shows: "Order the tills", kept, then: (page) => page.getByRole("button", { name: "Change due date" }).click() },
  {
    ticket: 3591, name: "work-item-start-after-due", path: `${HARBOR}/work/OPS-12`, shows: "Order the tills", kept,
    then: async (page) => {
      await page.getByRole("button", { name: "Change due date" }).click();
      await page.getByRole("textbox", { name: "Start date" }).fill("2026-12-20");
      await page.getByRole("button", { name: "Save" }).click();
    },
  },
  { ticket: 3591, name: "new-work-item-with-start", path: `${HARBOR}/work?new=item`, shows: "Create work item", kept, height: 1000 },
  { ticket: 3591, name: "new-epic-with-start", path: `${HARBOR}/work?new=epic`, shows: "Create epic", kept, height: 1100 },
  { ticket: 3598, name: "inbox-timeline", path: "/portal/feedback?view=time#timeline", shows: "Coming up", kept, height: 1500, tall: 2200 },
  { ticket: 3598, name: "inbox-timeline-list", path: "/portal/feedback?view=log#timeline", shows: "Coming up", kept, height: 1300, tall: 1700 },
  { ticket: 3598, name: "inbox-timeline-nothing", path: "/portal/feedback#timeline", shows: "Nothing here yet", kept: { "mock-plan": "none" } },
];
