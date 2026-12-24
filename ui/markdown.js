// The texts of the assistant, which are Markdown. They become elements and never HTML,
// because they can have what somebody wrote in a record. Links and images are only
// their text: nothing is loaded from outside.
import { h } from "./dom.js";

// markdown returns the elements of a text. code makes that of a block of code, from its
// language and its text; the last one can be still being written.
export function markdown(text, code) {
  const lines = text.replace(/\r\n?/g, "\n").split("\n"), out = [];
  for (let i = 0; i < lines.length;) {
    const line = lines[i];
    const fence = line.match(/^\s*(`{3,}|~{3,})\s*([^\s`]*)[^`]*$/);
    if (fence) {
      const body = [], end = new RegExp("^\\s*" + fence[1][0] + "{" + fence[1].length + ",}\\s*$");
      for (i++; i < lines.length && !end.test(lines[i]); i++) body.push(lines[i]);
      i++;
      const indent = line.match(/^\s*/)[0].length; // that of a list
      out.push(code(fence[2], body.map((l) => l.slice(Math.min(indent, l.match(/^\s*/)[0].length))).join("\n")));
      continue;
    }
    const title = line.match(/^(#{1,6})\s+(.*?)\s*#*$/);
    if (title) {
      out.push(h("h" + Math.min(6, title[1].length + 2), {}, inline(title[2])));
      i++;
    } else if (/^\s*([-*_])(\s*\1){2,}\s*$/.test(line)) {
      out.push(h("hr"));
      i++;
    } else if (line.includes("|") && /^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$/.test(lines[i + 1] ?? "") && lines[i + 1].includes("-")) {
      const right = cells(lines[i + 1]).map((c) => c.endsWith(":"));
      const row = (l, tag) => h("tr", {}, cells(l).map((c, n) => h(tag, { class: right[n] && "right" }, inline(c))));
      const body = [], head = row(line, "th");
      for (i += 2; i < lines.length && lines[i].includes("|"); i++) body.push(row(lines[i], "td"));
      out.push(h("div", { class: "scroll" }, h("table", {}, h("thead", {}, head), h("tbody", {}, body))));
    } else if (item(line)) {
      const start = i;
      for (i++; i < lines.length && (lines[i].trim() === "" ? item(lines[i + 1] ?? "") || /^\s{2,}\S/.test(lines[i + 1] ?? "") : item(lines[i]) || /^\s{2,}/.test(lines[i])); i++);
      out.push(list(lines.slice(start, i), code));
    } else if (/^\s*>/.test(line)) {
      const body = [];
      for (; i < lines.length && /^\s*>/.test(lines[i]); i++) body.push(lines[i].replace(/^\s*> ?/, ""));
      out.push(h("blockquote", {}, markdown(body.join("\n"), code)));
    } else if (line.trim() === "") {
      i++;
    } else {
      const body = [line];
      for (i++; i < lines.length && lines[i].trim() !== "" && !/^\s*(`{3,}|~{3,}|#{1,6}\s|>)/.test(lines[i]) && !item(lines[i]); i++) body.push(lines[i]);
      out.push(h("p", {}, inline(body.join("\n"))));
    }
  }
  return out;
}

const item = (line) => line.match(/^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$/);

// list makes a list, with what is more indented inside its items.
function list(lines, code) {
  const [, indent, mark] = item(lines[0]);
  const items = [];
  for (const line of lines) {
    const m = item(line);
    if (m && m[1].length <= indent.length + 1) items.push([m[3]]);
    else items.at(-1).push(line.slice(Math.min(line.match(/^\s*/)[0].length, indent.length + mark.length + 1)));
  }
  const ordered = /\d/.test(mark);
  return h(ordered ? "ol" : "ul", ordered ? { start: mark.slice(0, -1) } : {}, items.map((body) => {
    const parts = markdown(body.join("\n"), code);
    // The text of an item is not a paragraph.
    return h("li", {}, parts[0]?.tagName === "P" ? [[...parts[0].childNodes], parts.slice(1)] : parts);
  }));
}

function cells(line) {
  const parts = line.trim().replace(/^\|/, "").replace(/(^|[^\\])\|$/, "$1").match(/(\\.|`[^`]*`|[^|\\])*(\||$)/g) ?? [];
  if (parts.at(-1) === "" && parts.length > 1 && !parts.at(-2).endsWith("|")) parts.pop();
  return parts.map((p) => p.replace(/\|$/, "").replace(/\\\|/g, "|").trim());
}

const marks = /(`+)(.+?)\1(?!`)|\*\*(.+?)\*\*|__(.+?)__|(?<![\w*])\*(?!\s)([^*]+?)\*(?![\w*])|(?<!\w)_(?!\s)([^_]+?)_(?!\w)|!?\[([^\]]*)\]\(([^)\s]*)[^)]*\)|\\([\\`*_{}[\]()#+\-.!|>~])/s;

function inline(text) {
  const out = [];
  for (let m; (m = text.match(marks)); text = text.slice(m.index + m[0].length)) {
    out.push(text.slice(0, m.index));
    if (m[1]) out.push(h("code", {}, m[2].replace(/^ (.*) $/s, "$1")));
    else if (m[3] ?? m[4]) out.push(h("strong", {}, inline(m[3] ?? m[4])));
    else if (m[5] ?? m[6]) out.push(h("em", {}, inline(m[5] ?? m[6])));
    else if (m[8] !== undefined) out.push(m[7] === m[8] || !m[8] ? m[7] : m[7] + " (" + m[8] + ")");
    else out.push(m[9]);
  }
  out.push(text);
  return out;
}
