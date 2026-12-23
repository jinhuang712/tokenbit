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
