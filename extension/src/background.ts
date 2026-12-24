const HOST = "dev.ward.host";

interface HostRequest {
  op: string;
  url?: string;
  id?: string;
  query?: string;
  username?: string;
  password?: string;
  oldPassword?: string;
}

interface HostReply {
  unlocked?: boolean;
  items?: { id: string; title: string; username: string; domain: string; hasTotp?: boolean }[];
  username?: string;
  password?: string;
  code?: string;
  message?: string;
  error?: string;
}

interface Captured {
  url: string;
  username: string;
  password: string;
  oldPassword?: string;
  state: string;
}

async function askHost(req: HostRequest): Promise<HostReply> {
  try {
    return await chrome.runtime.sendNativeMessage(HOST, req);
  } catch(e) {
    const msg = String((e as Error).message || e);
    if(msg.toLowerCase().includes("not found") || msg.toLowerCase().includes("no such native")) {
      return { error: "not-installed" };
    }

    return { error: "host-failed", message: msg };
  }
}

function pendingKey(tabId: number): string {
  return "pending:" + tabId;
}

async function getPending(tabId: number): Promise<Captured | null> {
  const key = pendingKey(tabId);

  return (await chrome.storage.session.get(key))[key] as Captured ?? null;
}

async function fillTab(tabId: number, url: string, id: string): Promise<HostReply> {
  const origin = URL.parse(url ?? "")?.origin;
  if(!origin || origin === "null") {
    return { unlocked: true, error: "Can't fill on this page." };
  }

  const rep = await askHost({ op: "fill", id, url });
  if(rep.error) {
    return rep;
  }

  await chrome.tabs.sendMessage(tabId, { type: "fill", origin, username: rep.username, password: rep.password, code: rep.code });

  return { unlocked: true, message: "filled" };
}

async function onCaptured(tabId: number, cap: Captured) {
  const rep = await askHost({ op: "check", url: cap.url, username: cap.username, password: cap.password, oldPassword: cap.oldPassword });
  if(rep.error) {
    return;
  }

  if(rep.message === "saved") {
    const old = await getPending(tabId);
    if(old && new URL(old.url).hostname === new URL(cap.url).hostname) {
      await clearPending(tabId);
    }

    return;
  }

  cap.state = rep.message || "new";
  await chrome.storage.session.set({ [pendingKey(tabId)]: cap });
  await chrome.action.setBadgeBackgroundColor({ tabId, color: "#23916c" });
  await chrome.action.setBadgeText({ tabId, text: "1" });
}

async function clearPending(tabId: number) {
  await chrome.storage.session.remove(pendingKey(tabId));
  await chrome.action.setBadgeText({ tabId, text: "" });
}

chrome.runtime.onMessage.addListener((msg, sender, reply) => {
  const fromExtension = sender.url?.startsWith(chrome.runtime.getURL("")) ?? false;
  if(!fromExtension && msg.type !== "captured") {
    return false;
  }

  const tabId = msg.tabId ?? sender.tab?.id;
  const handlers: Record<string, () => Promise<unknown>> = {
    host: () => askHost(msg.req),
    fill: () => fillTab(tabId, msg.url, msg.id),
    captured: () => onCaptured(tabId, msg.data),
    pending: () => getPending(tabId),
    dismiss: () => clearPending(tabId),
  };

  const run = handlers[msg.type];
  if(!run) {
    return false;
  }

  run().then(reply, (e) => reply({ error: String(e) }));

  return true;
});

chrome.commands.onCommand.addListener(async (cmd) => {
  if(cmd !== "fill-login") {
    return;
  }

  const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
  if(!tab?.id || !tab.url) {
    return;
  }

  const rep = await askHost({ op: "logins", url: tab.url });
  const first = rep.items?.[0];
  if(first) {
    await fillTab(tab.id, tab.url, first.id);
  }
});

chrome.tabs.onRemoved.addListener((tabId) => {
  chrome.storage.session.remove(pendingKey(tabId));
});
