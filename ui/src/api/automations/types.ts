// What the server says about automations in its lists (internal/httpserver/scripthttp).

/** What can start an automation by itself. */
export type HandlerType = "schedule" | "form" | "endpoint" | "webhook" | "data" | "project" | "policy" | "transform" | "watch" | "integration";

export interface ProjectRef {
  id: string;
  name: string;
}

/** Why a run failed: in words, what the code said, and what helps. */
export interface Failure {
  cause?: string;
  /** What the code or the service said. Missing where only an administrator may read it. */
  message?: string;
  withheld?: boolean;
  line?: number;
  reason?: string;
  advice?: string;
}

export interface NamedAutomation {
  id: string;
  name: string;
  display_name: string;
  owner?: string;
}

export type AutomationState = "working" | "failed" | "cannot_run" | "running" | "waiting" | "not_responding" | "paused" | "off" | "outdated" | "library";

export interface LastRun {
  id: string;
  status: string;
  created_at: string;
  started_at?: string;
  finished_at?: string;
  failure?: Failure;
  looked_at?: string;
  looked_by?: string;
  note?: string;
}

export interface ScheduleOf {
  id: string;
  cron_spec: string;
  timezone: string;
  enabled: boolean;
  next_run_at?: string;
  ends_on?: string;
}

export interface ListedAutomation extends NamedAutomation {
  description: string;
  owner: string;
  category: string;
  tags: string[];
  form: boolean;
  library: boolean;
  version: number;
  created_at: string;
  updated_at: string;
  state: AutomationState;
  /** It cannot run, or its last run failed and nobody looked at it. */
  attention: boolean;
  can_change: boolean;
  /** Why it cannot run, a sentence. */
  cannot_run?: string;
  superseded_by?: string;
  projects: ProjectRef[];
  starts: { type: HandlerType; count: number; on: number }[];
  schedules: ScheduleOf[];
  next_run_at?: string;
  last_run?: LastRun;
  failed_run_id?: string;
  /** Libraries it uses that have a newer version. */
  behind: { library: string; version: number; newest: number }[];
}

export type ScheduleState = "on" | "running" | "overdue" | "paused" | "ended" | "off" | "cannot_run" | "unreadable";

export interface Schedule extends ScheduleOf {
  automation: NamedAutomation & { owner: string; category: string; tags: string[]; projects: ProjectRef[] };
  how_often: string;
  /** The runs on one day, for one that runs every few minutes or hours. */
  runs_per_day?: number;
  state: ScheduleState;
  /** Why it cannot be read, or cannot start its automation. */
  reason?: string;
  running_since?: string;
  has_run: boolean;
  can_change: boolean;
  /** A planned time passed while it was off, so it runs at once when it is on again. */
  runs_on_resume?: boolean;
  changed_by?: string;
  changed_at?: string;
}

export type RunResult = "done" | "failed" | "refused" | "not_responding" | "running" | "queued" | "waiting" | "skipped" | "skipped_backlog" | "stopped" | "approved" | "declined" | "withdrawn" | "expired";

export type StartedBy = "schedule" | "event" | "data" | "project" | "watch" | "integration" | "portal" | "tool" | "approval";

export interface ListedRun {
  id: string;
  automation: NamedAutomation;
  result: RunResult;
  started_by: StartedBy;
  version: number;
  created_at: string;
  started_at?: string;
  finished_at?: string;
  duration_ms?: number;
  files?: number;
  failure?: Failure;
  note?: string;
  looked_at?: string;
  looked_by?: string;
  works_again?: boolean;
  attention: boolean;
  can_open: boolean;
  can_change: boolean;
  /** How many planned starts one row of skipped runs stands for. */
  fires?: number;
  progress?: { done?: number; total?: number; message?: string };
  request_id?: string;
  stopping?: boolean;
  schedule_id?: string;
  /** Of the application it works for, where it has more than one. */
  environment?: string;
}
