// The colours of the Go code.
import { h } from "./dom.js";

const words = (text) => new Set(text.split(" "));
const keywords = words("break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var");
const types = words("any bool byte comparable complex64 complex128 error float32 float64 int int8 int16 int32 int64 rune string uint uint8 uint16 uint32 uint64 uintptr");
const constants = words("true false nil iota");

// What is not closed yet, because it is still being written, goes on to the end.
const token = new RegExp([
  /(?<comment>\/\/[^\n]*|\/\*[^]*?(?:\*\/|$))/,
  /(?<string>`[^`]*(?:`|$)|"(?:\\.|[^"\\\n])*"?|'(?:\\.|[^'\\\n])*'?)/,
  /(?<number>0[xX][\da-fA-F_]+|0[bBoO][0-7_]+|(?:\d[\d_]*\.?[\d_]*|\.\d[\d_]*)(?:[eE][+-]?\d+)?i?)/,
  /(?<name>[\p{L}_][\p{L}\p{N}_]*)/,
].map((r) => r.source).join("|"), "gu");

// highlight returns the pieces of some Go code: texts, and elements with a class.
export function highlight(code) {
  const out = [];
  let end = 0;
  for (const m of code.matchAll(token)) {
    const { comment, string, number, name } = m.groups;
    const kind = comment ? "comment" : string ? "string" : number ? "number" :
      keywords.has(name) ? "keyword" : types.has(name) ? "type" : constants.has(name) ? "number" :
      code[m.index + name.length] === "(" ? "func" : "";
    if (!kind) continue;
    out.push(code.slice(end, m.index), h("span", { class: "go-" + kind }, m[0]));
    end = m.index + m[0].length;
  }
  out.push(code.slice(end));
  return out;
}
