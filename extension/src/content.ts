const userHints = /user|login|email|mail|account|identifier|name/i;
const loginHints = /user|login|e-?mail|identifier/i;
const signInHints = /log.?in|sign.?in|auth|session|sso/i;
const signInText = /\b(log|sign)[ -]?(in|on)\b|\blogin\b|welcome back|(continue|sign up) with (google|apple|facebook|microsoft|email)/i;
const textTypes = ["text", "email", "tel", ""];
const otpHints = /otp|one.?time|2fa|totp|mfa|two.?factor|verification|auth.?code|authenticat\w*.?code|security.?code|\d.?digit/i;
const otpTypes = [...textTypes, "number", "password"];

function visible(el: HTMLElement): boolean {
  const r = el.getBoundingClientRect();
  const style = getComputedStyle(el);

  return r.width > 0 && r.height > 0 && style.visibility !== "hidden" && style.display !== "none";
}

function inputs(root: ParentNode): HTMLInputElement[] {
  return Array.from(root.querySelectorAll<HTMLInputElement>("input")).filter((el) => !el.disabled && !el.readOnly && visible(el));
}

function passwordField(near?: HTMLInputElement): HTMLInputElement | null {
  const start = near ?? document.activeElement;
  if(start instanceof HTMLInputElement && start.type === "password") {
    return start;
  }

  return inputs(near?.form ?? document).find((el) => el.type === "password") ?? null;
}

function usernameField(pw: HTMLInputElement | null): HTMLInputElement | null {
  const scope = pw?.form ?? document;
  const textual = inputs(scope).filter((el) => textTypes.includes(el.type));
  if(!pw) {
    return textual.find((el) => el.autocomplete === "username" || userHints.test(el.name + el.id)) ?? null;
  }

  const before = textual.filter((el) => el.compareDocumentPosition(pw) & Node.DOCUMENT_POSITION_FOLLOWING);
  const hinted = before.filter((el) => el.autocomplete === "username" || userHints.test(el.name + el.id + el.placeholder));

  return hinted.pop() ?? before.pop() ?? null;
}

function namesOf(el: HTMLInputElement): string {
  const labels = Array.from(el.labels ?? []).map((label) => label.textContent);

  return [el.name, el.id, el.placeholder, el.ariaLabel, ...labels].join(" ");
}

function nearSignInText(el: HTMLInputElement): boolean {
  let box = el.parentElement;
  while(box && box !== document.body) {
    const text = box.innerText;
    if(text.length > 800 || inputs(box).length > 4) {
      return false;
    }

    if(signInText.test(text)) {
      return true;
    }

    box = box.parentElement;
  }

  return false;
}

function digitBoxes(near: HTMLInputElement): HTMLInputElement[] {
  if(near.maxLength !== 1) {
    return [];
  }

  return inputs(near.form ?? document).filter((el) => el.maxLength === 1 && el.type === near.type);
}

function isOtpField(el: HTMLInputElement): boolean {
  if(el.disabled || el.readOnly || !otpTypes.includes(el.type) || el.autocomplete.startsWith("cc-")) {
    return false;
  }

  if(el.autocomplete.split(" ").includes("one-time-code")) {
    return true;
  }

  const boxes = digitBoxes(el).length;
  const names = namesOf(el);
  if(el.type === "password" && /pass/i.test(names)) {
    return false;
  }

  return otpHints.test(names) || (boxes >= 4 && boxes <= 8);
}

async function fillCode(near: HTMLInputElement, code: string) {
  const boxes = digitBoxes(near);
  if(boxes.length < code.length) {
    setValue(near, code);
    return;
  }

  for(const [i, digit] of Array.from(code).entries()) {
    setValue(boxes[i], digit);
    await new Promise((done) => setTimeout(done, 10));
  }
}

function isLoginField(el: HTMLInputElement): boolean {
  if(el.disabled || el.readOnly || isOtpField(el)) {
    return false;
  }

  const hints = el.autocomplete.split(" ");
  if(el.type === "password") {
    return !hints.includes("new-password");
  }

  if(!textTypes.includes(el.type)) {
    return false;
  }

  if(hints.includes("username")) {
    return true;
  }

  const pw = passwordField(el);
  if(pw) {
    return isLoginField(pw) && usernameField(pw) === el;
  }

  const form = el.form;
  const place = [location.hostname, location.pathname, form?.id, form?.className, form?.getAttribute("action")].join(" ");

  if(!hints.includes("email") && !loginHints.test(namesOf(el))) {
    return false;
  }

  return signInHints.test(place) || nearSignInText(el);
}

