import { useState } from "react";
import { api, ApiError, useApi, type Role, type User } from "./api";
import { can } from "./movies";
import { Linking } from "./tracking";
import { Reach, TrustedProxies } from "./visitors";
import { person } from "./words";
import { Check, Choice, Confirm, Dialog, Input, Problem, useAction } from "./ui";

const about: Record<string, string> = {
  admin: "Everything, including services, settings and users.",
  full: "Everything except services, settings and users.",
  limited: "Can view the library and request titles. Requests need approval.",
  readonly: "Can view the library only.",
};

export function Users({ me, path, go }: { me: User; path: string; go: (p: string) => void }) {
  const users = useApi<User[]>("/api/users", "users");
  const roles = useApi<Role[]>("/api/roles");
  const [open, setOpen] = useState<"new">();
  const [removing, setRemoving] = useState<User>();
  const id = path.slice("/settings/users/".length), chosen = users.data?.find((u) => u.id === id); // /settings/users/ID opens that person's settings
  const close = () => { setOpen(undefined); if (id) go("/settings/users"); };
  const roleName = (id: string) => roles.data?.find((r) => r.id === id)?.name ?? id;
  return (
    <>
      <header className="head"><div><h2>Users</h2><p>Each role decides what someone can see and do.</p></div><button className="primary" disabled={!roles.data} onClick={() => setOpen("new")}>Add user</button></header>
      {(users.error || roles.error) && <Problem>{users.error || roles.error}</Problem>}
      <ul className="rows">
        {users.data?.map((u) => (
          <li key={u.id}>
            <div><strong>{person(u.username, u.name)}</strong>{u.id === me.id && <span className="muted"> (you)</span>}<br /><span className="muted">{roleName(u.role)}{u.twoFactor && ", two-step sign-in"}{u.disabled && ", turned off"}</span>{u.email && <><br /><span className="muted">{u.email}</span></>}</div>
            <div className="buttons"><button disabled={!roles.data} onClick={() => go(`/settings/users/${u.id}`)} aria-label={`Edit ${u.username}`}>Edit</button>{u.id !== me.id && <button onClick={() => setRemoving(u)} aria-label={`Remove ${u.username}`}>Remove</button>}</div>
          </li>
        ))}
      </ul>
      {id && users.data && !chosen && <Problem>This person's account no longer exists.</Problem>}
      {(open || chosen) && roles.data && <UserForm key={chosen?.id} user={chosen} self={chosen?.id === me.id} roles={roles.data} onClose={close} onSaved={() => { close(); void users.reload(); }} />}
      {removing && <Confirm title={`Remove ${removing.username}?`} text="They'll be signed out and won't be able to sign in again. Requests that are still waiting for approval are removed. Decided ones and their past activity stay in the history." action="Remove user"
        onConfirm={async () => { await api("DELETE", `/api/users/${removing.id}`); await users.reload(); }} onClose={() => setRemoving(undefined)} />}
      {users.data && <Linking users={users.data} />}
      {can(me, "system.manage") && <><Reach /><TrustedProxies /></>}
    </>
  );
}

function UserForm({ user, self, roles, onClose, onSaved }: { user?: User; self: boolean; roles: Role[]; onClose: () => void; onSaved: () => void }) {
  const [username, setUsername] = useState("");
  const [name, setName] = useState(user?.name ?? "");
  const [email, setEmail] = useState(user?.email ?? "");
  const [password, setPassword] = useState("");
  const [role, setRole] = useState(user?.role ?? "limited");
  const [active, setActive] = useState(!user?.disabled);
  const [reset, setReset] = useState(false);
  const start = user?.requestLimit ?? -1;
  const [allowed, setAllowed] = useState(start < 0 ? "usual" : start ? "own" : "any");
  const [limit, setLimit] = useState(start > 0 ? String(start) : "");
  const [auto, setAuto] = useState(user?.autoApprove ?? false);
  const asks = roles.find((r) => r.id === role)?.permissions, limited = !!asks?.includes("requests.create") && !asks.includes("requests.auto_approve");
  const own = Math.trunc(Number(limit));
  const act = useAction();
  const save = async () => {
    if (limited && allowed === "own" && !(own >= 1 && own <= 1000)) throw new ApiError("", 422, { requestLimit: "Enter a number from 1 to 1000." });
    const requests = limited ? { requestLimit: allowed === "usual" ? -1 : allowed === "any" ? 0 : own, autoApprove: auto } : {};
    if (user) await api("PATCH", `/api/users/${user.id}`, { ...requests, name, email, role, disabled: !active, ...(password ? { password } : {}), ...(reset ? { resetTwoFactor: true } : {}) });
    else await api("POST", "/api/users", { ...requests, username, name, email, password, role });
    onSaved();
  };
  return (
    <Dialog title={user ? `Edit ${user.username}` : "Add a User"} onClose={onClose}>
      <form noValidate onSubmit={act.submit(save)}>
        {!user && <Input label="Username" most={50} value={username} onChange={setUsername} error={act.fields.username} autoFocus />}
        <Input label="Name" value={name} onChange={setName} error={act.fields.name} help="Optional. Shown with the username in the activity log." />
        <Input label="Email address" type="email" value={email} onChange={setEmail} error={act.fields.email} help="Optional. For notifications about their requests." />
        {!self && <Input label={user ? "New password" : "Password"} type="password" autoComplete="new-password" value={password} onChange={setPassword} error={act.fields.password}
          help={user ? "Leave blank to keep the current one. A new password signs them out everywhere." : "At least 10 characters."} />}
        <Choice label="Role" value={role} onChange={setRole} error={act.fields.role} options={roles.map((r) => ({ value: r.id, label: r.name }))} />
        <p className="help">{about[role]}</p>
        {limited && <>
          <Choice label="Requests a week" value={allowed} onChange={setAllowed} options={[{ value: "usual", label: "The usual number, from Settings" }, { value: "own", label: "A number of their own" }, { value: "any", label: "Any number" }]} />
          {allowed === "own" && <Input label="How many a week" type="number" value={limit} onChange={setLimit} error={act.fields.requestLimit} />}
          <Check label="Approve their requests automatically" checked={auto} onChange={setAuto} />
        </>}
        {user && !self && <Check label="Can sign in" checked={active} onChange={setActive} />}
        {user?.twoFactor && !self && <><Check label="Turn off two-step sign-in" checked={reset} onChange={setReset} /><p className="help">For someone who has lost their app and recovery keys. They'll be signed out, and can turn it on again.</p></>}
        {act.error && <Problem>{act.error}</Problem>}
        <div className="buttons"><button type="submit" className="primary" disabled={act.busy}>{user ? "Save" : "Add user"}</button><button type="button" onClick={onClose}>Cancel</button></div>
      </form>
    </Dialog>
  );
}
