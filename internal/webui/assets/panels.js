"use strict";
(() => {
  // Store only fixed panel identifiers and their open state, never receiver data.
  for (const panel of document.querySelectorAll("details.panel")) {
    const key = "skimmaster.panels." + document.body.className + "." + panel.id;
    try {
      const saved = localStorage.getItem(key);
      if (saved !== null) panel.open = saved === "open";
    } catch { /* Storage may be disabled. Native disclosure still works. */ }
    panel.addEventListener("toggle", () => {
      try {
        localStorage.setItem(key, panel.open ? "open" : "closed");
      } catch { /* Keep this page usable even without storage. */ }
    });
  }
})();
