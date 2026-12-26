// What the server says about prompts (#3426 to #3429, #3451).

export type PromptStatus = "draft" | "approved" | "deprecated" | "superseded";
export type PromptScope = "personal" | "persona" | "global";

/** A value the text asks for, written {{name}} in it. */
export interface PromptValue {
  name: string;
  description: string;
  required: boolean;
}

/** Somebody asks to give the prompt to others, or a new text of it waits. */
export interface PromptRequest {
  kind: "everyone" | "personas" | "text";
  personas?: string[];
  message?: string;
  asked_by: string;
  asked_at: string;
  version?: number;
  /** The library has a prompt with this name, so it cannot be approved. */
  name_taken?: boolean;
}

export interface PromptRow {
  id: string;
  /** The name for assistants. */
  name: string;
  display_name: string;
  description: string;
  scope: PromptScope;
  personas: string[];
  /** What people call each persona that the row names. */
  persona_titles?: Record<string, string>;
  owner: string;
  owner_left?: boolean;
  status: PromptStatus;
  enabled: boolean;
  /** It came with the setup of the portal. */
  system: boolean;
  mine: boolean;
  library: boolean;
  may_change: boolean;
  category: string;
  tags: string[];
  arguments: PromptValue[];
  collection_id?: string;
  collection?: string;
  request?: PromptRequest;
  runs?: number;
  last_run_at?: string;
  shared_by?: string;
  shared_at?: string;
  shared_with?: string[];
  shared_with_personas?: string[];
  projects: { id: string; name: string }[];
  attributes: { filter: string; label: string; values: string[] }[];
  created_at: string;
  updated_at: string;
  base_version: string;
}

export interface PromptDetail extends PromptRow {
  content: string;
  version: number;
  /** A new text that waits. Its words are for administrators only. */
  waiting?: { version: number; author: string; created_at: string; note?: string; content?: string; arguments?: PromptValue[] };
  refusal?: { by: string; at: string; reason: string };
  replacement?: { id: string; name: string; display_name: string };
  automations: { id?: string; name?: string; missing?: boolean; schedules: { cron: string; timezone: string; /** When it runs, in words. Empty when the server cannot read it. */ text?: string }[] }[];
  /** Automations in the text that the reader cannot open. */
  hidden_automations?: number;
  /** Attached files that not everyone who gets the prompt could open. */
  blocked_files?: string[];
  can: { edit: boolean; share: boolean; offer: boolean; take_back: boolean; decide: boolean; history: boolean };
}

export interface SavedPrompt extends PromptDetail {
  /** The version that waits for approval after this save, and what is new in it. */
  pending_version?: number;
  waits?: ("text" | "values")[];
  approved?: boolean;
}

export interface PromptVersion {
  version: number;
  state: "in_use" | "earlier" | "waiting" | "refused" | "not_used";
  author: string;
  created_at: string;
  note?: string;
  approved_by?: string;
  approved_at?: string;
  refused_by?: string;
  refused_at?: string;
  refusal?: string;
  /** false: the text can be read after approval. */
  readable: boolean;
}

export interface PromptVersionText extends PromptVersion {
  content: string;
  arguments: PromptValue[];
}

export interface PromptGroup {
  id: string;
  name: string;
  description: string;
  created_by: string;
  /** Only prompts the reader sees. */
  prompt_count: number;
  base_version: string;
}

/** What can be set on a prompt. Only what is sent is changed. */
export interface PromptFields {
  name?: string;
  display_name?: string;
  description?: string;
  content?: string;
  arguments?: PromptValue[];
  category?: string;
  tags?: string[];
  collection_id?: string;
  /** For a new prompt only. */
  files?: string[];
  /** "What did you change?" */
  note?: string;
  scope?: PromptScope;
  personas?: string[];
  owner?: string;
  keep_access?: boolean;
  enabled?: boolean;
  approve_text?: boolean;
}

/** The part of the list that is shown. */
export type PromptShow = "mine" | "library" | "all" | "requests" | "owner-left";