function setValue(el: HTMLInputElement, value: string) {
  const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")?.set;
  el.focus();
  setter?.call(el, value);
  el.dispatchEvent(new Event("input", { bubbles: true }));
  el.dispatchEvent(new Event("change", { bubbles: true }));
}

function fill(username?: string, password?: string, code?: string, near?: HTMLInputElement) {
  const pw = passwordField(near);
  const user = near && near !== pw ? near : usernameField(pw);
  if(user && username) {
    setValue(user, username);
  }

  if(pw && password) {
    setValue(pw, password);
  }

  const otp = near ? null : inputs(document).find(isOtpField);
  if(!pw && otp && code) {
    fillCode(otp, code);
  }
}

function capture(form: ParentNode) {
  const filled = inputs(form).filter((el) => el.type === "password" && el.value);
  if(!filled.length) {
    return;
  }

  const old = filled.find((el) => el.autocomplete === "current-password")
    ?? (filled.length > 1 && filled[0].value !== filled[1].value ? filled[0] : undefined);
  const pw = filled.find((el) => el !== old && el.autocomplete === "new-password")
    ?? filled.find((el) => el !== old)
    ?? filled[0];

  const user = usernameField(filled[0]);
  chrome.runtime.sendMessage({
    type: "captured",
    data: { url: location.href, username: user?.value ?? "", password: pw.value, oldPassword: old && old !== pw ? old.value : "" },
  });
}

function ask(msg: object): Promise<Reply> {
  return chrome.runtime.sendMessage(msg).catch(() => ({ error: "disconnected" }));
}

const picker = new Picker();
let offers = 0;

async function pickLogin(id: string, field: HTMLInputElement) {
  const rep = await ask({ type: "pick", id });
  if(!rep.error && field.isConnected) {
    fill(rep.username, rep.password, undefined, field);
  }
}

async function pickCode(id: string, field: HTMLInputElement) {
  const rep = await ask({ type: "pick-code", id });
  if(rep.code && field.isConnected) {
    await fillCode(field, rep.code);
  } else if(!rep.error) {
    picker.open(field, { heading: "No code", items: [], message: "The 2FA key saved for this account doesn't work. Check it in the Ward app." });
  }
}

async function offerLogins(field: HTMLInputElement) {
  if(picker.offers(field)) {
    return;
  }

  picker.close();
  const offer = ++offers;
  const rep = await ask({ type: "site-logins" });
  if(offer !== offers || document.activeElement !== field) {
    return;
  }

  if(rep.error === "locked") {
    picker.open(field, { heading: "Ward is locked", items: [], message: "Unlock the Ward app, then click here again." });
    return;
  }

  const wantCode = isOtpField(field);
  const items = (rep.items ?? []).filter((it) => it.hasTotp || !wantCode);
  if(items.length) {
    picker.open(field, {
      heading: wantCode ? "Use a 2FA code?" : "Use a saved login?",
      items,
      icons: rep.icons,
      first: rep.last,
      onPick: (id) => wantCode ? pickCode(id, field) : pickLogin(id, field),
    });
  }
}

chrome.runtime.onMessage.addListener((msg) => {
  if(msg.type === "fill" && msg.origin === location.origin) {
    fill(msg.username, msg.password, msg.code);
  }
});

document.addEventListener("submit", (e) => capture(e.target as HTMLFormElement), true);

document.addEventListener("pointerdown", (e) => {
  if(!picker.owns(e) && e.target !== picker.field) {
    picker.close();
  }
}, true);

document.addEventListener("focusin", (e) => {
  if(!picker.owns(e) && e.target !== picker.field) {
    picker.close();
  }
}, true);

document.addEventListener("click", (e) => {
  const t = e.composedPath()[0];
  if(e.isTrusted && t instanceof HTMLInputElement && (isLoginField(t) || isOtpField(t))) {
    offerLogins(t);
  }
}, true);

document.addEventListener("keydown", (e) => {
  const t = e.target;
  if(e.isTrusted && t === picker.field) {
    picker.onKey(e);
    if(e.defaultPrevented) {
      return;
    }
  }

  if(e.key === "Enter" && t instanceof HTMLInputElement && t.type === "password") {
    capture(t.form ?? document);
  }
}, true);

document.addEventListener("click", (e) => {
  const btn = (e.target as HTMLElement).closest?.("button, input[type=submit]") as HTMLButtonElement | null;
  if(btn && btn.type === "submit" && passwordField()) {
    capture(btn.form ?? document);
  }
}, true);
