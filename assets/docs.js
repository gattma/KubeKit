(() => {
  const root = document.documentElement;
  const storageKey = "kubekit-theme";
  const systemTheme = matchMedia("(prefers-color-scheme: dark)");

  try {
    const preference = localStorage.getItem(storageKey);
    if (preference === "light" || preference === "dark") root.dataset.theme = preference;
  } catch {
    // The theme still follows the system if storage is unavailable.
  }

  document.addEventListener("DOMContentLoaded", () => {
    const themeToggle = document.querySelector("#theme-toggle");
    const contentsToggle = document.querySelector("#contents-toggle");
    const links = document.querySelectorAll("#contents a");
    const compactLayout = matchMedia("(max-width: 52rem)");
    const isDark = () => (root.dataset.theme ?? (systemTheme.matches ? "dark" : "light")) === "dark";

    function updateThemeButton() {
      themeToggle.setAttribute("aria-pressed", String(isDark()));
    }

    themeToggle.addEventListener("click", () => {
      root.dataset.theme = isDark() ? "light" : "dark";
      updateThemeButton();

      try {
        localStorage.setItem(storageKey, root.dataset.theme);
      } catch {
        // The selected theme still applies to the current page.
      }
    });
    systemTheme.addEventListener("change", updateThemeButton);
    updateThemeButton();
    themeToggle.hidden = false;

    function setContentsExpanded(expanded) {
      contentsToggle.setAttribute("aria-expanded", String(expanded));
    }

    function updateCurrentSection() {
      for (const link of links) {
        if (link.hash === location.hash) link.setAttribute("aria-current", "location");
        else link.removeAttribute("aria-current");
      }
    }

    contentsToggle.addEventListener("click", () => {
      setContentsExpanded(contentsToggle.getAttribute("aria-expanded") !== "true");
    });

    for (const link of links) {
      link.addEventListener("click", () => {
        if (compactLayout.matches) setContentsExpanded(false);
      });
    }

    window.addEventListener("hashchange", updateCurrentSection);
    updateCurrentSection();
    setContentsExpanded(false);
    contentsToggle.hidden = false;
  });
})();
