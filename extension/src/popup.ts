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
  password?: string;
  message?: string;
  error?: string;
}

const $ = <T extends HTMLElement>(id: string) => document.getElementById(id) as T;

const copyIcon = `<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect width="14" height="14" x="8" y="8" rx="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/></svg>`;

let tab: chrome.tabs.Tab | undefined;
let siteItems: Login[] = [];

function host(req: object): Promise<Reply> {
  return chrome.runtime.sendMessage({ type: "host", req });
}

function siteOf(url?: string): string {
  if(!url || !/^https?:/.test(url)) {
    return "";
  }

  return new URL(url).hostname.replace(/^www\./, "");
}

function notice(html: string) {
  $("notice").innerHTML = html;
  $("notice").hidden = false;
  $("main").hidden = true;
  $("footer").hidden = true;
}

function setStatus(text: string, on: boolean) {
  const el = $("status");
  el.textContent = text;
  el.classList.toggle("on", on);
}

function showError(rep: Reply): boolean {
  const msgs: Record<string, [string, string]> = {
    "not-installed": ["Not connected", "Run <code>ward browser-setup</code> once in a terminal, then reopen this popup."],
    "not-running": ["App closed", "Open the Ward app on this computer to fill passwords."],
    locked: ["Locked", "Unlock the Ward app to fill and save passwords."],
  };

  if(!rep.error) {
    return false;
  }

  const [status, body] = msgs[rep.error] ?? ["Error", rep.message || rep.error];
  setStatus(status, false);
  notice(body);

  return true;
}

function row(it: Login): HTMLLIElement {
  const li = document.createElement("li");
  const who = document.createElement("div");
  who.className = "who";
  who.innerHTML = "<b></b><span></span>";
  who.querySelector("b")!.textContent = it.title;
  who.querySelector("span")!.textContent = it.username || it.domain;

  const copy = document.createElement("button");
  copy.className = "btn icon";
  copy.title = "Copy password";
  copy.innerHTML = copyIcon;
  copy.onclick = () => copyPassword(it, copy);

  li.append(who, copy);
  if(siteOf(tab?.url) && siteItems.some((s) => s.id === it.id)) {
    const fill = document.createElement("button");
    fill.className = "btn primary";
    fill.textContent = "Fill";
    fill.onclick = () => fillLogin(it);
    li.append(fill);
  }

  return li;
}

function render(items: Login[], title: string, empty: string) {
  $("list-title").textContent = title;
  const list = $("list");
  list.replaceChildren(...items.map(row));
  $("empty").textContent = empty;
  $("empty").hidden = items.length > 0;
}

async function fillLogin(it: Login) {
  const rep: Reply = await chrome.runtime.sendMessage({ type: "fill", tabId: tab?.id, url: tab?.url, id: it.id });
  if(rep.error) {
    setStatus(rep.error, false);
    return;
  }

  window.close();
}

async function copyPassword(it: Login, btn: HTMLElement) {
  const rep = await host({ op: "fill", id: it.id });
  if(!rep.password) {
    return;
  }

  await navigator.clipboard.writeText(rep.password);
  btn.style.color = "var(--accent-text)";
  setStatus("Password copied", true);
}

async function search(q: string) {
  const site = siteOf(tab?.url);
  if(!q) {
    render(siteItems, site ? "On " + site : "Logins", site ? "No saved logins for this site yet." : "Search to find a login.");
    return;
  }

  const rep = await host({ op: "search", query: q });
  render(rep.items ?? [], "Results", "Nothing matches.");
}

async function showPending() {
  const cap = await chrome.runtime.sendMessage({ type: "pending", tabId: tab?.id });
  if(!cap) {
    return;
  }

  const site = siteOf(cap.url);
  $("save-title").textContent = (cap.state === "changed" ? "Update password for " : "Save login for ") + site + "?";
  $("save-user").textContent = cap.username || "No username";
  $("save").hidden = false;

  $("save-no").onclick = async () => {
    await chrome.runtime.sendMessage({ type: "dismiss", tabId: tab?.id });
    $("save").hidden = true;
  };

  $("save-yes").onclick = async () => {
    const rep = await host({ op: "save", url: cap.url, username: cap.username, password: cap.password, oldPassword: cap.oldPassword });
    await chrome.runtime.sendMessage({ type: "dismiss", tabId: tab?.id });
    $("save").hidden = true;
    setStatus(rep.error ? "Couldn't save" : "Saved", !rep.error);
  };
}

async function generate() {
  const rep = await host({ op: "generate" });
  if(!rep.password) {
    return;
  }

  await navigator.clipboard.writeText(rep.password);
  const out = $("gen-out");
  out.textContent = rep.password;
  const note = document.createElement("small");
  note.textContent = "Copied to the clipboard";
  out.append(note);
  out.hidden = false;
}

async function init() {
  [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
  const status = await host({ op: "status" });
  if(showError(status)) {
    return;
  }

  setStatus("Unlocked", true);
  $("main").hidden = false;
  $("footer").hidden = false;

  if(siteOf(tab?.url)) {
    const rep = await host({ op: "logins", url: tab?.url });
    siteItems = rep.items ?? [];
  }

  await search("");
  await showPending();

  let timer = 0;
  $<HTMLInputElement>("q").addEventListener("input", (e) => {
    clearTimeout(timer);
    timer = setTimeout(() => search((e.target as HTMLInputElement).value.trim()), 120);
  });

  $("gen").onclick = generate;
  $("q").focus();
}

init();
