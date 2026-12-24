// The assistant: a conversation with Claude Code about the data and the code for them.
import { api, copyText, tr } from "./api.js";
import { button, fail, h, icon, toast } from "./dom.js";
import { select } from "./form.js";
import { highlight } from "./highlight.js";
import { markdown } from "./markdown.js";

const pause = 80; // milliseconds between two drawings of an answer

export class Assistant {
  constructor(app) {
    this.app = app;
    this.busy = false;
    this.talk = h("div", { class: "talk", role: "log" });
    this.input = h("textarea", { rows: 3, "aria-label": tr("Question"), placeholder: tr("Ask about the data, or for Go code"),
      onkeydown: (e) => { if (e.key === "Enter" && !e.shiftKey && !e.isComposing) { e.preventDefault(); this.#ask(); } } });
    this.send = button("send", tr("Ask"), () => this.#ask(), { class: "primary", title: tr("Ask") + " (Enter)" });
    this.stop = button("stop", tr("Stop"), () => { this.stop.disabled = true; api.StopAnswer().catch(fail); }, { hidden: true });
    this.model = select("", [["", tr("Usual model")], ["opus", "Opus"], ["sonnet", "Sonnet"], ["haiku", "Haiku"]], { "aria-label": tr("Model"), title: tr("The larger models use up more of the limits of the plan") });
    this.plan = h("small");
    this.form = h("div", { class: "ask" }, this.input, h("div", {}, this.model.el, this.plan, h("span", { class: "gap" }), this.stop, this.send));
    this.tools = button("add", tr("New conversation"), () => this.#forget());
    this.el = h("section", { class: "assistant" }, this.talk, this.form);
  }

  async load() {
    if (!this.ready) this.#check(); // without waiting: it takes a moment
    this.input.focus();
  }

  async reload() { if (!this.ready) await this.#check(); }

  // check looks whether Claude Code can be used.
  async #check() {
    this.form.hidden = this.tools.hidden = true;
    this.talk.replaceChildren(h("p", { class: "waiting" }, h("span", { class: "spinner" }), tr("Looking for Claude Code…")));
    let state;
    try {
      state = await api.Assistant();
    } catch (e) {
      return this.#help(tr("The assistant cannot be used"), e.message);
    }
    if (!state.path) {
      return this.#help(tr("Claude Code is not installed"),
        tr("The assistant works with Claude Code, the program of Anthropic, and with your subscription to Claude. Install it as claude.com/claude-code says, and sign in to it."));
    }
    if (!state.loggedIn) return this.#login(state.path);
    this.ready = true;
    this.path = state.path;
    this.plan.textContent = state.plan ? tr("Subscription: %s", state.plan) : tr("Without a subscription: this account pays for what it uses");
    this.plan.classList.toggle("problem", !state.plan);
    this.#begin();
  }

  #login(path) {
    this.ready = false;
    this.#help(tr("You have to sign in to Claude Code"), tr("Open a terminal, run this and sign in with your account of Claude:"), `"${path}" auth login`);
  }

  #help(title, text, command) {
    this.form.hidden = this.tools.hidden = true;
    this.talk.replaceChildren(h("div", { class: "begin" }, h("h2", {}, title), h("p", {}, text),
      command && this.#code("", command), button("reload", tr("Check again"), () => this.#check())));
  }

  // begin shows an empty conversation.
  #begin() {
    this.form.hidden = false;
    this.tools.hidden = true;
    const example = (text) => h("button", { type: "button", onclick: () => { this.input.value = text; this.input.focus(); } }, text);
    this.talk.replaceChildren(h("div", { class: "begin" },
      h("h2", {}, tr("What do you want to know?")),
      h("p", {}, tr("The assistant is Claude. It reads the tables that it needs to answer, and it cannot change anything.")),
      h("p", { class: "notice" }, tr("The records that it reads are sent to Anthropic, and Claude Code keeps the conversation in this computer. Do not use it with data that must not leave here.")),
      h("div", { class: "examples" },
        example(tr("What is there in this database, and how are the tables related?")),
        example(tr("Which are the last records of each table?")),
        example(tr("Write the Go structs of all the tables")),
        example(tr("Write a Go program that exports a table to CSV")))));
    this.input.focus();
  }

  async #forget() {
    try {
      await api.ForgetChat();
      while (this.busy) await new Promise((done) => setTimeout(done, 20));
      this.#begin();
    } catch (e) { fail(e); }
  }

  async #ask() {
    const text = this.input.value.trim();
    if (!text || this.busy || !this.ready) return;
    try {
      await api.Ask(text, this.model.value);
    } catch (e) { return fail(e); }
    if (this.tools.hidden) this.talk.replaceChildren();
    this.tools.hidden = false;
    this.input.value = "";
    this.busy = this.send.disabled = true;
    this.stop.hidden = this.stop.disabled = false;
    const answer = h("div", { class: "answer" });
    const waiting = h("p", { class: "waiting" }, h("span", { class: "spinner" }), tr("Thinking…"));
    this.talk.append(h("div", { class: "question" }, text), answer, waiting);
    this.talk.scrollTop = this.talk.scrollHeight;
    try {
      await this.#follow(answer);
    } catch (e) {
      answer.append(h("p", { class: "problem", role: "alert" }, e.message));
      if (e.code === "login") this.#login(this.path);
    } finally {
      waiting.remove();
      this.busy = this.send.disabled = false;
      this.stop.hidden = true;
      this.#keepDown(() => {});
    }
  }

  // follow draws an answer while it comes.
  async #follow(el) {
    const drawn = [];
    for (let a = { version: -1 }; !a.done;) {
      a = await api.Answer(a.version);
      this.#keepDown(() => a.parts.forEach((p, i) => {
        if (drawn[i]?.text === p.text) return;
        const part = p.kind === "text" ? h("div", { class: "text" }, markdown(p.text, (lang, code) => this.#code(lang, code))) : this.#look(p);
        if (drawn[i]) drawn[i].el.replaceWith(part);
        else el.append(part);
        drawn[i] = { el: part, text: p.text };
      }));
      if (a.error?.code === "stopped") el.append(h("p", { class: "nothing" }, tr("Stopped")));
      else if (a.error) throw Object.assign(new Error(a.error.message), { code: a.error.code });
      if (!a.done) await new Promise((done) => setTimeout(done, pause));
    }
  }

