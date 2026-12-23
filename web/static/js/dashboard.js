import { $, api, busy, copy, fieldError, openQR, toast } from "./app.js";

const PAGE = 25;
const list = $("#links"), more = $("#more"), search = $("#search");
const states = { loading: $("#loading"), empty: $("#empty"), none: $("#none"), failed: $("#failed") };
const dates = new Intl.DateTimeFormat(undefined, { dateStyle: "medium" });
let total = 0, latest;

function show(state) {
  for (const [name, el] of Object.entries(states)) el.hidden = name !== state;
  list.setAttribute("aria-busy", state === "loading");
}

function setTotal(n) {
  total = n;
  const searching = search.value.trim() !== "";
  $("#count").textContent = searching ? `${n} found` : n === 1 ? "1 link" : `${n} links`;
  more.hidden = list.children.length >= n;
  show(n > 0 ? "" : searching ? "none" : "empty");
}

function row(link) {
  const li = $("#link-row").content.cloneNode(true).firstElementChild;
  li.dataset.id = link.id;
  const label = link.short_url.replace(/^https?:\/\//, "");
  const short = $(".link-short", li);
  short.href = link.short_url;
  short.textContent = label;
  $(".link-to", li).textContent = link.original_url;
  $(".link-to", li).title = link.original_url;
  const clicks = document.createElement("b");
  clicks.textContent = link.clicks.toLocaleString();
  $(".link-clicks", li).append(clicks, link.clicks === 1 ? " click" : " clicks");
  const time = $("time", li);
  time.dateTime = link.creation_date;
  time.textContent = dates.format(new Date(link.creation_date));
  for (const [name, text] of [["copy", "Copy"], ["qr", "QR code for"], ["remove", "Delete"]]) {
    $(`.${name}`, li).setAttribute("aria-label", `${text} ${label}`);
  }
  $(".copy", li).onclick = () => copy(link.short_url);
  $(".qr", li).onclick = () => openQR(link.short_url);
  $(".remove", li).onclick = () => askDelete(li, link, label);
  return li;
}

async function load(append = false) {
  const ticket = (latest = Symbol()); // ignore answers to outdated searches
  if (!append) {
    list.replaceChildren();
    more.hidden = true;
    show("loading");
  }
  const query = new URLSearchParams({ q: search.value.trim(), limit: PAGE, offset: list.children.length });
  try {
    const { data } = await api("GET", `/api/links?${query}`);
    if (latest !== ticket) return;
    list.append(...data.links.map(row));
    setTotal(data.total);
  } catch (err) {
    if (latest !== ticket) return;
    if (err.status === 401) return location.replace("/signin");
    if (append) return toast(err.message, true);
    $("#failed-why").textContent = err.message;
    show("failed");
  }
}

// Create
const composer = $("#composer"), url = $("#new-url"), alias = $("#new-alias"), error = $("#composer-error");
composer.addEventListener("submit", (e) => {
  e.preventDefault();
  busy($("[type=submit]", composer), async () => {
    fieldError(url, error);
    fieldError(alias, error);
    try {
      const { status, data } = await api("POST", "/api/shorten", { url: url.value, alias: alias.value });
      composer.reset();
      search.value = "";
      await load();
      list.querySelector(`[data-id="${data.id}"]`)?.classList.add("new");
      if (status === 200) toast("You already had a link for that URL");
      else toast("Link created");
    } catch (err) {
      if (err.status === 401) return location.replace("/signin");
      fieldError(/ending|3 to 32/.test(err.message) ? alias : url, error, err.message);
    }
  });
});
for (const field of [url, alias]) field.addEventListener("input", () => fieldError(field, error));

// Search
let typing;
search.addEventListener("input", () => {
  clearTimeout(typing);
  typing = setTimeout(() => load(), 220);
});
$("#clear").addEventListener("click", () => {
  search.value = "";
  search.focus();
  load();
});
$("#retry").addEventListener("click", () => load());
more.addEventListener("click", () => busy(more, () => load(true)));

// Delete
const dialog = $("#delete-dialog"), yes = $("#delete-yes");
function askDelete(li, link, label) {
  $("#delete-what").textContent = `${label} will stop working for everyone right away. This can't be undone, and the same ending can't be used again.`;
  yes.onclick = () => busy(yes, async () => {
    try {
      await api("DELETE", `/api/links/${link.id}`);
    } catch (err) {
      if (err.status !== 404) return toast(err.message, true);
    }
    dialog.close();
    li.remove();
    setTotal(total - 1);
    toast("Link deleted");
    search.focus();
  });
  dialog.showModal();
}

load();
