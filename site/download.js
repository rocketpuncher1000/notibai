// Points the download buttons at the build for this PC. Only Chrome, Edge and Brave can say what
// processor a visitor has; in other browsers the page stays as written, offering 64-bit (x64).
// The answer is used here in the page and is not sent anywhere.
(async () => {
  const data = navigator.userAgentData;
  if (!data?.getHighEntropyValues) return;

  const note = document.getElementById("detected");
  const say = text => {
    note.textContent = text;
    note.hidden = false;
  };
  if (data.platform !== "Windows") {
    say("This device does not seem to run Windows. NotiBai is for Windows 10 and 11 only.");
    return;
  }

  const { architecture, bitness } = await data.getHighEntropyValues(["architecture", "bitness"]);
  const build = architecture === "arm" && bitness === "64" ? "arm64"
    : architecture === "x86" && bitness === "64" ? "x64"
    : architecture === "x86" && bitness === "32" ? "x86"
    : null;
  if (!build) return;

  const card = document.querySelector(`[data-build="${build}"]`);
  const name = card.dataset.name;
  card.classList.add("match");
  card.querySelector(".tag").hidden = false;
  for (const button of document.querySelectorAll("[data-download]")) button.href = card.querySelector("a").href;
  for (const label of document.querySelectorAll("[data-download-name]")) label.textContent = `${name}, picked for this PC`;
  say(`Your browser reports a ${name} PC, so the download buttons on this page give you that build.`);
})().catch(() => {}); // a browser that refuses to answer keeps the default