  // keepDown draws something and stays at the end, unless the user has gone up to read.
  #keepDown(draw) {
    const down = this.talk.scrollHeight - this.talk.scrollTop - this.talk.clientHeight < 40;
    draw();
    if (down) this.talk.scrollTop = this.talk.scrollHeight;
  }

  // look is something that the assistant has looked at, with what it asked for.
  #look(p) {
    const what = { query: () => tr("It has read %s", p.text), schema: () => tr("It has looked at the structure"), goisam_guide: () => tr("It has read the guide of goisam: %s", p.text) }[p.kind];
    return h("details", { class: "look" }, h("summary", {}, what ? what() : p.kind), h("pre", {}, p.detail));
  }

  #code(lang, code) {
    return h("figure", { class: "code" },
      h("figcaption", {}, h("small", {}, lang), h("span", { class: "gap" }),
        button("copy", tr("Copy"), async () => { try { await copyText(code); toast(tr("Copied")); } catch (e) { fail(e); } }, { class: "plain" }),
        lang && button("save", tr("Save…"), () => this.#save(code), { class: "plain" })),
      h("pre", {}, h("code", {}, /^go(lang)?$/i.test(lang) ? highlight(code) : code)));
  }

  async #save(code) {
    try {
      const path = await api.Choose("save", tr("Save the code"), "");
      if (!path) return;
      await api.SaveCode(path, code + "\n");
      toast(tr("Saved in %s", path));
    } catch (e) { fail(e); }
  }
}
