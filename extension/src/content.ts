const userHints = /user|login|email|mail|account|identifier|name/i;
const otpHints = /otp|one.?time|2fa|totp|mfa|verification|auth.?code|security.?code/i;

function visible(el: HTMLElement): boolean {
  const r = el.getBoundingClientRect();
  const style = getComputedStyle(el);

  return r.width > 0 && r.height > 0 && style.visibility !== "hidden" && style.display !== "none";
}

function inputs(root: ParentNode): HTMLInputElement[] {
  return Array.from(root.querySelectorAll<HTMLInputElement>("input")).filter((el) => !el.disabled && !el.readOnly && visible(el));
}

function passwordField(): HTMLInputElement | null {
  const focused = document.activeElement;
  if(focused instanceof HTMLInputElement && focused.type === "password") {
    return focused;
  }

  return inputs(document).find((el) => el.type === "password") ?? null;
}

function usernameField(pw: HTMLInputElement | null): HTMLInputElement | null {
  const scope = pw?.form ?? document;
  const textual = inputs(scope).filter((el) => ["text", "email", "tel", ""].includes(el.type));
  if(!pw) {
    return textual.find((el) => el.autocomplete === "username" || userHints.test(el.name + el.id)) ?? null;
  }

  const before = textual.filter((el) => el.compareDocumentPosition(pw) & Node.DOCUMENT_POSITION_FOLLOWING);
  const hinted = before.filter((el) => el.autocomplete === "username" || userHints.test(el.name + el.id + el.placeholder));

  return hinted.pop() ?? before.pop() ?? null;
}

function otpField(): HTMLInputElement | null {
  return inputs(document).find((el) => el.autocomplete === "one-time-code" || otpHints.test(el.name + el.id + el.placeholder)) ?? null;
}

function setValue(el: HTMLInputElement, value: string) {
  const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")?.set;
  el.focus();
  setter?.call(el, value);
  el.dispatchEvent(new Event("input", { bubbles: true }));
  el.dispatchEvent(new Event("change", { bubbles: true }));
}

function fill(username?: string, password?: string, code?: string) {
  const pw = passwordField();
  const user = usernameField(pw);
  if(user && username) {
    setValue(user, username);
  }

  if(pw && password) {
    setValue(pw, password);
  }

  const otp = otpField();
  if(!pw && otp && code) {
    setValue(otp, code);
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

chrome.runtime.onMessage.addListener((msg) => {
  if(msg.type === "fill" && msg.origin === location.origin) {
    fill(msg.username, msg.password, msg.code);
  }
});

document.addEventListener("submit", (e) => capture(e.target as HTMLFormElement), true);

document.addEventListener("keydown", (e) => {
  const t = e.target;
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
