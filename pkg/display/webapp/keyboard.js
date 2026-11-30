(() => {
  const typed = new Set(["", "text", "search", "email", "url", "tel", "password", "number"]);
  const deep = () => {
    let el = document.activeElement;
    while (el?.shadowRoot?.activeElement) el = el.shadowRoot.activeElement;
    return el;
  };
  const editable = (el) => {
    if (!el || el.disabled || el.readOnly) return false;
    if (el.isContentEditable || el.tagName === "TEXTAREA") return true;
    return el.tagName === "INPUT" && typed.has((el.getAttribute("type") || "").toLowerCase());
  };
  let touched = -Infinity;
  let open = false;
  const report = () => {
    const now = editable(deep()) && (open || performance.now() - touched < 1000);
    if (now === open) return;
    open = now;
    window.countertopKeyboard(now ? "1" : "0");
  };
  document.addEventListener("pointerdown", () => (touched = performance.now()), true);
  document.addEventListener("focusin", report, true);
  document.addEventListener("focusout", () => setTimeout(report, 50), true);
  window.addEventListener("resize", () => {
    if (open) deep()?.scrollIntoView({ block: "nearest" });
  });
  window.countertopHide = () => deep()?.blur();
})();
