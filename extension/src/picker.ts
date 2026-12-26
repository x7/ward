const settleTime = 300;

const pickerStyle = `
:host { all: initial; }
* { box-sizing: border-box; }

.panel {
  --bg: #1a1b1e;
  --input: #16171a;
  --hover: #26282c;
  --border: #2c2e33;
  --strong: #3a3d43;
  --text: #e9e9e7;
  --text3: #8b8f96;
  --accent: #23916c;
  overflow: hidden;
  color-scheme: dark;
  border: 1px solid var(--strong);
  border-radius: 10px;
  background: var(--bg);
  box-shadow: 0 8px 24px rgb(0 0 0 / 25%);
  color: var(--text);
  font: 14px/1.35 system-ui, sans-serif;
  text-align: left;
}

@media (prefers-color-scheme: light) {
  .panel {
    --bg: #ffffff;
    --input: #ffffff;
    --hover: #efefed;
    --border: #e3e3e0;
    --strong: #cfcfcb;
    --text: #1d1e20;
    --text3: #6d7178;
    --accent: #1d8061;
    color-scheme: light;
  }
}

header { display: flex; align-items: flex-start; gap: 8px; padding: 10px 8px 8px 12px; }
.heading { flex: 1; min-width: 0; }
.heading b { display: block; font-weight: 600; }
.heading span { color: var(--text3); font-size: 12.5px; }

.close {
  width: 24px;
  height: 24px;
  padding: 0;
  border: 0;
  border-radius: 6px;
  background: none;
  color: var(--text3);
  font: 18px/1 system-ui, sans-serif;
  cursor: pointer;
}

.close:hover { background: var(--hover); color: var(--text); }
.search { padding: 0 10px 8px; }

input {
  width: 100%;
  height: 32px;
  padding: 0 10px;
  border: 1px solid var(--strong);
  border-radius: 6px;
  outline: none;
  background: var(--input);
  color: var(--text);
  font: inherit;
}

input:focus { border-color: var(--accent); }
input::placeholder { color: var(--text3); }

ul {
  max-height: 204px;
  margin: 0;
  padding: 4px;
  overflow-y: auto;
  overscroll-behavior: contain;
  scrollbar-width: thin;
  scrollbar-color: var(--strong) transparent;
  border-top: 1px solid var(--border);
  list-style: none;
}

li { display: flex; align-items: center; gap: 10px; padding: 6px 8px; border-radius: 7px; cursor: pointer; }
li.active { background: var(--hover); }
.tile {
  display: grid;
  flex: none;
  place-items: center;
  width: 30px;
  height: 30px;
  border: 1px solid var(--strong);
  border-radius: 8px;
  color: var(--text3);
  font-weight: 600;
  text-transform: uppercase;
}

.tile img { width: 18px; height: 18px; border-radius: 4px; }
.who { flex: 1; min-width: 0; }
.tag { flex: none; color: var(--text3); font-size: 12px; }
.who b, .who span { display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.who b { font-weight: 500; }
.who span { color: var(--text3); font-size: 12.5px; }
.note { margin: 0; padding: 0 12px 10px; color: var(--text3); font-size: 13px; }
[hidden] { display: none; }
`;

interface Offer {
  heading: string;
  items: Login[];
  icons?: Record<string, string>;
  first?: string;
  message?: string;
  onPick?: (id: string) => void;
}

function element<K extends keyof HTMLElementTagNameMap>(tag: K, className = "", text = ""): HTMLElementTagNameMap[K] {
  const el = document.createElement(tag);
  el.className = className;
  el.textContent = text;

  return el;
}

class Picker {
  field: HTMLInputElement | null = null;

  private host: HTMLElement | null = null;
  private search = element("input");
  private list = element("ul");
  private note = element("p", "note");
  private items: Login[] = [];
  private first?: string;
  private icons: Record<string, string> = {};
  private onPick: Offer["onPick"];
  private shown: Login[] = [];
  private active = -1;
  private openedAt = 0;
  private covered = false;
  private observer: IntersectionObserver | null = null;

  constructor() {
    window.addEventListener("scroll", () => this.place(), true);
    window.addEventListener("resize", () => this.place());
  }

  offers(field: HTMLInputElement): boolean {
    return this.field === field && this.items.length > 0;
  }

  owns(e: Event): boolean {
    return this.host !== null && e.composedPath().includes(this.host);
  }

  open(field: HTMLInputElement, offer: Offer) {
    this.close();
    this.field = field;
    this.onPick = offer.onPick;
    this.first = offer.first;
    this.icons = offer.icons ?? {};
    this.items = offer.items.toSorted((a, b) => Number(b.id === offer.first) - Number(a.id === offer.first)
      || a.username.localeCompare(b.username) || a.title.localeCompare(b.title));
    this.host = document.createElement("div");
    const root = this.host.attachShadow({ mode: "closed" });
    const panel = this.build(offer);
    root.append(element("style", "", pickerStyle), panel);
    for(const type of ["keydown", "keypress", "keyup", "input"]) {
      root.addEventListener(type, (e) => e.stopPropagation());
    }

    const parent = field.closest("dialog, [role=dialog], [aria-modal=true]") ?? document.documentElement;
    parent.append(this.host);
    this.host.popover = "manual";
    this.host.showPopover();
    this.filter();
    this.place();
    this.openedAt = performance.now();
    this.watch(panel);
  }

  close() {
    this.observer?.disconnect();
    this.observer = null;
    this.host?.remove();
    this.host = null;
    this.field = null;
    this.items = [];
    this.shown = [];
  }

