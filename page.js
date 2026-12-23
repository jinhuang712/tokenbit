const SHOWN_FOR = 1600; // milliseconds

// The copy button beside a command. Without this script the command can still be selected.
for (const button of document.querySelectorAll("[data-copy]")) {
  const name = button.textContent;
  button.hidden = !navigator.clipboard;
  button.addEventListener("click", async () => {
    await navigator.clipboard.writeText(button.previousElementSibling.textContent);
    button.textContent = button.dataset.copy;
    setTimeout(() => { button.textContent = name; }, SHOWN_FOR);
  });
}

// The quota runs down once, when it comes into view. Without this script it shows its end.
const DRAINS_FOR = 2000; // milliseconds, as in style.css
const FULL = 100; // percent
const quota = document.querySelector(".quota");
const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
if (quota && !still && "IntersectionObserver" in window) {
  const figure = quota.querySelector("[data-share]");
  const share = Number(figure.dataset.share);
  quota.classList.add("full");
  figure.textContent = String(FULL);
  new IntersectionObserver((entries, watcher) => {
    if (!entries.some((entry) => entry.isIntersecting)) return;
    watcher.disconnect();
    quota.classList.remove("full");
    const began = performance.now();
    const count = (now) => {
      const gone = Math.min(1, (now - began) / DRAINS_FOR);
      figure.textContent = String(Math.round(FULL - (FULL - share) * gone));
      if (gone < 1) requestAnimationFrame(count);
    };
    requestAnimationFrame(count);
  }, { threshold: 0.8 }).observe(quota);
}
