// The grid of records. It only has some of them, those around the ones on the screen,
// and reads more when it gets near the edge: that is why it can walk a table of any
// size. All the rows have the same height.
import { h } from "./dom.js";
import { tr } from "./api.js";

const rowHeight = 28; // as in style.css
const chunk = 150; // records in each call
const most = 750; // records kept

export const pageSize = chunk;

export class Grid {
  rows = []; // the records, and their elements
  els = [];
  columns = [];
  start = true; // there is nothing before the first one
  end = true;
  row = -1; // selected
  col = 0;
  widths = new Map(); // by the name of the field

  #reading = 0; // it grows with each new page, to leave the old readings
  #busy = null;
  #moving = Promise.resolve();

  // read(pos, backward, n) returns a page. The others are events: select(), open(),
  // menu(event), head(column, event), headMenu(column, event), problem(error).
  constructor(events) {
    this.on = events;
    this.head = h("div", { class: "grid-head", role: "row" });
    this.body = h("div", { class: "grid-body" });
    this.empty = h("p", { class: "nothing", hidden: true }, tr("There are no records."));
    this.el = h("div", { class: "grid", role: "grid", tabIndex: 0, onscroll: () => this.#scrolled(), onkeydown: (e) => this.#key(e) }, this.head, this.body, this.empty);
    this.body.addEventListener("mousedown", (e) => this.#point(e));
    this.body.addEventListener("dblclick", (e) => { if (e.target.closest(".row")) events.open(); });
    this.body.addEventListener("contextmenu", (e) => { if (this.#point(e)) { e.preventDefault(); events.menu(e); } });
  }

  get selected() { return this.rows[this.row]; }
  get column() { return this.columns[this.col]; }

  #point(e) {
    const el = e.target.closest(".row");
    if (!el) return false;
    const cell = e.target.closest(".cell");
    this.select(this.els.indexOf(el), cell ? [...el.children].indexOf(cell) : this.col, false);
    return true;
  }

  // set shows a page in place of what there was. The row at index sel is selected and
  // left offset pixels under the top; without one, the page is shown from its start or,
  // with atEnd, its end.
  set(page, { sel = -1, offset = 0, atEnd = false } = {}) {
    this.#reading++;
    this.#busy = null;
    const same = this.columns.length === page.columns.length && this.columns.every((c, i) => c.name === page.columns[i].name && c.time === page.columns[i].time);
    this.columns = page.columns;
    this.rows = page.rows;
    this.start = page.start;
    this.end = page.end;
    this.col = Math.min(this.col, this.columns.length - 1);
    this.row = -1;
    if (!same || !this.sized) this.#measure();
    this.els = this.rows.map((r) => this.#draw(r));
    this.body.replaceChildren(...this.els);
    this.empty.hidden = this.rows.length > 0;
    this.el.setAttribute("aria-colcount", this.columns.length);
    if (sel < 0 && this.rows.length) {
      sel = atEnd ? this.rows.length - 1 : 0;
      offset = atEnd ? this.#height() - rowHeight : 0;
    }
    this.el.scrollTop = sel * rowHeight - offset;
    this.select(sel, this.col);
  }

  // drawHead shows the names of the fields; mark(column) returns what goes after each.
  drawHead(mark) {
    this.head.replaceChildren(...this.columns.map((c, i) => {
      const grip = h("span", { class: "grip", onmousedown: (e) => this.#resize(e, c), onclick: (e) => e.stopPropagation() });
      return h("div", {
        class: "cell" + (isNumber(c) ? " number" : "") + (i === this.col ? " here" : ""), role: "columnheader", title: c.name + " · " + (c.time ? tr("date") : c.kind),
        onclick: (e) => { this.select(this.row, i); this.on.head(c, e); },
        oncontextmenu: (e) => { e.preventDefault(); this.select(this.row, i); this.on.headMenu(c, e); },
      }, h("span", { class: "name" }, c.name), mark(c), grip);
    }));
  }

  // offset is how far under the top the selected record is.
  get offset() { return this.row * rowHeight - this.el.scrollTop; }
  get firstVisible() { return this.rows[Math.max(0, Math.floor(this.el.scrollTop / rowHeight))]; }

  #height() { return Math.max(rowHeight, this.el.clientHeight - this.head.offsetHeight); }

  #measure() {
    const pen = document.createElement("canvas").getContext("2d");
    const style = getComputedStyle(this.el);
    pen.font = `${style.fontSize} ${style.fontFamily}`;
    this.sized = this.rows.length > 0;
    for (const [i, c] of this.columns.entries()) {
      if (this.widths.has(c.name) && this.widths.get(c.name).fixed) continue;
      let w = pen.measureText(c.name).width + 20;
      for (const r of this.rows) w = Math.max(w, pen.measureText(r.cells[i] ?? "NULL").width);
      this.widths.set(c.name, { px: Math.ceil(Math.max(56, Math.min(w + 26, 340))) });
    }
    this.#layout();
  }

  #layout() {
    const all = this.columns.map((c) => this.widths.get(c.name)?.px ?? 100);
    this.el.style.setProperty("--columns", all.map((w) => w + "px").join(" "));
    this.el.style.setProperty("--width", all.reduce((a, b) => a + b, 0) + "px");
  }

  #resize(e, c) {
    e.preventDefault();
    e.stopPropagation();
    const from = e.clientX, width = this.widths.get(c.name).px;
    const move = (e) => {
      this.widths.set(c.name, { px: Math.max(40, width + e.clientX - from), fixed: true });
      this.#layout();
    };
    addEventListener("mousemove", move);
    addEventListener("mouseup", () => removeEventListener("mousemove", move), { once: true });
  }

  #draw(r) {
    return h("div", { class: "row", role: "row" }, r.cells.map((v, i) => {
      const c = this.columns[i];
      const cls = "cell" + (v === null ? " null" : isNumber(c) ? " number" : c.kind === "bytes" ? " bytes" : "");
      return h("div", { class: cls, role: "gridcell" }, v ?? "NULL");
    }));
  }

  // select chooses a record and a field, and makes them visible.
  select(row, col = this.col, scroll = true) {
    this.els[this.row]?.classList.remove("selected");
    this.els[this.row]?.children[this.col]?.classList.remove("here");
    this.head.children[this.col]?.classList.remove("here");
    const other = this.rows[row] !== this.last;
    this.row = Math.min(row, this.rows.length - 1);
    this.col = Math.max(0, Math.min(col, this.columns.length - 1));
    this.last = this.selected;
    this.head.children[this.col]?.classList.add("here");
    const el = this.els[this.row];
    if (el) {
      el.classList.add("selected");
      const cell = el.children[this.col];
      cell?.classList.add("here");
      if (scroll) {
        const top = this.row * rowHeight, h = this.#height();
        if (top < this.el.scrollTop) this.el.scrollTop = top;
        else if (top + rowHeight > this.el.scrollTop + h) this.el.scrollTop = top + rowHeight - h;
        if (cell) {
          if (cell.offsetLeft < this.el.scrollLeft) this.el.scrollLeft = cell.offsetLeft;
          else if (cell.offsetLeft + cell.offsetWidth > this.el.scrollLeft + this.el.clientWidth) this.el.scrollLeft = Math.min(cell.offsetLeft, cell.offsetLeft + cell.offsetWidth - this.el.clientWidth);
        }
      }
    }
    if (other) this.on.select();
  }

  #scrolled() {
    const top = this.el.scrollTop, margin = 40 * rowHeight;
    if (!this.end && top + this.#height() > this.rows.length * rowHeight - margin) this.#more(false);
    else if (!this.start && top < margin) this.#more(true);
  }

  // more reads the records after the last one, or before the first one, and forgets
  // those of the other side if there are too many.
  #more(backward) {
    if (this.#busy) return this.#busy;
    const reading = this.#reading;
    const edge = backward ? this.rows[0] : this.rows.at(-1);
    if (!edge || (backward ? this.start : this.end)) return Promise.resolve();
    const done = this.on.read(edge.pos, backward, chunk).then((page) => {
      if (reading !== this.#reading) return;
      const els = page.rows.map((r) => this.#draw(r));
      const extra = Math.max(0, this.rows.length + els.length - most);
      const top = this.el.scrollTop;
      if (backward) {
        this.start = page.start;
        this.rows.unshift(...page.rows);
        this.els.unshift(...els);
        this.body.prepend(...els);
        if (this.row >= 0) this.row += els.length;
        for (const el of this.els.splice(this.els.length - extra, extra)) el.remove();
        this.rows.splice(this.rows.length - extra, extra);
        if (this.row >= this.rows.length) this.row = -1;
        if (extra) this.end = false;
        this.el.scrollTop = top + els.length * rowHeight;
      } else {
        this.end = page.end;
        this.rows.push(...page.rows);
        this.els.push(...els);
        this.body.append(...els);
        for (const el of this.els.splice(0, extra)) el.remove();
        this.rows.splice(0, extra);
        this.row = this.row >= extra ? this.row - extra : -1;
        if (extra) {
          this.start = false;
          this.el.scrollTop = top - extra * rowHeight;
        }
      }
    }).catch((e) => { if (reading === this.#reading) this.on.problem(e); })
      .finally(() => { if (this.#busy === done) this.#busy = null; });
    return this.#busy = done;
  }

  // move selects the record n places away. A key that is held goes faster than the
  // readings: each move waits for the one before.
  move(n) {
    return this.#moving = this.#moving.then(() => this.#move(n));
  }

  async #move(n) {
    let from = this.row;
    if (from < 0) from = Math.floor(this.el.scrollTop / rowHeight) - Math.sign(n);
    let to = from + n;
    const row = this.rows[from];
    if (to < 0 && !this.start || to >= this.rows.length && !this.end) {
      const reading = this.#reading;
      await this.#more(n < 0);
      if (reading !== this.#reading) return;
      from = row ? this.rows.indexOf(row) : from;
      to = from + n;
    }
    this.select(Math.max(0, Math.min(to, this.rows.length - 1)));
  }

  #key(e) {
    if (e.target !== this.el || e.ctrlKey || e.metaKey || e.altKey) return;
    const page = Math.max(1, Math.floor(this.#height() / rowHeight) - 1);
    const action = {
      ArrowUp: () => this.move(-1), ArrowDown: () => this.move(1), PageUp: () => this.move(-page), PageDown: () => this.move(page),
      ArrowLeft: () => this.select(this.row, this.col - 1), ArrowRight: () => this.select(this.row, this.col + 1),
      Home: () => this.on.edge(false), End: () => this.on.edge(true), Enter: () => this.on.open(),
    }[e.key];
    if (action) {
      e.preventDefault();
      action();
    }
  }
}

export const isNumber = (c) => !c.time && ["int64", "uint64", "float64"].includes(c.kind);
