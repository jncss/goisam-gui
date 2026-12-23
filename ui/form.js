// The forms, in a dialog.
import { api, busy, tr } from "./api.js";
import { button, h } from "./dom.js";

let ids = 0;

// Each control has an element, a value, and perhaps focus.

export function text(value = "", props = {}) {
  const el = h("input", { type: "text", spellcheck: "false", autocomplete: "off", ...props, value });
  return { el, get value() { return el.value; }, set value(v) { el.value = v; }, focus: () => { el.focus(); el.select(); } };
}

export function check(value = false) {
  const el = h("input", { type: "checkbox", checked: value });
  return { el, get value() { return el.checked; }, focus: () => el.focus() };
}

// select has options that are [value, text].
export function select(value, options, props = {}) {
  const el = h("select", props, options.map(([v, t]) => h("option", { value: v }, t)));
  el.value = value;
  return { el, get value() { return el.value; }, set value(v) { el.value = v; }, focus: () => el.focus() };
}

// file has a path, and a button for the window of the system. kind is that of
// Service.Choose.
export function file(kind, title, value = "") {
  const input = text(value);
  const el = h("div", { class: "file" }, input.el, button("", tr("Choose…"), async () => {
    try {
      const path = await api.Choose(kind, title, input.value);
      if (path) {
        input.value = path;
        input.el.dispatchEvent(new Event("input", { bubbles: true }));
      }
    } catch (e) {
      el.dispatchEvent(new CustomEvent("problem", { bubbles: true, detail: e.message }));
    }
    input.el.focus();
  }));
  return { el, get value() { return input.value.trim(); }, set value(v) { input.value = v; }, focus: input.focus };
}

// form shows a dialog and waits. fields are {name, label, control, help, extra}. When
// it is accepted it calls submit with the values: if that fails, the error is shown and
// the form stays, so that nothing written is lost. It returns what submit does, or
// undefined if the user cancels.
export function form({ title, text: about, fields = [], ok = tr("Accept"), danger = false, wide = false, doing = tr("Saving…"), stoppable = false, submit }) {
  return new Promise((resolve) => {
    const problem = h("p", { class: "problem", role: "alert", hidden: true });
    const show = (message) => { problem.textContent = message; problem.hidden = !message; };
    const rows = new Map();
    const list = fields.map((f) => {
      const id = "f" + ++ids;
      const input = f.control.el.matches("input,select,textarea") ? f.control.el : f.control.el.querySelector("input,select,textarea");
      if (input) input.id = id;
      const error = h("p", { class: "error", hidden: true });
      const isCheck = f.control.el.type === "checkbox";
      const row = h("div", { class: "field" + (isCheck ? " check" : "") },
        h("label", { for: id }, f.label, f.note && h("small", {}, f.note)),
        h("div", { class: "control" }, f.control.el, f.extra), error, f.help && h("p", { class: "help" }, f.help));
      rows.set(f.name, { row, error, control: f.control });
      return row;
    });
    const accept = h("button", { class: danger ? "danger" : "primary" }, ok);
    let changed = false, warned = false, working = false;
    const finish = (result) => { dialog.close(); dialog.remove(); resolve(result); };
    const cancel = () => {
      if (working) return;
      if (changed && !warned) {
        warned = true;
        show(tr("There are changes: cancel again to discard them"));
        return;
      }
      finish(undefined);
    };
    const send = async (e) => {
      e.preventDefault();
      if (working) return;
      working = accept.disabled = true;
      show("");
      for (const r of rows.values()) { r.error.hidden = true; r.row.classList.remove("wrong"); }
      try {
        const values = Object.fromEntries(fields.map((f) => [f.name, f.control.value]));
        finish(await busy(doing, stoppable, Promise.resolve(submit(values))));
      } catch (err) {
        const r = rows.get(err.field);
        if (r) {
          r.error.textContent = err.message;
          r.error.hidden = false;
          r.row.classList.add("wrong");
          r.control.focus?.();
        } else {
          show(err.message);
        }
      } finally {
        working = accept.disabled = false;
      }
    };
    const dialog = h("dialog", { class: "form" + (wide ? " wide" : ""), oncancel: (e) => { e.preventDefault(); cancel(); } },
      h("form", { onsubmit: send, oninput: () => { changed = true; warned = false; show(""); }, onproblem: (e) => show(e.detail) },
        h("h2", {}, title), about && h("p", { class: "about" }, about),
        h("div", { class: "fields" }, list), problem,
        h("footer", {}, h("button", { type: "button", onclick: cancel }, tr("Cancel")), accept)));
    // Only Escape cancels a dialog in the web views; some close it at the second one.
    dialog.addEventListener("keydown", (e) => {
      if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); cancel(); }
    });
    document.body.append(dialog);
    dialog.showModal();
    (fields.find((f) => !f.control.fixed)?.control.focus ?? (() => accept.focus()))();
  });
}

// problem makes an error in a field, for submit.
export function wrong(field, message) {
  return Object.assign(new Error(message), { field });
}

// ask asks for a yes. It returns what action does.
export function ask(title, about, ok, action, doing) {
  return form({ title, text: about, ok, danger: true, submit: action, doing, stoppable: true });
}

// askTyping makes the user type a name before something that cannot be undone.
export function askTyping(title, name, ok, action) {
  const control = text();
  return form({
    title, text: tr("This cannot be undone."), ok, danger: true, stoppable: true,
    fields: [{ name: "name", label: tr("Type %s to confirm", name), control }],
    submit: ({ name: typed }) => {
      if (typed !== name) throw wrong("name", tr("It is not the same name"));
      return action();
    },
  });
}

// askName asks for a new name.
export function askName(title, about, old, action) {
  return form({
    title, text: about, ok: tr("Rename"),
    fields: [{ name: "name", label: tr("New name"), control: text(old) }],
    submit: async ({ name }) => { await action(name); return name; },
  });
}
