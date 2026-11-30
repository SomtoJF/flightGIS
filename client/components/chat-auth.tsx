import { useState, type FormEvent } from "react";
import { Eye, EyeOff } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { InputGroup, InputGroupAddon, InputGroupButton, InputGroupInput } from "@/components/ui/input-group";
import { submitCredentials } from "@/lib/auth";

function randomString(length: number, alphabet: string) {
  const bytes = new Uint8Array(32);
  const limit = 256 - (256 % alphabet.length);
  let value = "";

  while (value.length < length) {
    crypto.getRandomValues(bytes);
    for (const byte of bytes) {
      if (byte >= limit) continue;
      value += alphabet[byte % alphabet.length];
      if (value.length === length) break;
    }
  }
  return value;
}

export default function ChatAuth({ onLogin }: { onLogin: () => Promise<void> }) {
  const [mode, setMode] = useState<"login" | "signup">("login");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [showPassword, setShowPassword] = useState(false);
  const [isSubmitting, setIsSubmitting] = useState(false);
  const [error, setError] = useState("");
  const isSignup = mode === "signup";

  function generateCredentials() {
    setUsername(`gis-${randomString(5, "abcdefghijklmnopqrstuvwxyz0123456789")}`);
    setPassword(randomString(24, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_"));
    setShowPassword(true);
    setError("");
  }

  function switchMode() {
    setMode(isSignup ? "login" : "signup");
    setPassword("");
    setShowPassword(false);
    setError("");
  }

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError("");
    setIsSubmitting(true);
    const credentials = { username, password };
    let accountCreated = false;

    try {
      if (isSignup) {
        await submitCredentials("signup", credentials);
        accountCreated = true;
      }
      await submitCredentials("login", credentials);
      await onLogin();
    } catch (error) {
      if (accountCreated) {
        setMode("login");
        setShowPassword(false);
        setError("Account created. Try signing in again.");
      } else {
        setError(error instanceof Error ? error.message : "Could not submit credentials");
      }
    } finally {
      setIsSubmitting(false);
    }
  }

  return (
    <section className="grid flex-1 place-items-center px-4 py-16" aria-labelledby="chat-auth-title">
      <form className="grid w-full max-w-xs gap-4" onSubmit={handleSubmit}>
        <h1 id="chat-auth-title" className="text-xl font-semibold">
          {isSignup ? "Create an account" : "Sign in to chat"}
        </h1>
        <div className="grid gap-1.5">
          <label htmlFor="chat-username" className="text-sm font-medium">Username</label>
          <Input
            id="chat-username"
            name="username"
            autoComplete="username"
            autoCapitalize="none"
            spellCheck={false}
            required
            value={username}
            disabled={isSubmitting}
            onChange={(event) => setUsername(event.target.value)}
          />
        </div>
        <div className="grid gap-1.5">
          <label htmlFor="chat-password" className="text-sm font-medium">Password</label>
          <InputGroup>
            <InputGroupInput
              id="chat-password"
              name="password"
              type={showPassword ? "text" : "password"}
              autoComplete={isSignup ? "new-password" : "current-password"}
              autoCapitalize="none"
              spellCheck={false}
              required
              value={password}
              disabled={isSubmitting}
              onChange={(event) => setPassword(event.target.value)}
            />
            <InputGroupAddon align="inline-end">
              <InputGroupButton
                size="icon-xs"
                aria-controls="chat-password"
                aria-label={showPassword ? "Hide password" : "Show password"}
                onClick={() => setShowPassword((visible) => !visible)}
              >
                {showPassword ? <EyeOff aria-hidden="true" /> : <Eye aria-hidden="true" />}
              </InputGroupButton>
            </InputGroupAddon>
          </InputGroup>
        </div>
        {isSignup && (
          <Button type="button" variant="outline" disabled={isSubmitting} onClick={generateCredentials}>
            Generate credentials
          </Button>
        )}
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
        <Button type="submit" disabled={isSubmitting}>
          {isSubmitting ? "Please wait…" : isSignup ? "Sign up" : "Sign in"}
        </Button>
        <Button type="button" variant="link" disabled={isSubmitting} onClick={switchMode}>
          {isSignup ? "Sign in instead" : "Create an account"}
        </Button>
      </form>
    </section>
  );
}
