import type { ComponentType } from "react";
import type { UseQueryResult } from "@tanstack/react-query";

import list from "../../../../../internal/homelayout/widgets.json";

/** A widget of Home as the one list names it (internal/homelayout/widgets.json), which the server checks a save by. */
export type SettingValue = string | number | boolean | string[];
export type Settings = Record<string, SettingValue>;

export interface Choice {
  value: string | number;
  label: string;
  /** What the title says for it, where the label is too long. */
  short?: string;
  /** Offered to a person from outside too, where the setting is a list of kinds. */
  external?: boolean;
}

export interface Setting {
  key: string;
  /** pick: one of the choices. kinds: any of them, at least one. count: the number of items. project: a project's id. report: a saved report's id. */
  type: "pick" | "kinds" | "count" | "on" | "project" | "report";
  label: string;
  choices?: Choice[];
  default: SettingValue;
}

export type Width = 2 | 3 | 4 | 6;

export interface WidgetSpec {
  kind: string;
  name: string;
  /** A lucide name, drawn by widgetIcon. */
  icon: string;
  width: Width;
  group: string;
  /** The portal area it needs: "", "projects", "assets", "prompts", "automations", "sites", "knowledge" or "resources". */
  area: string;
  external: boolean;
  about: string;
  settings: Setting[];
}

/** One widget of a person's Home. Only settings that differ from the default are held. */
export interface Placed {
  kind: string;
  column: number;
  width: Width;
  settings?: Settings;
}

export const WIDGETS = list.widgets as WidgetSpec[];
export const DEFAULTS = list.defaults as { member: Placed[]; external: Placed[] };

export type Go = (path: string) => void;
export type Read<T> = Pick<UseQueryResult<T>, "data" | "isError" | "refetch">;

/**
 * What a widget brings: how it reads and how it draws. The frame draws the
 * title, the count, the link, the settings, and the states: loading, not
 * loaded, empty. `settings` always holds every setting, defaults included.
 */
export interface Widget<T = unknown> {
  /** Reads what the settings ask for, and no more than `settings.n` items; nothing while `on` is false. */
  useRead: (settings: Settings, on: boolean) => Read<T>;
  /** How many items the answer lists: at 0 the frame says `none`. */
  count: (data: T) => number;
  /** What stands beside the name in the title: which one it shows. */
  named?: (data: T) => string | undefined;
  /** The number beside the title, where there is one. */
  total?: (data: T) => number | undefined;
  /** The link to its section, at the right of the title. */
  link?: { label: string; to: string | ((settings: Settings) => string) };
  /** One sentence for an empty widget: what belongs in it. */
  none: string | ((settings: Settings) => string);
  /** What is so although it did not load. */
  still?: string;
  /** Draws the items: a list of `Row`, or whatever the widget is. */
  Show: ComponentType<{ data: T; settings: Settings; onNavigate: Go }>;
  /** Whether a setting, or one choice of it, is offered now. All are when this is left out. */
  offers?: (setting: string, choice: string | number | undefined, settings: Settings, data: T | undefined) => boolean;
  /** It draws itself also with nothing in it (the calendar), so the frame never says `none`. */
  always?: boolean;
}
