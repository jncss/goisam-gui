// The definition of a table: its fields and its indexes.
import { api, busy, tr } from "./api.js";
import { button, fail, h, menu, toast } from "./dom.js";
import { ask, askName, askTyping, check, form, select, text } from "./form.js";

const kinds = ["string", "int64", "uint64", "float64", "bool", "bytes"];

export class StructureView {
  constructor(app, place) {
    this.app = app;
    this.place = place;
    this.el = h("section", { class: "structure" });
  }

  async load() {
    this.st = await busy(tr("Reading…"), true, api.Structure(this.place.table));
    this.#draw();
  }

  reload() { return this.load(); }

  #draw() {
    const { columns, indexes, lastSerial } = this.st;
    const write = this.app.canWrite;
    const more = (name, items) => write && button("more", "", (e) => menu(e.currentTarget, items), { title: tr("Change %s", name), class: "plain" });
    const notes = (c) => [
      c.key && (this.st.key.length > 1 ? tr("key %s", c.key) : tr("key")),
      c.serial && tr("numbered by itself (last: %s)", lastSerial), c.nullable && tr("can be NULL"),
      c.marked && tr("marked as a date"),
      c.ref && tr("refers to %s", c.ref) + (c.cascade ? " (" + tr("deleted with it") + ")" : ""),
    ].filter(Boolean).join(" · ");
    this.el.replaceChildren(
      h("header", {}, h("h2", {}, tr("Fields")), write && button("add", tr("Add field"), () => this.#addField())),
      h("table", {}, h("thead", {}, h("tr", {}, h("th", {}, tr("Name")), h("th", {}, tr("Type")), h("th", {}, tr("Details")), h("th"))),
        h("tbody", {}, columns.map((c) => h("tr", {}, h("td", {}, c.name), h("td", {}, c.kind + (c.time ? " (" + tr("date") + ")" : "")), h("td", {}, notes(c)), h("td", {}, more(c.name, [
          { label: tr("Rename…"), do: () => this.#rename(c.name, "RenameField") },
          { label: tr("Reference…"), do: () => this.#reference(c) },
          { label: tr("Add an index…"), do: () => this.#addIndex(c.name) },
          c.kind === "int64" && !c.serial && { label: c.marked ? tr("Remove the mark of date") : tr("Mark as a date"), do: () => this.#markAsDate(c) },
          null,
          { label: tr("Delete…"), danger: true, do: () => this.#dropField(c.name) },
        ])))))),
      h("header", {}, h("h2", {}, tr("Indexes")), write && button("add", tr("Add index"), () => this.#addIndex())),
      indexes.length ? h("table", {}, h("thead", {}, h("tr", {}, h("th", {}, tr("Name")), h("th", {}, tr("Type")), h("th", {}, tr("Fields")), h("th"))),
        h("tbody", {}, indexes.map((ix) => h("tr", {}, h("td", {}, ix.name), h("td", {}, ix.unique ? tr("unique") : tr("index")), h("td", {}, keyText(ix.fields)), h("td", {}, more(ix.name, [
          { label: tr("Rename…"), do: () => this.#rename(ix.name, "RenameIndex") },
          null,
          { label: tr("Delete…"), danger: true, do: () => this.#dropIndex(ix.name) },
        ])))))) : h("p", { class: "nothing" }, tr("There are no indexes.")));
  }

  // done waits for a form and, unless it is cancelled, tells it and reads again.
  async #done(promise, message) {
    try {
      const result = await promise;
      if (result === undefined) return;
      await this.load();
      toast(message(result));
      this.app.changed();
    } catch (e) { fail(e); }
  }

  #addField() {
    const nullable = check(), kind = select("string", kinds.map((k) => [k, k]));
    const { table } = this.place;
    return this.#done(form({
      title: tr("Add a field to %s", table), ok: tr("Add"), stoppable: true,
      fields: [
        { name: "name", label: tr("Name"), control: text() },
        { name: "kind", label: tr("Type"), control: kind },
        { name: "nullable", label: tr("Can be NULL"), control: nullable },
        { name: "value", label: tr("Value"), control: text(), help: tr("For the records that are already there. Empty: NULL if it can be, or else zero. In an int64 it can also be a date.") },
      ],
      submit: async (v) => { await api.AddField(table, v); return v.name; },
    }), (name) => tr("Field added: %s", name));
  }

  #rename(old, method) {
    return this.#done(askName(tr("Rename %s", old), tr("The programs that use the table must use the new name."), old,
      (name) => api[method](this.place.table, old, name)), (name) => tr("Now it is called %s", name));
  }

  // markAsDate changes what the file tells of a field, not its values.
  #markAsDate(c) {
    return this.#done(busy(tr("Saving…"), true, api.MarkAsDate(this.place.table, c.name, !c.marked).then(() => c.name)),
      (name) => c.marked ? tr("No longer marked as a date: %s", name) : tr("Marked as a date: %s", name));
  }

