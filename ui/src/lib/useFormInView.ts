import { type RefObject, useEffect, useLayoutEffect, useRef } from "react";

// FIELD is what can take focus as a form's first field.
const FIELD =
  'input:not([type="hidden"]):not([disabled]), select:not([disabled]), textarea:not([disabled]), [role="combobox"]:not([aria-disabled="true"])';

// useFormInView brings a form that opens in place into view (#3110). When
// open turns true it remembers the element that had focus (the Add button
// that opened the form), scrolls the form into view and focuses its first
// field. When open turns false it returns focus to that element, if it is
// still on the page, else to returnTo: the Add button a card hides while its
// form is open and renders again when it closes. A form shown in a modal is
// already in view: scroll false leaves the page where it is. Attach the
// returned ref to the form's outer element.
export function useFormInView<T extends HTMLElement = HTMLDivElement>(
  open: boolean,
  {
    returnTo,
    scroll = true,
  }: { returnTo?: RefObject<HTMLElement | null>; scroll?: boolean } = {},
) {
  const formRef = useRef<T>(null);
  const opener = useRef<HTMLElement | null>(null);
  // wasOpen keeps a page that loads with the form closed from moving focus.
  const wasOpen = useRef(false);

  // The opener is read before the form renders and takes the focus.
  useLayoutEffect(() => {
    if (open && opener.current === null) {
      const active = document.activeElement;
      const inForm = formRef.current?.contains(active) ?? false;
      opener.current =
        active instanceof HTMLElement && active !== document.body && !inForm
          ? active
          : null;
    }
  }, [open]);

  useEffect(() => {
    if (open) {
      wasOpen.current = true;
      showForm(formRef.current, scroll);
      return;
    }
    if (!wasOpen.current) return;
    wasOpen.current = false;
    const back = opener.current;
    opener.current = null;
    focusFirst(back, returnTo?.current);
  }, [open, returnTo, scroll]);

  return formRef;
}

// showForm scrolls form into view, unless it is in a modal, and focuses its
// first field.
function showForm(form: HTMLElement | null, scroll: boolean) {
  if (!form) return;
  if (scroll) form.scrollIntoView?.({ behavior: "smooth", block: "start" });
  form.querySelector<HTMLElement>(FIELD)?.focus({ preventScroll: true });
}

// focusFirst focuses the opener when it is still on the page, else fallback.
function focusFirst(opener: HTMLElement | null, fallback: HTMLElement | null | undefined) {
  if (opener?.isConnected) opener.focus();
  else fallback?.focus();
}
