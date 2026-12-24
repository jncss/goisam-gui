// What can be done with whole files.
import { api, busy, tr } from "./api.js";
import { bytes, fail, h, menu, toast } from "./dom.js";
import { file, form, select, text } from "./form.js";

const newFile = (value) => ({ name: "file", label: tr("New file"), control: file("save", tr("New file"), value) });
const oldFile = (label) => ({ name: "from", label, control: file("open", label) });

export class Files {
  constructor(app) { this.app = app; }

  // choose asks for a file with the window of the system.
  async #choose(kind, title) {
    try { return await api.Choose(kind, title, ""); } catch (e) { fail(e); }
  }

  async open() {
    const path = await this.#choose("open", tr("Open a file"));
    if (path) await this.openPath(path);
  }

  // openPath opens a file. One with the previous version of the format is converted,
  // if the user wants.
  async openPath(path, create = false) {
    try {
      this.app.opened(await busy(tr("Opening…"), false, api.Open(path, create)));
      return true;
    } catch (e) {
      if (e.code === "old") return this.convert(path);
      fail(e);
    }
  }

  async create() {
    const path = await this.#choose("save", tr("New file"));
    if (path) await this.openPath(path, true);
  }

  // make shows a form for a new file, and then opens it.
  async #make(options, message) {
    const done = await form({ ok: tr("Make it"), ...options });
    if (done && await this.openPath(done.file)) toast(message(done));
  }

  async convert(path = "") {
    const from = file("open", tr("Old file"), path);
    const to = newFile(path && await api.NameFor(path));
    from.el.addEventListener("input", async () => { if (from.value && !to.control.value) to.control.value = await api.NameFor(from.value); });
    return this.#make({
      title: tr("Convert an old file"), doing: tr("Converting…"), stoppable: true,
      text: tr("It makes a new file with the current version of the format. The old one is not touched. Programs with an older goisam cannot open the new one."),
      fields: [{ name: "from", label: tr("Old file"), control: from }, to],
      submit: async (v) => { await api.Convert(v.from, v.file); return v; },
    }, () => tr("Converted, checked and open"));
  }

  restore() {
    return this.#make({
      title: tr("Restore a backup"), doing: tr("Restoring…"), stoppable: true, fields: [oldFile(tr("Backup")), newFile()],
      submit: async (v) => { await api.Restore(v.from, v.file); return v; },
    }, () => tr("Backup restored and open"));
  }

  loadNew() {
    return this.#make({
      title: tr("Load a dump in a new file"), doing: tr("Loading…"), stoppable: true, fields: [oldFile(tr("Dump")), newFile()],
      submit: async (v) => ({ ...v, loaded: await api.LoadNew(v.from, v.file) }),
    }, (v) => tr("Loaded: %s tables and %s records", v.loaded.tables, v.loaded.records));
  }

  async dumpFile() {
    const done = await form({
      title: tr("Dump a file"), text: tr("It writes all the tables as JSON."), ok: tr("Dump"), doing: tr("Dumping…"), stoppable: true,
      fields: [oldFile(tr("Database")), newFile()],
      submit: async (v) => { await api.DumpFile(v.from, v.file); return v; },
    });
    if (done) toast(tr("Dumped to %s", base(done.file)));
  }

  async dump() {
    let tables;
    try { tables = await api.Tables(); } catch (e) { return fail(e); }
    const done = await form({
      title: tr("Dump"), text: tr("It writes the tables as JSON."), ok: tr("Dump"), doing: tr("Dumping…"), stoppable: true,
      fields: [{ name: "table", label: tr("Table"), control: select("", [["", tr("All")], ...tables.map((t) => [t.name, t.name])]) }, newFile()],
      submit: async (v) => { await api.Dump(v.file, v.table); return v; },
    });
    if (done) toast(tr("Dumped to %s", base(done.file)));
  }

  async load() {
    const done = await form({
      title: tr("Load a dump"), text: tr("The records are added to those of the tables, which are made if they do not exist. Either all of it is loaded or nothing is."),
      ok: tr("Load"), doing: tr("Loading…"), stoppable: true, fields: [oldFile(tr("Dump"))],
      submit: (v) => api.Load(v.from),
    });
    if (!done) return;
    toast(tr("Loaded: %s tables and %s records", done.tables, done.records));
    await this.app.reload();
  }

  async backup() {
    const name = await form({
      title: tr("Backup"), text: tr("Compressed and checked, with the date in the name."), ok: tr("Make it"), doing: tr("Making the backup…"), stoppable: true,
      fields: [
        { name: "dir", label: tr("Folder"), control: file("folder", tr("Folder")) },
        { name: "keep", label: tr("Copies to keep"), control: text("", { inputmode: "numeric", pattern: "[0-9]*", maxlength: "4" }), help: tr("Empty: all of them. With a number, the oldest copies of this file in the folder are deleted.") },
      ],
      submit: (v) => api.Backup(v.dir, Number(v.keep)),
    });
    if (name) toast(tr("Backup made: %s", name));
  }

  async compact() {
    const z = await form({
      title: tr("Compact"), text: tr("It copies this file to a new one without free space, and checks it. This one is not touched."), ok: tr("Make it"), doing: tr("Compacting…"), stoppable: true,
      fields: [newFile()], submit: (v) => api.Compact(v.file),
    });
    if (z) toast(tr("Compacted and checked: from %s to %s", bytes(z.before), bytes(z.after)));
  }

  async check() {
    try {
      await busy(tr("Checking…"), true, api.Check());
      toast(tr("The file is correct"));
    } catch (e) { fail(e); }
  }

  async info() {
    try {
      const i = await api.Info();
      const close = () => { dialog.close(); dialog.remove(); };
      const dialog = h("dialog", { class: "form wide", oncancel: () => dialog.remove() }, h("h2", {}, tr("Information")), h("dl", { class: "info" }, [
        [tr("File"), i.path], [tr("Size"), bytes(i.size)], [tr("Free inside"), bytes(i.free)],
        [tr("Pages"), tr("%s of %s bytes", i.pages, i.page)], [tr("Format"), tr("version %s", i.format)],
        ...this.app.versions,
      ].map(([k, v]) => [h("dt", {}, k), h("dd", {}, v)])), h("footer", {}, h("button", { type: "button", class: "primary", onclick: close }, tr("Close"))));
      document.body.append(dialog);
      dialog.showModal();
    } catch (e) { fail(e); }
  }

  // menu shows what can be done with the open file.
  menu(e) {
    const readOnly = !this.app.canWrite;
    menu(e.currentTarget, [
      { label: tr("Open…"), detail: "Ctrl+O", do: () => this.open() },
      { label: tr("New…"), do: () => this.create() },
      { label: tr("Close"), do: () => this.app.close() },
      null,
      { label: tr("Information"), do: () => this.info() },
      { label: tr("Check"), detail: tr("that all of it is correct"), do: () => this.check() },
      { label: tr("Backup…"), do: () => this.backup() },
      { label: tr("Compact…"), detail: tr("in a new file"), do: () => this.compact() },
      null,
      { label: tr("Dump…"), detail: "JSON", do: () => this.dump() },
      { label: tr("Load…"), disabled: readOnly, do: () => this.load() },
      null,
      { label: tr("Restore a backup…"), do: () => this.restore() },
      { label: tr("Convert an old file…"), do: () => this.convert() },
    ]);
  }
}

export const base = (path) => path.split(/[\\/]/).pop();