  #dropField(name) {
    return this.#done(askTyping(tr("Delete the field %s and its value in all the records", name), name, tr("Delete"),
      async () => { await api.DropField(this.place.table, name); return true; }), () => tr("Field deleted: %s", name));
  }

  #dropIndex(name) {
    return this.#done(ask(tr("Delete the index %s?", name), tr("The records do not change."), tr("Delete"),
      async () => { await api.DropIndex(this.place.table, name); return true; }), () => tr("Index deleted: %s", name));
  }

  async #reference(c) {
    let tables;
    try { tables = await api.Tables(); } catch (e) { return fail(e); }
    return this.#done(form({
      title: tr("Reference of the field %s", c.name), stoppable: true,
      text: tr("Its values will have to be the key of a record of the other table. It needs an index that begins with the field."),
      fields: [
        { name: "table", label: tr("Table"), control: select(c.ref, [["", tr("None")], ...tables.map((t) => [t.name, t.name])]) },
        { name: "cascade", label: tr("Delete it with the other record"), control: check(c.cascade) },
      ],
      submit: async (v) => { await api.SetRef(this.place.table, c.name, v.table, v.cascade); return true; },
    }), () => tr("Reference changed"));
  }

  #addIndex(first) {
    const names = this.st.columns.map((c) => c.name);
    const name = text();
    let typed = false;
    name.el.addEventListener("input", () => { typed = name.value !== ""; });
    const list = h("div", { class: "keys" });
    const value = () => [...list.children].map((el) => el.read());
    const suggest = () => { if (!typed) name.value = value().map((k) => k.name).join("_"); };
    const add = (n) => {
      const field = select(n, names.map((n) => [n, n]), { onchange: () => { show(); suggest(); }, "aria-label": tr("Field") });
      const desc = check(), folded = check();
      const words = h("label", {}, folded.el, tr("ignoring case and accents"));
      const show = () => {
        const isText = this.st.columns.find((c) => c.name === field.value).kind === "string";
        words.hidden = !isText;
        if (!isText) folded.el.checked = false;
      };
      const el = h("div", {}, field.el, h("label", {}, desc.el, tr("largest first")), words,
        button("close", "", () => { if (list.children.length > 1) { el.remove(); suggest(); } }, { title: tr("Remove the field"), class: "plain" }));
      el.read = () => ({ name: field.value, desc: desc.value, text: folded.value });
      show();
      list.append(el);
      suggest();
    };
    add(first ?? names.find((n) => !this.st.key.some((k) => k.name === n)) ?? names[0]);
    const rest = () => names.find((n) => !value().some((k) => k.name === n)) ?? names[0];
    const control = { el: h("div", {}, list, button("add", tr("Another field"), () => add(rest()), { class: "plain" })), get value() { return value(); }, focus: () => list.querySelector("select").focus() };
    return this.#done(form({
      title: tr("Add an index to %s", this.place.table), ok: tr("Add"), wide: true, doing: tr("Making the index…"), stoppable: true,
      fields: [
        { name: "fields", label: tr("Fields"), control },
        { name: "unique", label: tr("Without repeated values"), control: check() },
        { name: "name", label: tr("Name"), control: name },
      ],
      submit: async (v) => { await api.AddIndex(this.place.table, v); return v.name; },
    }), (n) => tr("Index added: %s", n));
  }
}

function keyText(fields) {
  return fields.map((k) => k.name + (k.text ? " (" + tr("ignoring case and accents") + ")" : "") + (k.desc ? " ↓" : "")).join(", ");
}

// createTable asks for a new table, and returns its name.
export function createTable() {
  return form({
    title: tr("New table"), text: tr("The other fields are added later, in the structure of the table."), ok: tr("Make it"),
    fields: [
      { name: "name", label: tr("Name of the table"), control: text() },
      { name: "key", label: tr("Field of the key"), control: text("id") },
      { name: "kind", label: tr("Type of the key"), control: select("serial", [["serial", tr("int64, numbered by itself")], ["int64", "int64"], ["string", "string"], ["uint64", "uint64"]]) },
    ],
    submit: async (v) => {
      const serial = v.kind === "serial";
      await api.CreateTable(v.name, v.key, serial ? "int64" : v.kind, serial);
      return v.name;
    },
  });
}
