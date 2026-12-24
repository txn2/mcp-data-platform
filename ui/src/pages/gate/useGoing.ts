import { useEffect, useState } from "react";

/** Whether this page is being left for another one, for the button that leaves it. */
export function useGoing(onGo: () => void) {
  const [going, setGoing] = useState(false);
  // Back from there may show this very page again, as it was left.
  useEffect(() => {
    const back = () => setGoing(false);
    window.addEventListener("pageshow", back);
    return () => window.removeEventListener("pageshow", back);
  }, []);
  const go = () => {
    setGoing(true);
    onGo();
  };
  return { going, go };
}
