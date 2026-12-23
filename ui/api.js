// The calls to the Go side, and what is shown while they last.
import { Call, Clipboard } from "/wails/runtime.js";
import { h } from "./dom.js";

const service = "github.com/jncss/goisam-gui/internal/manager.Service.";

// api.Method(...) calls the method of manager.Service with that name. Its errors have
// the message for the user, and perhaps the field of the form and a code.
export const api = new Proxy({}, {
  get: (_, method) => async (...args) => {
    try {
      return await Call.ByName(service + method, ...args);
    } catch (e) {
      const err = new Error(e.cause?.message || e.message || String(e));
      err.field = e.cause?.field || "";
      err.code = e.cause?.code || "";
      throw err;
    }
  },
});

// The one of the web view asks for a permission that it may not give.
export const copyText = (text) => Clipboard.SetText(text);

let texts = {};
export function setTexts(t) { texts = t; }

// tr returns a text in the current language; each %s is one of the values. It must be
// called with a literal text, so that the tests see it. For a text that comes from a
// list there is trName.
export function tr(text, ...values) {
  return (texts[text] || text).replace(/%s/g, () => values.shift());
}
export const trName = (text) => texts[text] || text;

const delay = 150; // milliseconds before telling that something is going on

// busy waits for something that can take long. While it lasts nothing else can be
// done, except stopping it if it can be.
export async function busy(what, stoppable, promise) {
  let veil;
  const stop = h("button", { onclick: () => { stop.disabled = true; api.Stop(); } }, tr("Stop"));
  const timer = setTimeout(() => {
    veil = h("dialog", { class: "busy", oncancel: (e) => { e.preventDefault(); if (stoppable) stop.click(); } },
      h("span", { class: "spinner" }), h("span", {}, what), stoppable && stop);
    document.body.append(veil);
    veil.showModal();
  }, delay);
  try {
    return await promise;
  } finally {
    clearTimeout(timer);
    veil?.close();
    veil?.remove();
  }
}
