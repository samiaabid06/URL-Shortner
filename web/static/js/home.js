import { $, $$, api, busy, copy, fieldError, openQR, showQR, toast } from "./app.js";

// Build the folding strips: six nested panels, each showing its slice of the text.
for (const strip of $$("[data-strip]")) {
  let parent = strip;
  for (let i = 0; i < 6; i++) {
    const panel = document.createElement("div");
    panel.className = `panel ${i % 2 ? "even" : "odd"}`;
    const face = document.createElement("div");
    face.className = "face";
    const text = document.createElement("span");
    text.textContent = strip.dataset.strip;
    text.style.setProperty("--i", i);
    face.append(text);
    panel.append(face);
    parent.append(panel);
    parent = panel;
  }
}

// Shortener
const form = $("#shorten-form"), input = $("#long-url"), error = $("#shorten-error");
const result = $("#result"), useLast = $("#use-last");
let last = "";

form.addEventListener("submit", (e) => {
  e.preventDefault();
  busy($("button", form), async () => {
    fieldError(input, error);
    try {
      const { status, data } = await api("POST", "/api/shorten", { url: input.value });
      last = data.short_url;
      const link = $(".result-short", result);
      link.href = last;
      link.textContent = last.replace(/^https?:\/\//, "");
      $(".result-from", result).textContent = data.original_url;
      $(".result-from", result).title = data.original_url;
      $(".result-note", result).hidden = status !== 200;
      result.classList.remove("fresh");
      void result.offsetWidth; // restart the animation
      result.classList.add("open", "fresh");
      useLast.hidden = false;
      toast("Your short link is ready");
    } catch (err) {
      result.classList.remove("open");
      fieldError(input, error, err.message);
    }
  });
});
input.addEventListener("input", () => fieldError(input, error));
$("[data-copy]", result).addEventListener("click", () => copy(last));
$("[data-show-qr]", result).addEventListener("click", () => openQR(last));

// "Get Started" and "URL Shortener" land with the cursor in the box.
for (const a of $$('a[href="/#shorten"]')) a.addEventListener("click", () => input.focus({ preventScroll: true }));

// QR generator
const qrForm = $("#qr-form"), qrInput = $("#qr-url"), qrView = $("#qr-card [data-qr]");
qrForm.addEventListener("submit", (e) => {
  e.preventDefault();
  busy($("[type=submit]", qrForm), () => showQR(qrView, qrInput.value));
});
useLast.addEventListener("click", () => {
  qrInput.value = last;
  qrForm.requestSubmit();
});

// Walkthrough: plays through once it is on screen, until someone takes over.
const demo = $("#demo"), how = $("#how"), steps = $$(".step");
const calm = matchMedia("(prefers-reduced-motion: reduce)").matches;
let timer;

function show(n) {
  demo.dataset.step = n;
  demo.setAttribute("aria-labelledby", `step-${n}`);
  steps.forEach((s, i) => {
    s.setAttribute("aria-selected", i + 1 === n);
    s.tabIndex = i + 1 === n ? 0 : -1;
  });
}
function play(n) {
  show(n);
  how.classList.add("playing");
  timer = setTimeout(() => (n < 3 ? play(n + 1) : how.classList.remove("playing")), 6000);
}
function takeOver(n) {
  clearTimeout(timer);
  watcher.disconnect();
  how.classList.remove("playing");
  show(n);
}
const watcher = new IntersectionObserver(([entry]) => {
  if (!entry.isIntersecting) return;
  watcher.disconnect();
  if (!calm) play(1);
}, { threshold: 0.5 });
watcher.observe(demo);

steps.forEach((step, i) => {
  step.addEventListener("click", () => takeOver(i + 1));
  step.addEventListener("keydown", (e) => {
    const move = { ArrowDown: 1, ArrowRight: 1, ArrowUp: -1, ArrowLeft: -1 }[e.key];
    if (!move) return;
    e.preventDefault();
    const next = (i + move + 3) % 3;
    takeOver(next + 1);
    steps[next].focus();
  });
});

// FAQ
for (const button of $$(".faq-item button")) {
  button.addEventListener("click", () => {
    button.setAttribute("aria-expanded", button.getAttribute("aria-expanded") !== "true");
  });
}
