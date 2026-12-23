// Shared by every page: API calls, header, toasts, copying and QR previews.

export const $ = (selector, root = document) => root.querySelector(selector);
export const $$ = (selector, root = document) => [...root.querySelectorAll(selector)];

/** Calls the API. Resolves to {status, data} or throws an Error to show the user. */
export async function api(method, path, body) {
  const res = await request(method, path, body);
  return { status: res.status, data: res.status === 204 ? null : await res.json() };
}

async function request(method, path, body) {
  let res;
  try {
    res = await fetch(path, {
      method,
      headers: body ? { "Content-Type": "application/json" } : {},
      body: body && JSON.stringify(body),
    });
  } catch {
    throw new Error("Can't reach the server. Check your connection and try again.");
  }
  if (!res.ok) {
    const { error } = await res.json().catch(() => ({}));
    throw Object.assign(new Error(error || "Something went wrong. Please try again."), { status: res.status });
  }
  return res;
}

export function toast(message, bad = false) {
  let box = $(".toasts");
  if (!box) {
    box = document.createElement("div");
    box.className = "toasts";
    box.setAttribute("role", "status");
    box.popover = "manual"; // sits in the top layer, above open dialogs
    document.body.append(box);
  }
  const item = document.createElement("div");
  item.className = bad ? "toast bad" : "toast";
  item.textContent = message;
  if (box.matches(":popover-open")) box.hidePopover();
  box.showPopover();
  box.replaceChildren(item);
  clearTimeout(toast.timer);
  toast.timer = setTimeout(() => {
    item.remove();
    box.hidePopover();
  }, 3200);
}

export async function copy(text) {
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    // The clipboard API needs https or localhost.
    const area = document.createElement("textarea");
    area.value = text;
    ($("dialog[open]") || document.body).append(area);
    area.select();
    const ok = document.execCommand("copy");
    area.remove();
    if (!ok) return toast("Copying was blocked. Select the link and copy it by hand.", true);
  }
  toast("Link copied");
}

/** Marks a button busy while work runs, and ignores repeat clicks. */
export async function busy(button, work) {
  if (button.getAttribute("aria-busy") === "true") return;
  button.setAttribute("aria-busy", "true");
  try {
    return await work();
  } finally {
    button.removeAttribute("aria-busy");
  }
}

/** Shows message under input, or clears it when message is empty. */
export function fieldError(input, box, message = "") {
  box.textContent = message;
  if (message) {
    input.setAttribute("aria-invalid", "true");
    input.focus();
  } else {
    input.removeAttribute("aria-invalid");
  }
}

/** Fetches a QR code for url and shows it in a [data-qr] element. */
export async function showQR(view, url) {
  const img = $("img", view), spinner = $(".spinner", view), error = $(".error", view);
  const ticket = (view.ticket = Symbol()); // a newer request wins
  $(".qr-blank", view)?.remove();
  for (const el of [img, $(".qr-url", view), $(".qr-actions", view)]) el.hidden = true;
  $(".qr-frame", view).hidden = false;
  view.classList.remove("fresh");
  error.textContent = "";
  spinner.hidden = false;
  try {
    const res = await request("POST", "/api/qr", { url });
    const blob = await res.blob();
    if (view.ticket !== ticket) return;
    const content = res.headers.get("X-QR-Content");
    if (img.src) URL.revokeObjectURL(img.src);
    img.src = URL.createObjectURL(blob);
    img.alt = `QR code for ${content}`;
    $(".qr-url", view).textContent = content;
    const link = $("[data-download]", view);
    link.href = img.src;
    link.download = `qr-${content.replace(/^https?:\/\//, "").replace(/[^a-z0-9]+/gi, "-").replace(/^-|-$/g, "").slice(0, 40)}.png`;
    $("[data-copy]", view).onclick = () => copy(content);
    for (const el of [img, $(".qr-url", view), $(".qr-actions", view)]) el.hidden = false;
    view.classList.add("fresh");
  } catch (err) {
    if (view.ticket !== ticket) return;
    $(".qr-frame", view).hidden = true;
    error.textContent = err.message;
  } finally {
    if (view.ticket === ticket) spinner.hidden = true;
  }
}

export function openQR(url) {
  const dialog = $("#qr-dialog");
  dialog.showModal();
  showQR($("[data-qr]", dialog), url);
}

// Dialogs close from their buttons or a click on the backdrop.
for (const dialog of $$("dialog")) {
  dialog.addEventListener("click", (e) => {
    const box = dialog.getBoundingClientRect();
    const outside = e.clientX < box.left || e.clientX > box.right || e.clientY < box.top || e.clientY > box.bottom;
    if (e.target.closest("[data-close]") || (e.target === dialog && outside)) dialog.close();
  });
}

// Header
const header = $(".header"), menu = $("#menu"), toggle = $(".menu-toggle");
addEventListener("scroll", () => header.classList.toggle("stuck", scrollY > 8), { passive: true });
function setMenu(open) {
  menu.classList.toggle("open", open);
  toggle.setAttribute("aria-expanded", open);
}
toggle.addEventListener("click", () => setMenu(!menu.classList.contains("open")));
menu.addEventListener("click", (e) => e.target.closest("a") && setMenu(false));
addEventListener("keydown", (e) => {
  if (e.key === "Escape" && menu.classList.contains("open")) {
    setMenu(false);
    toggle.focus();
  }
});

for (const button of $$("[data-logout]")) {
  button.addEventListener("click", () => busy(button, async () => {
    try {
      await api("POST", "/api/auth/logout");
      location.href = "/";
    } catch (err) {
      toast(err.message, true);
    }
  }));
}

/** Resolves to {signed_in, email} and shows the matching header buttons. */
export const me = api("GET", "/api/me").then(({ data }) => {
  for (const el of $$("[data-in]")) el.hidden = !data.signed_in;
  for (const el of $$("[data-out]")) el.hidden = data.signed_in;
  for (const el of $$(".account-email")) el.textContent = data.email;
  return data;
}).catch(() => ({ signed_in: false, email: "" }));
