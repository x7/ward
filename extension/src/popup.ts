interface Login {
  id: string;
  title: string;
  username: string;
  domain: string;
  hasTotp?: boolean;
}

interface Reply {
  unlocked?: boolean;
  items?: Login[];
  username?: string;
  password?: string;
  code?: string;
  icons?: Record<string, string>;
  last?: string;
  message?: string;
  error?: string;
}

const $ = <T extends HTMLElement>(id: string) => document.getElementById(id) as T;

const svg = (body: string) => `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">${body}</svg>`;
const userIcon = svg(`<circle cx="12" cy="8" r="5"/><path d="M20 21a8 8 0 0 0-16 0"/>`);
const keyIcon = svg(`<path d="m15.5 7.5 2.3 2.3a1 1 0 0 0 1.4 0l2.1-2.1a1 1 0 0 0 0-1.4L19 4"/><path d="m21 2-9.6 9.6"/><circle cx="7.5" cy="15.5" r="5.5"/>`);
const codeIcon = svg(`<circle cx="12" cy="12" r="10"/><path d="M12 6v6l4 2"/>`);
const doneIcon = svg(`<path d="M20 6 9 17l-5-5"/>`);

let tab: chrome.tabs.Tab | undefined;
let siteItems: Login[] = [];
let shownItems: Login[] = [];
let icons: Record<string, string> = {};
let activeRow = -1;
let statusTimer = 0;

function host(req: object): Promise<Reply> {
  return chrome.runtime.sendMessage({ type: "host", req });
}

function siteOf(url?: string): string {
  if(!url || !/^https?:/.test(url)) {
    return "";
  }

  return new URL(url).hostname.replace(/^www\./, "");
}

function setStatus(text: string, on: boolean) {
  clearTimeout(statusTimer);
  const el = $("status");
  el.textContent = text;
  el.classList.toggle("on", on);
}

function flash(text: string, on = true) {
  setStatus(text, on);
  statusTimer = setTimeout(() => setStatus("Unlocked", true), 2000);
}

function showError(rep: Reply): boolean {
  const msgs: Record<string, [string, string]> = {
    "not-installed": ["Connect Ward to this browser", "Run this once in a terminal, then restart the browser."],
    "not-running": ["Ward isn't open", "Open the Ward app on this computer to use your logins here."],
    locked: ["Ward is locked", "Unlock the Ward app to fill and save logins."],
  };

  $("notice").hidden = !rep.error;
  $("main").hidden = Boolean(rep.error);
  $("footer").hidden = Boolean(rep.error);
  if(!rep.error) {
    return false;
  }

  const [title, body] = msgs[rep.error] ?? ["Something went wrong", rep.message || rep.error];
  setStatus("", false);
  $("notice-title").textContent = title;
  $("notice-text").textContent = body;
  $("notice-code").hidden = rep.error !== "not-installed";

  return true;
}

function tile(it: Login): HTMLElement {
  const box = document.createElement("div");
  const letter = Array.from(it.title || it.domain || "?")[0].toUpperCase();
  box.className = "tile";
  const icon = icons[it.domain];
  if(!icon) {
    box.textContent = letter;
    return box;
  }

  const img = document.createElement("img");
  img.alt = "";
  img.src = "data:image/png;base64," + icon;
  img.onerror = () => box.replaceChildren(letter);
  box.append(img);

  return box;
}

function copyButton(title: string, icon: string, copy: () => Promise<boolean>): HTMLButtonElement {
  const btn = document.createElement("button");
  btn.className = "btn icon";
  btn.title = title;
  btn.ariaLabel = title;
  btn.innerHTML = icon;
  btn.onclick = async () => {
    if(!await copy()) {
      return;
    }

    btn.innerHTML = doneIcon;
    btn.classList.add("done");
    setTimeout(() => {
      btn.innerHTML = icon;
      btn.classList.remove("done");
    }, 1500);
  };

  return btn;
}

