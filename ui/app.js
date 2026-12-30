// The window: the first screen, and the tables with what is shown of each one.
import { api, busy, setTexts, tr } from "./api.js";
import { Assistant } from "./assistant.js";
import { button, fail, h, icon, menu, toast } from "./dom.js";
import { base, Files } from "./files.js";
import { askName, askTyping } from "./form.js";
import { Records } from "./records.js";
import { createTable, StructureView } from "./structure.js";

class App {
  file = null; // what Open returns
  side = true; // whether the whole record is shown
  tables = [];
  history = []; // the places before the current one
  place = null; // {table, tab, query, key}; the assistant is a tab without a table

  get canWrite() { return this.file !== null && !this.file.readOnly; }

  async start() {
    const s = await api.Start(navigator.language);
    setTexts(s.texts);
    this.versions = [["goisam-gui", s.version], ["goisam", s.goisam]];
    document.documentElement.lang = s.lang;
    document.documentElement.dataset.theme = s.theme;
    this.files = new Files(this);
    addEventListener("keydown", (e) => this.#key(e));
    addEventListener("unhandledrejection", (e) => { e.preventDefault(); fail(e.reason); });
    await this.welcome();
    if (s.file) await this.files.openPath(s.file);
  }

  async welcome() {
    const recent = await api.Recent();
    const f = this.files;
    const item = (shape, label, detail, action) => h("button", { type: "button", onclick: action }, icon(shape), h("span", {}, label), h("small", {}, detail));
    document.body.replaceChildren(h("main", { class: "welcome" },
      h("h1", {}, "goisam"), h("p", {}, tr("Manager of goisam databases")),
      h("div", { class: "start" }, button("open", tr("Open a file"), () => f.open(), { class: "primary" }), button("add", tr("New file"), () => f.create())),
      recent.length ? h("section", {}, h("h2", {}, tr("Recent files")), h("div", { class: "list" }, recent.map((p) => item("file", base(p), p, () => f.openPath(p))))) : "",
      h("section", {}, h("h2", {}, tr("Other files")), h("div", { class: "list" },
        item("restore", tr("Restore a backup"), tr("in a new file"), () => f.restore()),
        item("load", tr("Load a dump"), tr("in a new file"), () => f.loadNew()),
        item("dump", tr("Dump a file"), tr("as JSON"), () => f.dumpFile()),
        item("convert", tr("Convert an old file"), tr("to the current version of the format"), () => f.convert()))),
      h("footer", {}, h("span", {}, this.versions.map((v) => v.join(" ")).join("  ·  ")), button("theme", tr("Theme"), (e) => this.#themes(e), { class: "plain" }))));
    document.querySelector(".welcome button").focus();
  }

  // opened shows the tables of a file that has just been opened.
  opened(file) {
    this.file = file;
    this.assistant = new Assistant(this); // the conversation is about this file
    this.history = [];
    this.place = null;
    document.title = file.name + " — goisam";
    this.backButton = button("back", "", () => this.back(), { title: tr("Back") + " (Alt+←)" });
    this.list = h("nav", { "aria-label": tr("Tables") });
    this.main = h("main");
    document.body.replaceChildren(h("header", { class: "top" }, this.backButton,
      h("button", { type: "button", class: "file", title: file.path, onclick: (e) => this.files.menu(e) }, icon("file"), file.name, h("span", { class: "arrow" }, "▾")),
      file.readOnly && h("span", { class: "badge" }, tr("read-only")), h("span", { class: "gap" }),
      button("assistant", tr("Assistant"), () => this.ask(), { title: tr("Ask about the data, or for Go code") + " (Ctrl+I)" }),
      button("reload", "", () => this.reload().catch(fail), { title: tr("Read the data again") + " (F5)" }),
      button("theme", "", (e) => this.#themes(e), { title: tr("Theme") })),
    h("div", { class: "work" }, h("div", { class: "tables" }, h("h2", {}, tr("Tables")), this.list, this.canWrite && button("add", tr("New table"), () => this.#create(), { class: "plain" })), this.main));
    this.#nothing();
    this.refresh().then(() => { if (this.tables.length && !this.place) return this.go({ table: this.tables[0].name }); }).catch(fail);
  }

  // #themes shows the themes to choose one.
  #themes(e) {
    const root = document.documentElement;
    menu(e.currentTarget, [["system", tr("That of the system")], ["light", tr("Light")], ["dark", tr("Dark")]].map(([theme, label]) => ({
      label, checked: root.dataset.theme === theme,
      do: () => { root.dataset.theme = theme; api.SetTheme(theme).catch(fail); },
    })));
  }

  async close() {
    try { await busy(tr("Closing…"), false, api.Close()); } catch (e) { return fail(e); }
    this.file = this.view = this.place = null;
    document.title = "goisam";
    await this.welcome();
  }

  #nothing() {
    this.view = null;
    this.place = null;
    this.main.replaceChildren(h("p", { class: "nothing" }, this.tables.length ? tr("Choose a table.") : tr("There are no tables.")));
    this.backButton.disabled = !this.history.length;
  }

  // refresh reads the list of tables.
  async refresh() {
    this.tables = await api.Tables();
    this.list.replaceChildren(...this.tables.map((t) => h("div", { class: "table" + (t.name === this.place?.table ? " here" : "") },
      h("button", { type: "button", title: t.name, onclick: () => this.go({ table: t.name, tab: this.place?.table && this.place.tab }), oncontextmenu: (e) => { e.preventDefault(); this.#tableMenu(e, t); } },
        h("span", {}, t.name), h("small", {}, (t.exact ? "" : "> ") + t.count.toLocaleString(document.documentElement.lang))),
      button("more", "", (e) => this.#tableMenu(e.currentTarget, t), { title: tr("Change %s", t.name), class: "plain" }))));
  }

  // changed is called when something has been saved.
  changed() { this.refresh().catch(fail); }

  // go shows a place, and remembers the one before.
  async go(place) {
    const old = this.place, view = this.view;
    if (old) this.history.push(old);
    try {
      await this.#show({ ...place });
    } catch (e) {
      if (old) this.history.pop();
      this.place = old;
      this.view = view;
      fail(e);
      if (e.code === "gone") this.changed();
    }
  }

  // ask shows the assistant.
  ask() {
    if (this.file && this.place?.tab !== "assistant") return this.go({ tab: "assistant" });
  }

  async back() {
    const place = this.history.pop();
    if (!place) return;
    try { await this.#show(place); } catch (e) { fail(e); this.changed(); }
    this.backButton.disabled = !this.history.length;
  }

  async #show(place) {
    const before = this.place, shown = [...this.main.childNodes];
    place.tab ||= "records";
    this.place = place;
    const view = place.tab === "assistant" ? this.assistant : new (place.tab === "structure" ? StructureView : Records)(this, place);
    const tab = (name, label) => h("button", { type: "button", role: "tab", "aria-selected": String(place.tab === name), onclick: () => { if (this.place.tab !== name) this.go({ table: place.table, tab: name }); } }, label);
    if (view === this.assistant) this.main.replaceChildren(h("header", { class: "title alone" }, h("h1", {}, tr("Assistant")), view.tools), view.el);
    else this.main.replaceChildren(h("header", { class: "title" }, h("h1", {}, place.table), h("div", { role: "tablist" }, tab("records", tr("Records")), tab("structure", tr("Structure")))), view.el);
    try {
      await view.load();
    } catch (e) {
      this.main.replaceChildren(...shown);
      this.place = before;
      throw e;
    }
    this.view = view;
    this.backButton.disabled = !this.history.length;
    for (const el of this.list.children) el.classList.toggle("here", el.querySelector("span").textContent === place.table);
  }

  async reload() {
    if (!this.file) return;
    await this.refresh();
    if (this.place?.table && !this.tables.some((t) => t.name === this.place.table)) this.#nothing();
    else if (this.view) await this.view.reload();
    else if (this.tables.length) await this.go({ table: this.tables[0].name });
    else this.#nothing();
  }

  async #create() {
    const name = await createTable();
    if (name === undefined) return;
    await this.refresh();
    await this.go({ table: name, tab: "structure" });
    toast(tr("Table made: %s", name));
  }

  #tableMenu(at, t) {
    const n = (t.exact ? "" : "> ") + t.count;
    // done forgets the places of a table that has changed its name or is not there.
    const done = async (message, name) => {
      const here = this.place?.table === t.name;
      if (name !== t.name) {
        this.history = this.history.filter((p) => p.table !== t.name);
        if (here) this.#nothing();
      }
      await this.refresh();
      if (here && name) await (name === t.name ? this.view.load() : this.go({ table: name }));
      else if (!this.place) this.#nothing();
      toast(message);
    };
    menu(at, [
      { label: tr("Records"), do: () => this.go({ table: t.name }) },
      { label: tr("Structure"), do: () => this.go({ table: t.name, tab: "structure" }) },
      this.canWrite && null,
      this.canWrite && { label: tr("Rename…"), do: async () => {
        const name = await askName(tr("Rename the table %s", t.name), tr("The programs that use the table must use the new name."), t.name, (name) => api.RenameTable(t.name, name));
        if (name !== undefined && name !== t.name) await done(tr("Now it is called %s", name), name);
      } },
      this.canWrite && { label: tr("Empty…"), detail: tr("delete the records"), danger: true, do: async () => {
        if (await askTyping(tr("Delete the %s records of %s", n, t.name), t.name, tr("Delete"), async () => { await api.ClearTable(t.name); return true; })) await done(tr("The table %s is empty", t.name), t.name);
      } },
      this.canWrite && { label: tr("Delete…"), detail: tr("the whole table"), danger: true, do: async () => {
        if (await askTyping(tr("Delete the table %s, with %s records", t.name, n), t.name, tr("Delete"), async () => { await api.DropTable(t.name); return true; })) await done(tr("Table deleted: %s", t.name), "");
      } },
    ]);
  }

  #key(e) {
    if (document.querySelector("dialog[open]")) return;
    const key = (e.ctrlKey || e.metaKey ? "Ctrl+" : "") + (e.altKey ? "Alt+" : "") + (e.key.length === 1 ? e.key.toLowerCase() : e.key);
    const action = {
      "Ctrl+o": () => this.files.open(),
      F5: () => this.reload(),
      "Ctrl+r": () => this.reload(),
      "Alt+ArrowLeft": () => this.file && this.back(),
      "Ctrl+n": () => this.canWrite && this.view?.add?.(),
      "Ctrl+f": () => this.view?.filter?.(),
      "Ctrl+i": () => this.ask(),
    }[key];
    if (!action) return;
    e.preventDefault();
    Promise.resolve(action()).catch(fail);
  }
}

new App().start().catch(fail);
