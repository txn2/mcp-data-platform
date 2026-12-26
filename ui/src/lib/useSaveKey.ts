import * as React from "react";

/** Ctrl and S, or Command and S, saves. */
export function useSaveKey(onSave: () => void) {
  const save = React.useRef(onSave);
  React.useEffect(() => { save.current = onSave; });
  React.useEffect(() => {
    const press = (e: KeyboardEvent) => {
      if (!(e.metaKey || e.ctrlKey) || e.key !== "s") return;
      e.preventDefault();
      save.current();
    };
    window.addEventListener("keydown", press);
    return () => window.removeEventListener("keydown", press);
  }, []);
}