function onSite(it: Login): boolean {
  return siteItems.some((s) => s.id === it.id);
}

function row(it: Login): HTMLLIElement {
  const li = document.createElement("li");
  const who = document.createElement("div");
  const name = document.createElement("b");
  const detail = document.createElement("span");
  who.className = "who";
  const site = onSite(it) && it.username;
  name.textContent = site ? it.username : it.title || it.domain;
  detail.textContent = site ? it.title : it.username || it.domain;
  who.append(name, detail);
  li.append(tile(it), who);

  if(it.hasTotp) {
    li.append(copyButton("Copy 2FA code", codeIcon, () => copyCode(it, detail)));
  }

  if(it.username && !onSite(it)) {
    li.append(copyButton("Copy username", userIcon, () => copyText(it.username, "Username copied")));
  }

  li.append(copyButton("Copy password", keyIcon, () => copyPassword(it)));
  if(onSite(it)) {
    const fill = document.createElement("button");
    fill.className = "btn primary";
    fill.textContent = "Fill";
    fill.onclick = () => fillLogin(it);
    li.append(fill);
  }

  return li;
}

function section(title: string, items: Login[], empty: string): HTMLElement[] {
  const head = document.createElement("h2");
  const count = document.createElement("span");
  count.textContent = items.length ? String(items.length) : "";
  head.append(title, count);
  if(!items.length) {
    const note = document.createElement("p");
    note.className = "empty";
    note.textContent = empty;

    return [head, note];
  }

  const list = document.createElement("ul");
  list.append(...items.map(row));

  return [head, list];
}

function setActiveRow(index: number) {
  const rows = document.querySelectorAll("#lists li");
  activeRow = index;
  rows.forEach((li, i) => li.classList.toggle("active", i === index));
  rows[index]?.scrollIntoView({ block: "nearest" });
}

async function fillLogin(it: Login) {
  const rep: Reply = await chrome.runtime.sendMessage({ type: "fill", tabId: tab?.id, url: tab?.url, id: it.id });
  if(rep.error) {
    flash("Couldn't fill this page", false);
    return;
  }

  window.close();
}

async function copyText(text: string, done: string): Promise<boolean> {
  await navigator.clipboard.writeText(text);
  flash(done);

  return true;
}

async function copyPassword(it: Login): Promise<boolean> {
  const rep = await host({ op: "fill", id: it.id });
  if(!rep.password) {
    flash(rep.error ? "Couldn't get the password" : "No password saved", false);
    return false;
  }

  return copyText(rep.password, "Password copied");
}

async function copyCode(it: Login, detail: HTMLElement): Promise<boolean> {
  const rep = await host({ op: "fill", id: it.id });
  if(!rep.code) {
    flash(rep.error ? "Couldn't get the code" : "The 2FA key doesn't work", false);
    return false;
  }

  const before = detail.classList.contains("code") ? detail.title : detail.textContent ?? "";
  const half = Math.ceil(rep.code.length / 2);
  detail.textContent = rep.code.slice(0, half) + " " + rep.code.slice(half);
  detail.title = before;
  detail.classList.add("code");
  setTimeout(() => {
    detail.textContent = before;
    detail.classList.remove("code");
  }, 10000);

  return copyText(rep.code, "2FA code copied");
}

let searches = 0;

async function search(q: string) {
  const turn = ++searches;
  const site = siteOf(tab?.url);
  const rep = await host({ op: "search", query: q });
  if(turn !== searches || showError(rep)) {
    return;
  }

  icons = { ...icons, ...rep.icons };
  const found = rep.items ?? [];
  const others = q ? found : found.filter((it) => !onSite(it));
  const parts: HTMLElement[] = [];
  if(site && !q) {
    parts.push(...section(site, siteItems, "No saved logins for this site yet."));
  }

  if(q || others.length || !site) {
    parts.push(...section(q ? "Results" : "Other logins", others, q ? "Nothing matches." : "Your vault has no logins yet."));
  }

  if(found.length >= 40) {
    const note = document.createElement("p");
    note.className = "empty";
    note.textContent = "Showing the first 40. Search to find the rest.";
    parts.push(note);
  }

  shownItems = q || !site ? others : [...siteItems, ...others];
  $("lists").replaceChildren(...parts);
  $("lists").scrollTop = 0;
  setActiveRow(q && shownItems.length ? 0 : -1);
}

