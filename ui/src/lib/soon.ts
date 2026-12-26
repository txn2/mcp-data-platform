/** Keeps the place of what is shown once the answer is there, so that nothing beside it moves then. */
export const soon = (answer: unknown): string | undefined => (answer === undefined ? "invisible" : undefined);
