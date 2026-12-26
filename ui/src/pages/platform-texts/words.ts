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
    intro: "Describes the platform to assistants. They read it at the start of a conversation to decide which questions the platform can answer.",
    label: "Description",
    placeholder: "Describe the available data, the questions it can answer, and what is not included.",
    gets: "The name of the platform and this text, with the response to the first tool call. The text is also part of the prompt “platform-overview”.",
    tips: ["Available data and the period it covers", "Questions it can answer", "Data that is not included"],
    example: "Orders and deliveries of all warehouses since 2021. Use it for questions about stock, late deliveries and suppliers. Prices are not included.",
    other: { about: "“Agent instructions” contains the rules for working with this platform.", label: "Open Agent instructions", path: "/admin/agent-instructions" },
    log: "/admin/changelog?f.kind=description",
    longFrom: 150,
  },
  instructions: {
    title: "Agent instructions",
    intro: "Rules that assistants read at the start of a conversation. A persona can replace them with its own instructions.",
    label: "Instructions",
    placeholder: "Describe which data to use and which rules to follow.",
    gets: "The rules of the platform, then your instructions, then information about the conversation, such as the tools for each connection. Your instructions are added to the rules of the platform and must not contradict them.",
    tips: ["Which data to use for which purpose", "Terms of your organization", "Actions that are not allowed"],
    example: "Use the table orders for sales. The table orders_old ends in 2023. Weeks start on Monday.",
    other: { about: "“Description” contains the purpose of this platform and the questions it can answer.", label: "Open Description", path: "/admin/description" },
    log: "/admin/changelog?f.kind=agent_instructions",
    longFrom: 2000,
  },
};

export const DOES: Record<PersonaText["does"], string> = {
  replaces: "uses its own instructions",
  before: "adds a sentence before these instructions",
  after: "adds rules after these instructions",
};

/** What the platform adds for each conversation, after the text of an administrator. */
export const ADDED = [
  "The tools for each type of connection.",
  "Whether each call needs a purpose.",
  "Open items of the person: feedback, shared assets and failed automations.",
];

const KB = 1024;
export const bytesOf = (text: string): number => new TextEncoder().encode(text).length;
/** Rounded up, so that a text over the limit never reads like one at the limit. */
export const kilobytes = (bytes: number): string => `${Math.ceil(bytes / KB)} KB`;
