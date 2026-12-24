import { create } from "zustand";

// The message at the bottom of the screen: something just happened, and needs
// no answer (#3280). One at a time, since two would cover the page.

export interface ToastMessage {
  text: string;
  /** Takes back what was just done. */
  undo?: () => void;
  /** Goes to what it is about. */
  open?: { label?: string; run: () => void };
}

interface Shown extends ToastMessage {
  id: number;
}

interface ToastState {
  shown: Shown | null;
  /** Where an open sheet makes room for it, the one on top last: the rest of the page is out of use then. */
  places: HTMLElement[];
}

const PLAIN_MS = 6_000;
const PRESSED_MS = 10_000;

export const useToastState = create<ToastState>(() => ({ shown: null, places: [] }));

let timer: ReturnType<typeof setTimeout> | undefined;
let last = 0;

const run = () => {
  clearTimeout(timer);
  const now = useToastState.getState().shown;
  if (now) timer = setTimeout(hushToast, now.undo || now.open ? PRESSED_MS : PLAIN_MS);
};

/** Shows a message. It goes by itself, later when there is something to press. */
export function toast(message: ToastMessage): void {
  useToastState.setState({ shown: { ...message, id: ++last } });
  run();
}

export function hushToast(): void {
  clearTimeout(timer);
  useToastState.setState({ shown: null });
}

/** It stays while somebody points at it or is on it with the keyboard. */
export const holdToast = (): void => clearTimeout(timer);
export const releaseToast = run;

/** Gives an open sheet's message a place. Returns what takes it away again. */
export function placeForToast(el: HTMLElement): () => void {
  useToastState.setState((s) => ({ places: [...s.places, el] }));
  return () => useToastState.setState((s) => ({ places: s.places.filter((p) => p !== el) }));
}
