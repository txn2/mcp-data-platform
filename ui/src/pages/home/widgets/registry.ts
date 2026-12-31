import type { Widget } from "./contract";
import { applications } from "./applications";
import { assets } from "./assets";
import { automations } from "./automations";
import { calendar } from "./calendar";
import { drafts } from "./drafts";
import { favorites } from "./favorites";
import { knowledge } from "./knowledge";
import { projects } from "./projects";
import { prompts } from "./prompts";
import { recent } from "./recent";
import { report } from "./report";
import { resources } from "./resources";
import { shared } from "./shared";
import { sharedSites } from "./shared_sites";
import { sites } from "./sites";
import { waiting } from "./waiting";
import { work } from "./work";

/** How each widget of the list reads and draws. The frame does not know what is in it. */
export const REGISTRY = {
  waiting, work, calendar, recent, report, favorites, drafts, shared, shared_sites: sharedSites, projects, assets, prompts, automations, applications, sites, knowledge, resources,
} as unknown as Record<string, Widget>;
