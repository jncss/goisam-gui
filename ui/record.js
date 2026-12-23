// The form to edit or add a record.
import { api, tr } from "./api.js";
import { h } from "./dom.js";
import { form, select } from "./form.js";

// recordForm edits the record with some key; with copy, it adds one like it; and
// without a key, it adds one. It returns the key of the record, or undefined if the
// user cancels.
export async function recordForm(table, key, copy) {
  const f = await api.Form(table, key, copy);
  const controls = f.columns.map((c, i) => control(c, f.fields[i]));
  return form({
    title: f.name ? tr("Edit %s", table + " " + f.name) : tr("Add a record to %s", table),
    text: tr("Enter saves; in a text, Shift+Enter makes a new line."),
    ok: tr("Save"), wide: true, stoppable: true,
    fields: f.columns.map((c, i) => ({
      name: c.name, label: c.name, note: (c.time ? tr("date") : c.kind) + (c.ref ? " → " + c.ref : ""), control: controls[i], extra: controls[i].extra, help: help(c, f.fields[i]),
    })),
    submit: () => {
      const changes = {};
      for (const [i, c] of f.columns.entries()) {
        const now = controls[i].input?.();
        const old = f.fields[i];
        // What has not been touched is not sent, and stays exactly as it was.
        if (now && (now.null !== old.null || now.text !== old.text)) changes[c.name] = { ...now, escaped: old.escaped };
      }
      return api.Save(table, key, copy, f.version, changes);
    },
  });
}

function help(c, field) {
  if (field.escaped) return tr("It has characters that cannot be typed: \\n is a new line, and \\\\ a backslash");
  if (c.time) return tr("In UTC, like 2026-12-31 23:59:59");
  if (c.kind === "bytes") return tr("In hexadecimal");
}

function control(c, field) {
  if (field.fixed) {
    const why = { key: field.text, serial: tr("The next number"), long: tr("It is too long to be edited here") }[field.fixed];
    return { el: h("output", {}, why), fixed: true };
  }
  if (c.kind === "bool") {
    const s = select(field.null ? "" : field.text || "false", [...(c.nullable ? [["", "NULL"]] : []), ["false", "false"], ["true", "true"]]);
    // A new one has nothing yet, and false is what goisam gives it.
    const first = field.text || "false";
    return { ...s, input: () => s.value === "" ? { null: true, text: "" } : { null: false, text: !field.null && s.value === first ? field.text : s.value } };
  }
  const canBeNull = c.nullable || c.serial;
  const isText = c.kind === "string";
  let isNull = field.null;
  const el = h("textarea", { rows: Math.min(12, field.text.split("\n").length), spellcheck: "false", class: isText ? "" : "exact", value: field.text });
  const button = canBeNull && isText && h("button", { type: "button", class: "null", title: tr("Leave it without a value"), onclick: () => {
    isNull = !isNull;
    if (isNull) el.value = "";
    show();
    el.dispatchEvent(new Event("input", { bubbles: true, cancelable: true, composed: false }));
  } }, "NULL");
  const show = () => {
    el.placeholder = isNull ? (c.serial ? tr("The next number") : "NULL") : isText && canBeNull ? tr("empty") : "";
    if (button) button.setAttribute("aria-pressed", isNull);
  };
  el.addEventListener("input", (e) => {
    if (e.isTrusted) isNull = canBeNull && !isText && el.value.trim() === "";
    el.rows = Math.min(12, el.value.split("\n").length);
    show();
  });
  el.addEventListener("keydown", (e) => {
    if (e.key !== "Enter" || e.shiftKey || e.isComposing) return;
    e.preventDefault();
    el.form.requestSubmit();
  });
  show();
  return { el, extra: button, value: "", focus: () => { el.focus(); el.select(); }, input: () => ({ null: isNull, text: isNull ? "" : el.value }) };
}
