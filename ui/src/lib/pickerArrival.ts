// A picker opens its list when a person comes to it with Tab. When the page puts
// the cursor there, on opening a window or to show what is wrong, the list
// would cover what the person is meant to see.
let last: "tab" | "other" = "other";

if (typeof window !== "undefined") {
  window.addEventListener("keydown", (e) => { last = e.key === "Tab" ? "tab" : "other"; }, true);
  for (const press of ["pointerdown", "mousedown"]) window.addEventListener(press, () => { last = "other"; }, true);
}

export const wasPutThere = () => last !== "tab";
