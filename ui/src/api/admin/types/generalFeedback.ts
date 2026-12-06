// Who hears about a General feedback post (#2603): what an administrator sets.

import type { AlertRecipients } from "../hooks/settings";

export interface GeneralFeedbackSettings {
  /** Who is told of a new post (#2909); replies are not sent to channels. */
  recipients: AlertRecipients;
  acknowledge_author: boolean;
}

// A persona the list can name, with how many people it reaches now.
export interface GeneralFeedbackPersona {
  name: string;
  display_name: string;
  people: number;
}

// The list as the admin API answers it: the settings, who they reach now and
// what is wrong with them.
export interface GeneralFeedbackView extends GeneralFeedbackSettings {
  people: string[];
  persona_options: GeneralFeedbackPersona[];
  warnings: string[];
  updated_by?: string;
  updated_at?: string;
}
