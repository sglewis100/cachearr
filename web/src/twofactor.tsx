import { useState } from "react";
import { api, type User } from "./api";
import { Dialog, Input, Problem, useAction } from "./ui";

type Step = "start" | "scan" | "keys" | "renew" | "stop";

export function TwoFactor({ me, onMe }: { me: User; onMe: (u: User) => void }) {
  const [step, setStep] = useState<Step>();
  const left = me.recoveryKeysLeft;
  const refresh = async () => onMe(await api<User>("GET", "/api/me"));
  return (
    <section>
      <h2>Two-step sign-in</h2>
      {me.twoFactor ? (
        <>
          <p>On. Signing in needs your password and a code from your authenticator app.</p>
          <p className={left <= 3 ? "problem" : "muted"}>{left === 0 ? "You have no recovery keys left. Get new ones now, or you could be locked out." : `${left} of 10 recovery keys left.${left <= 3 ? " Get new ones soon." : ""}`}</p>
          <div className="buttons"><button onClick={() => setStep("renew")}>Get new recovery keys</button><button onClick={() => setStep("stop")}>Turn off</button></div>
        </>
      ) : (
        <>
          <p className="muted">Add a code from an authenticator app, so your password alone isn't enough to sign in.</p>
          <button onClick={() => setStep("start")}>Turn on two-step sign-in</button>
        </>
      )}
      {step && <Steps me={me} step={step} setStep={setStep} onDone={() => { setStep(undefined); void refresh().catch(() => {}); }} />}
    </section>
  );
}

function Steps({ me, step, setStep, onDone }: { me: User; step: Step; setStep: (s: Step) => void; onDone: () => void }) {
  const [current, setCurrent] = useState("");
  const [code, setCode] = useState("");
  const [setup, setSetup] = useState<{ secret: string; qr: string }>();
  const [keys, setKeys] = useState<string[]>([]);
  const act = useAction();
  const password = <Input label="Current password" type="password" autoComplete="current-password" value={current} onChange={setCurrent} error={act.fields.current} autoFocus />;
  const codeBox = (help?: string) => <Input label={help ? "Code or recovery key" : "Code from the app"} value={code} onChange={setCode} autoComplete="one-time-code" error={act.fields.code} help={help} autoFocus={!help} />;
  const problem = act.error && <Problem>{act.error}</Problem>;
  const cancel = <button type="button" onClick={onDone}>Cancel</button>;
  const showKeys = (r: { keys: string[] }) => { setKeys(r.keys); setCurrent(""); setCode(""); setStep("keys"); };

  if (step === "start")
    return (
      <Dialog key={step} title="Turn on two-step sign-in" onClose={onDone}>
        <form onSubmit={act.submit(async () => { setSetup(await api("POST", "/api/me/two-factor", { current })); setCurrent(""); setStep("scan"); })}>
          <p>You'll need an authenticator app, such as 1Password, Google Authenticator or Aegis.</p>
          {password}{problem}
          <div className="buttons"><button type="submit" className="primary" disabled={act.busy}>Continue</button>{cancel}</div>
        </form>
      </Dialog>
    );
  if (step === "scan" && setup)
    return (
      <Dialog key={step} title="Add Cachearr to your app" onClose={onDone}>
        <form onSubmit={act.submit(async () => showKeys(await api("POST", "/api/me/two-factor/confirm", { code })))}>
          <p>Scan this with your authenticator app, then enter the code it shows.</p>
          <img className="qr" src={setup.qr} alt="QR code for your authenticator app" />
          <p className="help">Can't scan it? Enter this setup key instead:<br /><code>{setup.secret.match(/.{1,4}/g)!.join(" ")}</code></p>
          {codeBox()}{problem}
          <div className="buttons"><button type="submit" className="primary" disabled={act.busy}>Turn on</button>{cancel}</div>
        </form>
      </Dialog>
    );
  if (step === "keys") return <Keys name={me.username} keys={keys} onDone={onDone} />;
  const stop = step === "stop";
  return (
    <Dialog key={step} title={stop ? "Turn off two-step sign-in?" : "Get new recovery keys"} onClose={onDone}>
      <form onSubmit={act.submit(async () => {
        if (stop) { await api("DELETE", "/api/me/two-factor", { current, code }); onDone(); }
        else showKeys(await api("POST", "/api/me/two-factor/keys", { current, code }));
      })}>
        <p>{stop ? "Your password alone will be enough to sign in, and your recovery keys will stop working." : "Your old recovery keys will stop working."}</p>
        {password}{codeBox("From your authenticator app, or one of your recovery keys.")}{problem}
        <div className="buttons"><button type="submit" className={stop ? "danger" : "primary"} disabled={act.busy}>{stop ? "Turn off" : "Get new keys"}</button>{cancel}</div>
      </form>
    </Dialog>
  );
}

function Keys({ name, keys, onDone }: { name: string; keys: string[]; onDone: () => void }) {
  const [saved, setSaved] = useState(false);
  const [note, setNote] = useState("");
  const text = `Cachearr recovery keys for ${name}\nEach key works once.\n\n${keys.join("\n")}\n`;
  const download = () => {
    const url = URL.createObjectURL(new Blob([text], { type: "text/plain" }));
    Object.assign(document.createElement("a"), { href: url, download: "cachearr-recovery-keys.txt" }).click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  };
  // Browsers allow copying only on HTTPS or localhost, so the button appears only where it works.
  const copy = async () => { try { await navigator.clipboard.writeText(text); setNote("Copied."); } catch { setNote("Couldn't copy. Select the keys instead."); } };
  return (
    <Dialog title="Save your recovery keys" onClose={() => { if (saved) onDone(); else setNote("Save the keys first, then tick the box."); }}>
      <p>If you lose your authenticator app, use one of these instead of a code. Each works once. <strong>You won't see them again.</strong></p>
      <ol className="keys">{keys.map((k) => <li key={k}><code>{k}</code></li>)}</ol>
      <div className="buttons"><button onClick={download}>Download</button>{window.isSecureContext && <button onClick={copy}>Copy</button>}</div>
      <p className="muted" role="status">{note}</p>
      <label className="check"><input type="checkbox" checked={saved} onChange={(e) => setSaved(e.target.checked)} />I've saved these keys somewhere safe</label>
      <div className="buttons"><button className="primary" disabled={!saved} onClick={onDone}>Done</button></div>
    </Dialog>
  );
}
