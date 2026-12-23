// The records of a table: the grid, the filters and the whole record at the side.
import { api, busy, copyText, tr, trName } from "./api.js";
import { button, fail, h, icon, menu, toast } from "./dom.js";
import { ask, form, select, text } from "./form.js";
import { Grid, isNumber, pageSize } from "./grid.js";
import { recordForm } from "./record.js";

const operators = ["=", "≠", "contains", "starts with", "<", "≤", ">", "≥", "is NULL", "is not NULL"];
const alone = ["is NULL", "is not NULL"]; // without a value

export class Records {
  // place is {table, query, key}: what is shown, and the record to select. It is kept
  // up to date, so that going back finds everything as it was.
  constructor(app, place) {
    this.app = app;
    this.place = place;
    this.place.query ??= { table: place.table, index: "", auto: true, reverse: false, where: [] };
    this.grid = new Grid({
      read: (pos, backward, n) => api.Records(this.query, pos, backward, n),
      select: () => this.#selected(),
      open: () => app.canWrite && this.edit(),
      menu: (e) => this.#rowMenu(e),
      head: (c) => this.#sortBy(c),
      headMenu: (c, e) => this.#headMenu(c, e),
      edge: (last) => this.#edge(last),
      problem: fail,
    });
    this.count = h("button", { type: "button", class: "count", onclick: () => this.#countAll() });
    this.order = h("select", { "aria-label": tr("Order"), onchange: () => this.#change({ index: this.order.value, auto: false }) });
    this.reverse = button("down", "", () => this.#change({ reverse: !this.query.reverse }), { title: tr("Reverse the order") });
    this.chips = h("div", { class: "chips" });
    this.side = h("aside", { class: "record", "aria-label": tr("Record") });
    this.needRow = [
      app.canWrite && button("edit", tr("Edit"), () => this.edit(), { title: tr("Edit the record") + " (Enter)" }),
      app.canWrite && button("copy", tr("Copy"), () => this.add(true), { title: tr("Add a record like this one") }),
      app.canWrite && button("delete", tr("Delete"), () => this.remove(), { title: tr("Delete the record") + " (Del)" }),
    ].filter(Boolean);
    this.el = h("section", { class: "records", onkeydown: (e) => this.#key(e) },
      h("div", { class: "toolbar" },
        app.canWrite && button("add", tr("Add"), () => this.add(), { class: "primary", title: tr("Add a record") + " (Ctrl+N)" }), this.needRow,
        h("span", { class: "gap" }),
        button("filter", tr("Filter"), () => this.filter(), { title: tr("Show only some records") + " (Ctrl+F)" }),
        h("label", { class: "order" }, h("span", {}, tr("Order")), this.order), this.reverse,
        this.count,
        button("panel", "", () => { app.side = !app.side; this.#showSide(); }, { title: tr("Show or hide the whole record") })),
      this.chips, h("div", { class: "split" }, this.grid.el, this.side));
    this.#showSide();
  }

  get query() { return this.place.query; }

  async load() {
    if (this.place.key) await this.#around(this.place.key, "", 0, true);
    else await this.#edge(false);
    this.grid.el.focus();
  }

  // reload reads the records again, leaving the selected one where it was on the
  // screen. key is the one to select, if it is not the same.
  async reload(key) {
    const row = this.grid.selected ?? this.grid.firstVisible;
    const offset = this.grid.row >= 0 ? this.grid.offset : 0;
    return this.#around(key ?? row?.key ?? "", row?.pos ?? "", offset, false);
  }

  async #around(key, pos, offset, middle) {
    const page = await busy(tr("Reading…"), true, api.Around(this.query, key, pos, pageSize));
    const center = middle ? Math.floor(this.grid.el.clientHeight / 2 / 28) * 28 : offset;
    let sel = page.found;
    if (sel < 0 && pos && page.rows.length) { // the one that is now in its place
      sel = page.start ? Math.min(this.grid.row, page.rows.length - 1) : Math.min(pageSize, page.rows.length - 1);
    }
    this.#show(page, { sel, offset: center });
    return page;
  }

  async #edge(last) {
    this.#show(await busy(tr("Reading…"), true, api.Records(this.query, "", last, pageSize)), { atEnd: last });
  }

  #show(page, where) {
    this.page = page;
    const lead = (page.indexes.find((ix) => ix.name === page.index)?.fields ?? page.key)[0];
    this.order.replaceChildren(h("option", { value: "" }, tr("Primary key")), ...page.indexes.map((ix) => h("option", { value: ix.name }, ix.name)));
    this.order.value = page.index;
    this.reverse.replaceChildren(icon(lead.desc === this.query.reverse ? "up" : "down"));
    this.reverse.setAttribute("aria-pressed", this.query.reverse);
    this.grid.set(page, where);
    this.grid.drawHead((c) => c.name === lead.name && h("span", { class: "sort" }, icon(lead.desc === this.query.reverse ? "up" : "down")));
    this.#drawChips();
    this.#selected();
    this.#count();
  }

  // change changes the query, and starts again. If it cannot be, it stays as it was.
  async #change(change) {
    const old = this.place.query;
    this.place.query = { ...old, ...change };
    try {
      await this.#edge(false);
    } catch (e) {
      this.place.query = old;
      this.order.value = this.page.index;
      throw e;
    }
  }

  async #count() {
    const query = this.query;
    this.count.textContent = "…";
    try {
      const c = this.page.start && this.page.end ? { count: this.page.rows.length, exact: true } : await api.Count(query, false);
      if (query === this.query) this.#showCount(c);
    } catch (e) {
      if (query === this.query) this.count.textContent = "";
    }
  }

  #showCount({ count, exact }) {
    const n = count.toLocaleString(document.documentElement.lang);
    this.count.textContent = exact ? (count === 1 ? tr("1 record") : tr("%s records", n)) : tr("More than %s records", n);
    this.count.disabled = exact;
    this.count.title = exact ? "" : tr("Count all of them");
  }

  async #countAll() {
    try {
      this.#showCount(await busy(tr("Counting…"), true, api.Count(this.query, true)));
    } catch (e) { fail(e); }
  }

  #drawChips() {
    this.chips.replaceChildren(...this.query.where.map((c, i) => h("span", { class: "chip" },
      h("button", { type: "button", title: tr("Change the filter"), onclick: () => this.filter(i) }, h("b", {}, c.field), " " + trName(c.op) + (alone.includes(c.op) ? "" : " " + (c.shown ?? c.value))),
      button("close", "", () => this.#where(this.query.where.toSpliced(i, 1)), { title: tr("Remove the filter") }))));
    this.chips.hidden = !this.query.where.length;
    if (this.query.where.length > 1) this.chips.append(h("button", { type: "button", class: "link", onclick: () => this.#where([]) }, tr("Remove all")));
  }

  #where(where) { return this.#change({ where }).catch(fail); }

  // filter adds a condition, or changes the one at i.
  filter(i = -1) {
    const old = this.query.where[i];
    const field = this.page.columns.find((c) => c.name === old?.field) ?? this.grid.column;
    const value = text(old ? old.shown ?? old.value : "");
    const op = select(old?.op ?? (field.kind === "string" ? "contains" : "="), operators.map((o) => [o, trName(o)]), { onchange: () => { value.el.disabled = alone.includes(op.value); } });
    value.el.disabled = alone.includes(op.value);
    const done = form({
      title: tr("Show only some records"), ok: tr("Filter"), doing: tr("Reading…"), stoppable: true,
      fields: [
        { name: "field", label: tr("Field"), control: select(field.name, this.page.columns.map((c) => [c.name, c.name])) },
        { name: "op", label: tr("Condition"), control: op },
        { name: "value", label: tr("Value"), control: value },
      ],
      submit: async (v) => {
        const c = { field: v.field, op: v.op, value: alone.includes(v.op) ? "" : v.value };
        await this.#change({ where: old ? this.query.where.with(i, c) : [...this.query.where, c] });
        return true;
      },
    });
    value.focus();
    return done.then(() => this.grid.el.focus());
  }

  // sortBy orders by a field, if there is an index that begins with it; if it is
  // already the order, it reverses it.
  #sortBy(c) {
    const { indexes, index, key } = this.page;
    const now = (indexes.find((ix) => ix.name === index)?.fields ?? key)[0];
    if (now.name === c.name) return this.#change({ reverse: !this.query.reverse }).catch(fail);
    const other = key[0].name === c.name ? "" : indexes.find((ix) => ix.fields[0].name === c.name)?.name;
    if (other === undefined) return toast(tr("To order by %s it needs an index that begins with it", c.name));
    return this.#change({ index: other, auto: false, reverse: false }).catch(fail);
  }

  #headMenu(c, e) {
    menu(e, [
      { label: tr("Filter by %s…", c.name), do: () => this.filter() },
      c.kind === "int64" && { label: c.time ? tr("Show as a number") : tr("Show as a date"), do: () => this.showAsTime(c) },
    ]);
  }

  async showAsTime(c) {
    try {
      await api.ShowAsTime(this.place.table, c.name, !c.time);
      await this.reload();
    } catch (e) { fail(e); }
  }

  #rowMenu(e) {
    const row = this.grid.selected, c = this.grid.column, value = row.cells[this.grid.col];
    menu(e, [
      this.app.canWrite && { label: tr("Edit"), detail: "Enter", do: () => this.edit() },
      this.app.canWrite && { label: tr("Copy to a new record"), do: () => this.add(true) },
      { label: tr("Copy the value"), detail: "Ctrl+C", disabled: value === null, do: () => this.copyValue() },
      null,
      { label: tr("Only with this value"), detail: c.name, do: () => this.#onlyLike("=") },
      { label: tr("Without this value"), detail: c.name, do: () => this.#onlyLike("≠") },
      this.app.canWrite && null,
      this.app.canWrite && { label: tr("Delete"), detail: "Del", danger: true, do: () => this.remove() },
    ]);
  }

  // whole returns the selected field of the selected record, which in the grid can be
  // cut.
  async #whole() {
    const i = this.grid.col, rec = await api.Record(this.place.table, this.grid.selected.key);
    return { value: rec.values[i], column: rec.columns[i] };
  }

  async copyValue() {
    try {
      const { value } = await this.#whole();
      if (value.null) return;
      await copyText(value.text);
      toast(value.bytes ? tr("Copied, but only the start: it is too long") : tr("Copied"));
    } catch (e) { fail(e); }
  }

  async #onlyLike(op) {
    try {
      const { value, column } = await this.#whole();
      if (value.null) return await this.#where([...this.query.where, { field: column.name, op: op === "=" ? "is NULL" : "is not NULL", value: "" }]);
      if (!value.exact) return toast(tr("The value is too long for a filter"), true);
      const shown = value.text.length > 60 ? value.text.slice(0, 60) + "…" : value.text;
      await this.#where([...this.query.where, { field: column.name, op, value: value.text, exact: value.exact, shown }]);
    } catch (e) { fail(e); }
  }

  #key(e) {
    if (e.target !== this.grid.el) return;
    const key = (e.ctrlKey || e.metaKey ? "Ctrl+" : "") + e.key;
    const action = {
      Delete: () => this.app.canWrite && this.remove(),
      Insert: () => this.app.canWrite && this.add(),
      "Ctrl+c": () => this.grid.selected && this.copyValue(),
    }[key];
    if (action) {
      e.preventDefault();
      action();
    }
  }

  add(copy = false) {
    if (copy && !this.grid.selected) return;
    return this.#form(copy ? this.grid.selected.key : "", copy);
  }

  edit() { return this.grid.selected && this.#form(this.grid.selected.key, false); }

  async #form(key, copy) {
    try {
      const saved = await recordForm(this.place.table, key, copy);
      if (saved === undefined) return;
      const page = await this.reload(saved);
      toast(page.hidden ? tr("Record saved. The filters hide it") : tr("Record saved"));
      this.app.changed();
    } catch (e) { fail(e); } finally { this.grid.el.focus(); }
  }

  async remove() {
    const row = this.grid.selected;
    if (!row) return;
    try {
      const [rec, refs] = await Promise.all([api.Record(this.place.table, row.key), api.Referrers(this.place.table, row.key)]);
      const lost = refs.filter((r) => r.cascade && r.count);
      const done = await ask(tr("Delete the record %s?", rec.name),
        lost.length ? tr("The records that belong to it are deleted too: %s", lost.map((r) => `${r.table} (${r.exact ? "" : "> "}${r.count})`).join(", ")) : tr("This cannot be undone."),
        tr("Delete"), async () => { await api.Delete(this.place.table, row.key, row.version); return true; }, tr("Deleting…"));
      if (!done) return;
      await this.reload();
      toast(tr("Record deleted"));
      this.app.changed();
    } catch (e) { fail(e); } finally { this.grid.el.focus(); }
  }

  #showSide() {
    this.side.hidden = !this.app.side;
    if (this.app.side && this.page) this.#selected();
  }

  #selected() {
    const row = this.grid.selected;
    if (row) this.place.key = row.key;
    for (const b of this.needRow) b.disabled = !row;
    clearTimeout(this.waiting);
    if (!this.app.side) return;
    if (!row) return this.side.replaceChildren();
    this.waiting = setTimeout(() => this.#drawSide(row), 60); // not while an arrow is held
  }

  async #drawSide(row) {
    const table = this.place.table;
    try {
      const [rec, refs] = await Promise.all([api.Record(table, row.key), api.Referrers(table, row.key)]);
      if (row !== this.grid.selected) return;
      this.side.replaceChildren(h("div", {}, h("h2", {}, rec.name), h("dl", {}, rec.columns.map((c, i) => {
        const v = rec.values[i];
        const cls = v.null ? "null" : v.text === "" ? "null" : isNumber(c) ? "number" : c.kind === "bytes" ? "bytes" : "";
        return [h("dt", {}, c.name, h("small", {}, c.time ? tr("date") : c.kind)),
          h("dd", { class: cls }, v.null ? "NULL" : v.text === "" ? tr("empty") : v.text,
            v.bytes && h("small", {}, " … " + tr("(%s bytes)", v.bytes)),
            v.to && h("button", { type: "button", class: "link", title: tr("Show the record that it refers to"), onclick: () => this.app.go({ table: c.ref, key: v.to }) }, "→ " + c.ref))];
      })), refs.length > 0 && [h("h3", {}, tr("Records that refer to this one")), h("ul", { class: "referrers" }, refs.map((r) => h("li", {},
        h("button", { type: "button", class: "link", disabled: !r.count, onclick: () => this.#follow(r, rec) }, r.table + "." + r.field),
        h("span", {}, (r.exact ? "" : "> ") + r.count))))]));
    } catch (e) {
      if (row === this.grid.selected) this.side.replaceChildren(h("p", { class: "problem" }, e.message));
    }
  }

  #follow(r, rec) {
    const i = rec.columns.findIndex((c) => c.key === 1);
    const v = rec.values[i];
    this.app.go({ table: r.table, query: { table: r.table, index: "", auto: true, reverse: false, where: [{ field: r.field, op: "=", value: v.text, exact: v.exact, shown: rec.name }] } });
  }
}
