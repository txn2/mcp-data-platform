import type { PersonaText, TextName } from "@/api/admin/hooks/texts";

interface Words {
  title: string;
  intro: string;
  /** The name of the field. */
  label: string;
  placeholder: string;
  /** What assistants get, and where. */
  gets: string;
  tips: string[];
  example: string;
  other: { about: string; label: string; path: string };
  /** The changes of this text in the Change log. */
  log: string;
  /** More words than this are too many for most assistants. */
  longFrom: number;
}

export const WORDS: Record<TextName, Words> = {
  description: {
    title: "Description",
    intro: "Tells assistants what this platform is about. They read it at the start of a conversation and use it to decide which questions to answer from here.",
    label: "Description",
    placeholder: "What is here, for which questions, and what is not here.",
    gets: "The name of the platform and this text, in the answer of the first tool that they call. It also stands in the prompt “platform-overview”.",
    tips: ["What is here, and from when", "Which questions it can answer", "What it does not have"],
    example: "Orders and deliveries of all warehouses since 2021. Use it for questions about stock, late deliveries and suppliers. Prices are not here.",
    other: { about: "“Agent instructions” says how to work here: which data to use, and which rules to follow.", label: "Open Agent instructions", path: "/admin/agent-instructions" },
    log: "/admin/changelog?f.kind=description",
    longFrom: 150,
  },
  instructions: {
    title: "Agent instructions",
    intro: "Rules that assistants read at the start of a conversation, unless their persona has its own.",
    label: "Instructions",
    placeholder: "Which data to use, and which rules to follow.",
    gets: "First the platform’s own rules, then yours. Then the platform adds what belongs to the conversation, such as which tools work with which connection. Yours do not replace the platform’s rules, so do not write the opposite of one.",
    tips: ["Which data to use for what", "What your words mean", "What must never be done"],
    example: "Use the table orders for sales. The table orders_old ends in 2023. Weeks start on Monday.",
    other: { about: "“Description” says what this platform is about, and for which questions.", label: "Open Description", path: "/admin/description" },
    log: "/admin/changelog?f.kind=agent_instructions",
    longFrom: 2000,
  },
};

export const DOES: Record<PersonaText["does"], string> = {
  replaces: "has its own text in place of this one",
  before: "has a sentence before this one",
  after: "adds rules after this one",
};

/** What the platform adds for each conversation, after the text of an administrator. */
export const ADDED = [
  "For each kind of connection, the tools that work with it.",
  "That a call has to say what it is for, where that is required.",
  "What waits for the person: feedback, assets shared with them, failed automations.",
];

const KB = 1024;
export const bytesOf = (text: string): number => new TextEncoder().encode(text).length;
/** Rounded up, so that a text over the limit never reads like one at the limit. */
export const kilobytes = (bytes: number): string => `${Math.ceil(bytes / KB)} KB`;
