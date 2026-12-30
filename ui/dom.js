// Small pieces of the page.

// h makes an element. The properties that begin with "on" are events.
export function h(tag, props = {}, ...children) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (v === undefined || v === null || v === false) continue;
    if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
    else if (k in el && k !== "list" && k !== "style" && typeof v !== "string") el[k] = v;
    else if (k === "value") el.value = v;
    else el.setAttribute(k, v === true ? "" : v);
  }
  el.append(...children.flat(Infinity).filter((c) => c !== undefined && c !== null && c !== false));
  return el;
}

const shapes = {
  add: "M8 3v10M3 8h10",
  edit: "M3 13l.6-2.8L10.8 3l2.2 2.2-7.2 7.2L3 13z",
  copy: "M6 6h7v7H6zM10 6V3H3v7h3",
  delete: "M3 4.5h10M6.5 4.5V3h3v1.5M4.5 4.5l.6 8.5h5.8l.6-8.5",
  filter: "M2.5 3.5h11L9.5 8.5v4l-3-1.5V8.5z",
  up: "M8 13V3M4 7l4-4 4 4",
  down: "M8 3v10M4 9l4 4 4-4",
  back: "M13 8H3M7 4L3 8l4 4",
  reload: "M13 8a5 5 0 1 1-1.6-3.7M13 2.5v3h-3",
  panel: "M2.5 3.5h11v9h-11zM9.5 3.5v9",
  more: "M3.5 8h.01M8 8h.01M12.5 8h.01",
  close: "M4 4l8 8M12 4l-8 8",
  open: "M2.5 12.5v-9h4l1.5 1.5h5.5v7.5z",
  file: "M4 2.5h5l3 3v8H4zM9 2.5v3h3",
  convert: "M3 6h9M9.5 3.5L12 6M13 10H4M6.5 12.5L4 10",
  dump: "M8 2.5v7M5 6.5l3 3 3-3M3 13h10",
  load: "M8 9.5v-7M5 5.5l3-3 3 3M3 13h10",
  assistant: "M2.5 3h11v8h-6l-3 2.5V11h-2zM5.5 6h5M5.5 8.2h3",
  send: "M3 8h10M9 4l4 4-4 4",
  stop: "M4.5 4.5h7v7h-7z",
  theme: "M13 9.6A5.5 5.5 0 1 1 6.4 3a4.4 4.4 0 0 0 6.6 6.6z",
  save: "M8 2.5v7M5 6.5l3 3 3-3M3 13h10",
  restore: "M3 8a5 5 0 1 0 1.6-3.7M3 2.5v3h3M8 5.5V8l2 1.5",
};

export function icon(name) {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("viewBox", "0 0 16 16");
  svg.setAttribute("class", "icon" + (name === "more" ? " dots" : ""));
  svg.setAttribute("aria-hidden", "true");
  const path = document.createElementNS("http://www.w3.org/2000/svg", "path");
  path.setAttribute("d", shapes[name]);
  svg.append(path);
  return svg;
}

// button makes a button with an icon, a text or both. Without a text, title is also
// its name.
export function button(shape, text, onclick, props = {}) {
  return h("button", { type: "button", onclick, "aria-label": text ? undefined : props.title, ...props }, shape && icon(shape), text);
}

// toast tells something for a moment, or an error until the next one or a click.
let shown;
export function toast(text, failed = false) {
  clearTimeout(shown?.timer);
  shown?.el.remove();
  const el = h("div", { class: "toast" + (failed ? " failed" : ""), role: failed ? "alert" : "status", onclick: () => el.remove() }, text);
  // A popover is over the dialogs too.
  el.popover = "manual";
  document.body.append(el);
  el.showPopover();
  shown = { el, timer: failed ? 0 : setTimeout(() => el.remove(), 3500) };
}

// fail shows an error, unless it is that the user has stopped something.
export function fail(err) {
  console.error(err);
  toast(err.message, err.code !== "stopped");
}

// menu shows some items next to an element, or where the mouse is. Each one is null
// for a line, or has a label, perhaps a detail, and what it does. Those with checked are
// to choose one of them.
export function menu(at, items) {
  document.querySelector(".menu")?.remove();
  const before = document.activeElement;
  const close = () => { if (el.isConnected) { el.remove(); before?.focus(); } };
  const el = h("div", { class: "menu", role: "menu", tabIndex: -1 }, items.filter((i) => i !== false).map((i) => i === null ? h("hr") :
    h("button", { type: "button", role: i.checked === undefined ? "menuitem" : "menuitemradio", "aria-checked": i.checked === undefined ? undefined : String(i.checked), class: i.danger && "danger", disabled: !!i.disabled, onclick: () => { close(); i.do(); } },
      h("span", {}, i.label), i.detail && h("small", {}, i.detail), i.checked && h("span", { "aria-hidden": "true" }, "✓"))));
  el.popover = "auto";
  el.addEventListener("toggle", (e) => { if (e.newState === "closed") close(); });
  el.addEventListener("keydown", (e) => {
    const all = [...el.querySelectorAll("button:enabled")], i = all.indexOf(document.activeElement);
    const to = { ArrowDown: i + 1, ArrowUp: i < 0 ? all.length - 1 : i - 1, Home: 0, End: all.length - 1 }[e.key];
    if (to === undefined) return;
    e.preventDefault();
    e.stopPropagation();
    all[(to + all.length) % all.length]?.focus();
  });
  document.body.append(el);
  el.showPopover();
  let x = at.clientX, y = at.clientY;
  if (at instanceof Element) {
    const r = at.getBoundingClientRect();
    [x, y] = [r.left, r.bottom + 4];
  }
  const r = el.getBoundingClientRect();
  el.style.left = Math.max(4, Math.min(x, innerWidth - r.width - 4)) + "px";
  el.style.top = Math.max(4, Math.min(y, innerHeight - r.height - 4)) + "px";
  el.focus();
}

export function bytes(n) {
  if (n < 1024) return n + " B";
  for (const unit of ["KB", "MB", "GB", "TB"]) {
    n /= 1024;
    if (n < 1024 || unit === "TB") return n.toFixed(1) + " " + unit;
  }
}