function onSearchKey(e: KeyboardEvent) {
  const it = shownItems[activeRow];
  const last = shownItems.length - 1;
  if(e.key === "ArrowDown" && last >= 0) {
    e.preventDefault();
    setActiveRow(activeRow < last ? activeRow + 1 : 0);
  } else if(e.key === "ArrowUp" && last >= 0) {
    e.preventDefault();
    setActiveRow(activeRow > 0 ? activeRow - 1 : last);
  } else if(e.key === "Enter" && it) {
    if(onSite(it)) {
      fillLogin(it);
    } else {
      copyPassword(it);
    }
  }
}

async function showPending() {
  const cap = await chrome.runtime.sendMessage({ type: "pending", tabId: tab?.id });
  if(!cap) {
    return;
  }

  const site = siteOf(cap.url);
  $("save-title").textContent = (cap.state === "changed" ? "Update password for " : "Save login for ") + site + "?";
  $("save-user").textContent = cap.username || "No username";
  $("save-yes").textContent = cap.state === "changed" ? "Update" : "Save";
  $("save").hidden = false;

  $("save-no").onclick = async () => {
    await chrome.runtime.sendMessage({ type: "dismiss", tabId: tab?.id });
    $("save").hidden = true;
  };

  $("save-yes").onclick = async () => {
    const rep = await host({ op: "save", url: cap.url, username: cap.username, password: cap.password, oldPassword: cap.oldPassword });
    if(rep.error) {
      flash("Couldn't save", false);
      return;
    }

    await chrome.runtime.sendMessage({ type: "dismiss", tabId: tab?.id });
    $("save").hidden = true;
    flash("Saved");
    await loadSite();
    await search($<HTMLInputElement>("q").value.trim());
  };
}

async function generate() {
  const rep = await host({ op: "generate" });
  const pw = rep.password;
  if(!pw) {
    flash("Couldn't make a password", false);
    return;
  }

  const out = $("gen-out");
  out.replaceChildren(...Array.from(pw).map((c) => {
    const el = document.createElement("span");
    el.className = /\d/.test(c) ? "digit" : /[a-z]/i.test(c) ? "" : "symbol";
    el.textContent = c;

    return el;
  }));
  out.onclick = () => copyText(pw, "Password copied");
  out.hidden = false;
  $("gen").textContent = "Try another";
  await copyText(pw, "Password copied");
}

async function loadSite() {
  if(siteOf(tab?.url)) {
    const rep = await host({ op: "logins", url: tab?.url });
    icons = { ...icons, ...rep.icons };
    siteItems = (rep.items ?? []).sort((a, b) => a.username.localeCompare(b.username) || a.title.localeCompare(b.title));
  }
}

async function load() {
  const status = await host({ op: "status" });
  if(showError(status)) {
    return;
  }

  setStatus("Unlocked", true);
  await loadSite();
  await search("");
  await showPending();
  $("q").focus();
}

async function init() {
  [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
  let timer = 0;
  $<HTMLInputElement>("q").addEventListener("input", (e) => {
    clearTimeout(timer);
    timer = setTimeout(() => search((e.target as HTMLInputElement).value.trim()), 120);
  });

  $("q").addEventListener("keydown", onSearchKey);
  $("gen").onclick = generate;
  $("retry").onclick = load;

  const keys = (await chrome.commands.getAll()).find((c) => c.name === "fill-login")?.shortcut;
  $("hint").textContent = keys ? "Press " + keys + " on a login page to fill it." : "";
  await load();
}

init();
