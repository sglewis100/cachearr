import { useState } from "react";
import { api, useApi, type User } from "./api";
import { has } from "./filter";
import type { ReachView } from "./visitors";
import { CodeBlock } from "./instructions";
import { Choice, Confirm, Dialog, follow, Input, moment, Problem, useAction } from "./ui";

type Key = { id: string; name: string; start: string; write: boolean; createdAt: number; usedAt: number };
const can = (write: boolean) => (write ? "Read and write" : "Read only");
const forClaude = (key: string) => `claude mcp add --transport http cachearr ${location.origin}/mcp --header "Authorization: Bearer ${key}"`;

// What someone should know before they set up an app that can't connect, or not from everywhere.
const Where = ({ what, now }: { what: string; now?: ReachView["api"] }) => !now || now === "everywhere" ? null : now === "off"
  ? <p className="note warning"><strong>{what} is turned off.</strong> An admin can turn it on in Settings, under Users.</p>
  : <p className="help">{what} only answers on your local network. An admin can change that in Settings, under Users.</p>;

export function Keys({ me, go }: { me: User; go: (p: string) => void }) {
  const { data, error, reload } = useApi<Key[]>("/api/me/keys");
  const reach = useApi<{ reach: ReachView }>("/api/guide").data?.reach;
  const [making, setMaking] = useState(false);
  const [removing, setRemoving] = useState<Key>();
  return (
    <section>
      <h2>API Keys</h2>
      <p className="muted">A key lets another app use Cachearr as you: a script, a dashboard, or an AI app. It never allows more than your own account does. The <a href="/profile/api" onClick={follow("/profile/api", go)}>API guide</a> shows how.</p>
      {reach?.api === "off" && reach.mcp === "off" ? <p className="note warning"><strong>Keys don't work right now.</strong> The API and the MCP server are both turned off. An admin can turn them on in Settings, under Users.</p> : null}
      {error && <Problem>{error}</Problem>}
      {!!data?.length && <ul className="rows">{data.map((k) => (
        <li key={k.id}><span><strong>{k.name}</strong><br /><span className="muted">{can(k.write)}. Starts with <code>{k.start}</code>. {k.usedAt ? `Last used ${moment(k.usedAt)}.` : `Made ${moment(k.createdAt)}, not used yet.`}</span></span><button aria-label={`Delete the key ${k.name}`} onClick={() => setRemoving(k)}>Delete</button></li>
      ))}</ul>}
      <button onClick={() => setMaking(true)}>Make an API key</button>
      {making && <MakeKey me={me} mcp={reach?.mcp} onClose={() => { setMaking(false); void reload(); }} />}
      {removing && <Confirm title={`Delete the key ${removing.name}?`} text="Apps that use it stop working at once. This can't be undone, but you can make a new key." action="Delete key" onConfirm={async () => { await api("DELETE", `/api/me/keys/${removing.id}`); await reload(); }} onClose={() => setRemoving(undefined)} />}
    </section>
  );
}

function MakeKey({ me, mcp, onClose }: { me: User; mcp?: ReachView["mcp"]; onClose: () => void }) {
  const [name, setName] = useState("");
  const [write, setWrite] = useState("no");
  const [text, setText] = useState("");
  const act = useAction();
  if (text)
    return (
      <Dialog key="done" wide title="Copy your new key" onClose={onClose}>
        <p>Paste it into the app that will use it. <strong>You won't see it again.</strong> If you lose it, delete it and make another.</p>
        <CodeBlock label="API key" text={text} />
        <details className="after"><summary>Using it with Claude Code</summary><Where what="The MCP server" now={mcp} /><p>Run this in a terminal on the computer that has Claude Code:</p><CodeBlock label="Command" text={forClaude(text)} /></details>
        <div className="buttons after"><button className="primary" onClick={onClose}>Done</button></div>
      </Dialog>
    );
  return (
    <Dialog key="make" title="Make an API key" onClose={onClose}>
      <form onSubmit={act.submit(async (d) => setText((await api<{ text: string }>("POST", "/api/me/keys", { name, write: write === "yes", current: d.get("current-password"), code: d.get("code") ?? "" })).text))}>
        <Input label="Name" value={name} onChange={setName} error={act.fields.name} help="Name it after the app that will use it." autoFocus />
        <Choice label="What it can do" value={write} onChange={setWrite} options={[{ value: "no", label: "Read only: it can look, and changes nothing" }, { value: "yes", label: "Read and write: it can also make changes" }]} />
        {write === "yes" && <p className="help">With this key an app can add and remove titles, start searches and handle requests, as far as your account may. It can't touch passwords, users, services or settings.</p>}
        <Input label="Your current password" name="current-password" type="password" autoComplete="current-password" error={act.fields.current} />
        {me.twoFactor && <Input label="Code or recovery key" name="code" autoComplete="one-time-code" error={act.fields.code} help="From your authenticator app, or one of your recovery keys." />}
        {act.error && <Problem>{act.error}</Problem>}
        <div className="buttons"><button type="submit" className="primary" disabled={act.busy}>{act.busy ? "Making…" : "Make key"}</button><button type="button" onClick={onClose}>Cancel</button></div>
      </form>
    </Dialog>
  );
}

type Param = { name: string; type: string; must: boolean; say: string };
type Call = { method: string; path: string; group: string; say: string; reads: boolean; query?: Param[]; body?: Param[]; gives?: string };
type Tool = { name: string; say: string; reads: boolean };

const Params = ({ title, list }: { title: string; list?: Param[] }) => !list?.length ? null : (
  <><h4>{title}</h4><ul className="rows">{list.map((p) => <li key={p.name}><span><code>{p.name}</code> <span className="muted">{p.type}{!p.must && ", optional"}</span><br />{p.say}</span></li>)}</ul></>
);

const sample = (p: Param) => (p.type === "number" ? 1 : p.type === "yes/no" ? true : p.type === "list" ? [] : "…");
// A command that makes the call, with only what it needs.
export function command(c: Call, origin: string) {
  const query = (c.query ?? []).filter((p) => p.must).map((p) => `${p.name}=${p.type === "number" ? 1 : p.say.includes("2026-") ? "2026-12-29" : "TITLE"}`).join("&");
  const body = (c.body ?? []).filter((p) => p.must);
  return [`curl${c.method === "GET" ? "" : ` -X ${c.method}`} -H "Authorization: Bearer YOUR_KEY"`, c.body && `-d '${JSON.stringify(Object.fromEntries(body.map((p) => [p.name, sample(p)])))}'`, `"${origin}${c.path.replace("{id}", "ID").replace("{find}", "SEARCH_ID").replace("{kind}/{tmdb}", "movies/10378")}${query && `?${query}`}"`].filter(Boolean).join(" ");
}

// What this person's keys can do. docs/api.md says the same for everyone.
export function ApiGuide({ go }: { go: (p: string) => void }) {
  const { data, error } = useApi<{ calls: Call[]; tools: Tool[]; reach: ReachView }>("/api/guide");
  const [text, setText] = useState("");
  const calls = data?.calls.filter((c) => has(`${c.method} ${c.path} ${c.say} ${c.group}`, text)) ?? [];
  return (
    <>
      <header className="head"><div><h1>API Guide</h1><p>Use Cachearr from other apps. This page shows what a key of yours can do.</p></div><button onClick={() => go("/profile/security")}>Back to My Profile</button></header>
      <section>
        <h2>First Steps</h2>
        <Where what="The API" now={data?.reach.api} />
        <ol className="bullets steps">
          <li>Make an API key in <a href="/profile/security" onClick={follow("/profile/security", go)}>My Profile</a>. A read-only key can look at things and never changes any.</li>
          <li>Send it with every call, in a header, as below. Never put it in an address, since those end up in logs.</li>
          <li>Answers are JSON. Times are seconds since 1970, and days look like 2026-12-29.</li>
        </ol>
        <CodeBlock label="Try it: what's missing from your library" text={`curl -H "Authorization: Bearer YOUR_KEY" ${location.origin}/api/wanted`} />
        <details><summary>When something goes wrong</summary><p>The answer has a sentence that says why, and one of these codes:</p><ul className="rows">
          {[["400", "The call couldn't be read. A name may be misspelled."], ["401", "The key is missing or doesn't work."], ["403", "The key can only read, your role doesn't allow this, or an admin doesn't let apps connect from there. The answer says which."], ["404", "There's no such movie, show or request."], ["409", "It can't be done right now. The answer says why."], ["422", "A value isn't right. The answer says which."], ["429", "Too many wrong keys. Wait a little."]].map(([n, say]) => <li key={n}><span><strong>{n}</strong> {say}</span></li>)}
        </ul></details>
      </section>
      <section>
        <h2>AI Apps</h2>
        <Where what="The MCP server" now={data?.reach.mcp} />
        <p>Cachearr has an MCP server, which AI apps can use to answer questions such as “what's missing from my library?” or to add a show for you. There's nothing to install. The app has to be able to reach this address:</p>
        <CodeBlock label="Address of the MCP server" text={`${location.origin}/mcp`} />
        <details><summary>Claude Code</summary><p>Run this in a terminal, with your key:</p><CodeBlock label="Command" text={forClaude("YOUR_KEY")} /></details>
        <details><summary>Other apps</summary><p>Many take this in their MCP settings:</p><CodeBlock label="JSON" text={JSON.stringify({ mcpServers: { cachearr: { type: "http", url: `${location.origin}/mcp`, headers: { Authorization: "Bearer YOUR_KEY" } } } }, null, 2)} /></details>
        {data && <details><summary>What it can do ({data.tools.length} tools)</summary><ul className="rows">{data.tools.map((t) => <li key={t.name}><span><code>{t.name}</code>{!t.reads && <span className="muted"> needs a read and write key</span>}<br />{t.say}</span></li>)}</ul></details>}
        <p className="help">Start with a read-only key. With a read and write key, keep the app's setting to ask you before it changes something.</p>
      </section>
      <section>
        <h2>Every Call</h2>
        {error && <Problem>{error}</Problem>}
        {data && <>
          <div className="narrow"><Input label="Search calls" type="search" value={text} onChange={setText} /></div>
          <p role="status" className="muted">{calls.length === data.calls.length ? `${calls.length} calls` : calls.length ? `${calls.length} of ${data.calls.length} calls` : "No calls match."}</p>
          {[...new Set(calls.map((c) => c.group))].map((g) => (
            <div key={g} className="calls"><h3>{g}</h3>{calls.filter((c) => c.group === g).map((c) => (
              <details key={c.method + c.path}><summary><code><strong>{c.method}</strong> {c.path}</code><span>{c.say}</span></summary>
                {!c.reads && <p className="muted">Needs a read and write key.</p>}
                {c.gives && <p>Gives: {c.gives.charAt(0).toLowerCase() + c.gives.slice(1)}</p>}
                <Params title="In the address" list={c.query} /><Params title="In the body" list={c.body} />
                <CodeBlock label="Example" text={command(c, location.origin)} />
              </details>))}</div>))}
        </>}
      </section>
    </>
  );
}
