import { flushSync } from "react-dom";

// Leaving a field can show or clear its error, which moves everything below it.
// When a press on a button is what took the cursor away, the button would move
// from under the pointer before it was let go, and the press would do nothing.
// So what leaving a field changes waits until the press ends, which is still
// before the click it makes: a Save pressed that way sees the tidied value.
let pressed = false;

if (typeof window !== "undefined") {
  window.addEventListener("mousedown", () => { pressed = true; }, true);
  for (const end of ["mouseup", "dragend", "blur"]) {
    window.addEventListener(end, (e) => { if (end !== "blur" || e.target === window) pressed = false; }, true);
  }
}

/** Runs now, or when the press that is going on ends. */
export function afterPress(run: () => void): void {
  if (!pressed) {
    run();
    return;
  }
  const ends = ["mouseup", "dragend"];
  const done = () => {
    ends.forEach((end) => window.removeEventListener(end, done, true));
    flushSync(run);
  };
  ends.forEach((end) => window.addEventListener(end, done, true));
}
