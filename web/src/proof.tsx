import { useApi, type User } from "./api";
import { Input } from "./ui";

export type Proof = { current: string; code: string };
export const unproven: Proof = { current: "", code: "" };

// Asks people to show it's really them before something that could give away every saved key.
export function ProofFields({ value, onChange, fields = {}, autoFocus }: { value: Proof; onChange: (v: Proof) => void; fields?: Record<string, string>; autoFocus?: boolean }) {
  const { data: me } = useApi<User>("/api/me");
  return (
    <>
      <Input label="Your current password" type="password" autoComplete="current-password" value={value.current} onChange={(current) => onChange({ ...value, current })} error={fields.current} help="The one you sign in to Cachearr with." autoFocus={autoFocus} />
      {me?.twoFactor && <Input label="Code or recovery key" autoComplete="one-time-code" value={value.code} onChange={(code) => onChange({ ...value, code })} error={fields.code} help="From your authenticator app, or one of your recovery keys." />}
    </>
  );
}