  onKey(e: KeyboardEvent) {
    if(e.key === "Escape") {
      this.close();
    } else if(e.key === "ArrowDown" && this.shown.length) {
      this.setActive((this.active + 1) % this.shown.length, true);
    } else if(e.key === "ArrowUp" && this.shown.length) {
      this.setActive((Math.max(this.active, 0) + this.shown.length - 1) % this.shown.length, true);
    } else if(e.key === "Enter" && this.active >= 0) {
      this.pick(e, this.active);
    } else {
      return;
    }

    e.preventDefault();
    e.stopPropagation();
  }

  private build(offer: Offer): HTMLElement {
    const panel = element("div", "panel");
    const header = element("header");
    const heading = element("div", "heading");
    const site = location.hostname.replace(/^www\./, "");
    heading.append(element("b", "", offer.heading), element("span", "", site));

    const close = element("button", "close", "×");
    close.type = "button";
    close.title = "Close";
    close.onclick = () => this.close();
    header.append(heading, close);

    const search = element("div", "search");
    this.search = element("input");
    this.search.type = "text";
    this.search.placeholder = "Search accounts";
    this.search.autocomplete = "off";
    this.search.spellcheck = false;
    this.search.oninput = () => this.filter();
    this.search.onkeydown = (e) => this.onKey(e);
    search.append(this.search);
    search.hidden = offer.items.length === 0;

    this.list = element("ul");
    this.note = element("p", "note", offer.message);
    panel.append(header, search, this.list, this.note);
    panel.addEventListener("mousedown", (e) => {
      if(e.target !== this.search) {
        e.preventDefault();
      }
    });

    return panel;
  }

  private filter() {
    const q = this.search.value.trim().toLowerCase();
    this.shown = this.items.filter((it) => (it.username + "\n" + it.title).toLowerCase().includes(q));
    this.list.replaceChildren(...this.shown.map((it, i) => this.row(it, i)));
    this.list.hidden = this.shown.length === 0;
    if(this.items.length) {
      this.note.textContent = this.shown.length ? "" : "No accounts match.";
      this.note.hidden = this.shown.length > 0;
    }

    this.setActive(q && this.shown.length ? 0 : -1, true);
    this.place();
  }

  private row(it: Login, index: number): HTMLLIElement {
    const li = element("li");
    const name = it.username || it.title;
    const who = element("div", "who");
    who.append(element("b", "", name), element("span", "", it.username ? it.title : "No username"));
    li.append(this.tile(it, Array.from(name)[0]), who);
    if(it.id === this.first) {
      li.append(element("span", "tag", "Last used"));
    } else if(it.hasTotp && this.items.some((other) => !other.hasTotp)) {
      li.append(element("span", "tag", "2FA"));
    }

    li.onmousemove = () => this.setActive(index, false);
    li.onclick = (e) => this.pick(e, index);

    return li;
  }

  private tile(it: Login, letter: string): HTMLElement {
    const icon = this.icons[it.domain];
    if(!icon) {
      return element("div", "tile", letter);
    }

    const box = element("div", "tile");
    const img = element("img");
    img.alt = "";
    img.src = "data:image/png;base64," + icon;
    img.onerror = () => box.replaceChildren(letter);
    box.append(img);

    return box;
  }

  private setActive(index: number, scroll: boolean) {
    this.active = index;
    Array.from(this.list.children).forEach((li, i) => li.classList.toggle("active", i === index));
    if(scroll) {
      this.list.children[index]?.scrollIntoView({ block: "nearest" });
    }
  }

  private pick(e: Event, index: number) {
    if(!e.isTrusted || !this.field || performance.now() - this.openedAt < settleTime) {
      return;
    }

    if(this.covered) {
      this.note.textContent = "Something on this page is covering Ward. Use the Ward icon in the toolbar instead.";
      this.note.hidden = false;
      this.place();

      return;
    }

    const { id } = this.shown[index];
    const onPick = this.onPick;
    this.close();
    onPick?.(id);
  }

  private watch(panel: HTMLElement) {
    this.covered = false;
    if(!("isVisible" in IntersectionObserverEntry.prototype)) {
      return;
    }

    this.covered = true;
    const options = { trackVisibility: true, delay: 100 } as IntersectionObserverInit;
    this.observer = new IntersectionObserver((entries) => {
      this.covered = !(entries[entries.length - 1] as IntersectionObserverEntry & { isVisible: boolean }).isVisible;
    }, options);
    this.observer.observe(panel);
  }

  private place() {
    if(!this.host || !this.field) {
      return;
    }

    const at = this.field.getBoundingClientRect();
    if(!this.field.isConnected || !at.width || at.bottom < 0 || at.top > innerHeight) {
      this.close();
      return;
    }

    const width = Math.min(Math.max(at.width, 280), 360, innerWidth - 16);
    const left = Math.max(8, Math.min(at.left, innerWidth - width - 8));
    this.setStyle({ position: "fixed", inset: "auto", width: width + "px", left: left + "px", top: "0px" });

    const height = this.host.offsetHeight;
    const below = at.bottom + 6;
    const above = at.top - height - 6;
    const top = below + height > innerHeight && above >= 0 ? above : below;
    this.setStyle({ top: top + "px" });
  }

  private setStyle(rules: Record<string, string>) {
    const base = { display: "block", margin: "0", padding: "0", border: "0", background: "none", overflow: "visible", height: "auto" };
    for(const [name, value] of Object.entries({ ...base, ...rules })) {
      this.host?.style.setProperty(name, value, "important");
    }
  }
}
