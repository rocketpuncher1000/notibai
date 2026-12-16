const demo = document.querySelector(".preview");
const screenImage = demo.querySelector(".screen");
const views = [...demo.querySelectorAll("[data-view]")];
const playback = demo.querySelector(".playback");
const reduced = matchMedia("(prefers-reduced-motion: reduce)");
let visible = false;

function syncPlayback() {
  const auto = demo.hasAttribute("data-auto");
  if (auto) demo.setAttribute("data-progress", "");
  demo.toggleAttribute("data-running", auto && visible && !document.hidden);
  playback.setAttribute("aria-label", auto ? "Pause demo" : "Play demo");
  playback.querySelector("path").setAttribute("d", auto
    ? "M3 2h4v12H3zM9 2h4v12H9z"
    : "M4 2 14 8 4 14Z");
}

function selectView(button) {
  const mode = button.dataset.view;
  demo.dataset.mode = mode;
  for (const view of views) view.setAttribute("aria-pressed", view === button);
  screenImage.setAttribute("aria-label", mode === "island"
    ? "Compact widget showing a review request"
    : "Three GitHub tasks in " + mode + " mode, with a review request first");
}

function stopDemo() {
  demo.removeAttribute("data-progress");
  demo.removeAttribute("data-auto");
  syncPlayback();
}

for (const view of views) {
  view.addEventListener("click", () => {
    stopDemo();
    selectView(view);
  });
}

// The active button's progress animation doubles as the slideshow clock.
demo.addEventListener("animationend", event => {
  if (event.animationName !== "progress" || !demo.hasAttribute("data-progress")) return;
  selectView(views[(views.indexOf(event.target) + 1) % views.length]);
});
playback.addEventListener("click", () => {
  demo.toggleAttribute("data-auto");
  syncPlayback();
});
new IntersectionObserver(([entry]) => {
  visible = entry.isIntersecting;
  syncPlayback();
}).observe(demo);
document.addEventListener("visibilitychange", syncPlayback);
reduced.addEventListener("change", stopDemo);
demo.querySelector(".modes").hidden = false;
demo.toggleAttribute("data-auto", !reduced.matches);
syncPlayback();
