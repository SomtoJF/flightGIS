import { useEffect, useRef, useState, type FormEvent } from "react";
import { ArrowUp } from "lucide-react";
import { Fraunces } from "next/font/google";
import { Button } from "@/components/ui/button";
import { Button as MovingBorder } from "@/components/ui/moving-border";
import { createChat, type CreatedChat } from "@/lib/chat";
import { sendOnEnter } from "@/lib/chat-composer";
import {
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupTextarea,
} from "@/components/ui/input-group";

const fraunces = Fraunces({ subsets: ["latin"], display: "swap" });

const suggestions = [
  {
    label: "Plan a drone route",
    prompt: "Help me plan a drone route that avoids known airspace restrictions. Ask me for my start, destination, and any waypoints.",
  },
  {
    label: "Explore airspace restrictions",
    prompt: "Show me the known airspace restrictions near my flight area. Ask me where I’m flying.",
  },
  {
    label: "Estimate arrival with forecast winds",
    prompt: "Help me estimate my drone’s arrival time using forecast winds along the route. Ask me for the route, departure time and time zone, flight altitude, and aircraft details.",
  },
];

export default function ChatEntry({ username, onUpdateChat }: {
  username: string;
  onUpdateChat: (chat: CreatedChat) => void;
}) {
  const [draft, setDraft] = useState("");
  const [isSubmitting, setIsSubmitting] = useState(false);
  const [error, setError] = useState("");
  const messageRef = useRef<HTMLTextAreaElement>(null);
  const submission = useRef<AbortController | null>(null);

  useEffect(() => () => submission.current?.abort(), []);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const message = draft.trim();
    if (!message || submission.current) return;

    const controller = new AbortController();
    submission.current = controller;
    setIsSubmitting(true);
    setError("");
    try {
      const chat = await createChat(message, controller.signal);
      if (!controller.signal.aborted) onUpdateChat(chat);
    } catch (cause) {
      if (controller.signal.aborted) return;
      setError(cause instanceof Error ? cause.message : "Could not start the chat. Try again.");
      submission.current = null;
      setIsSubmitting(false);
    }
  }

  function selectSuggestion(prompt: string) {
    setDraft(prompt);
    messageRef.current?.focus();
  }

  return (
    <section
      aria-labelledby="chat-entry-title"
      className="flex min-w-0 flex-1 items-center justify-center px-4 py-16 lg:px-6"
    >
      <div className="grid w-full max-w-md gap-6">
        <div className="grid gap-3">
          <MovingBorder
            as="div"
            borderRadius="9999px"
            containerClassName="mx-auto h-auto w-fit max-w-full bg-[#f6b5a7] dark:bg-[#863f30]"
            borderClassName="bg-[radial-gradient(#ef684f_40%,transparent_60%)]"
            className="h-auto border-0 bg-[#fff0ea] px-3 py-1 text-center text-xs text-[#7b3022] dark:bg-[#331912] dark:text-[#ffd2c7]"
          >
            <p>
              Logged in as <span className="font-semibold wrap-anywhere">{username}</span>
            </p>
          </MovingBorder>
          <h1
            id="chat-entry-title"
            className={`${fraunces.className} text-center text-3xl font-semibold tracking-tight text-balance @xs:text-4xl @md:text-5xl`}
          >
            Plan your next drone flight
          </h1>
        </div>

        <form className="grid gap-3" onSubmit={submit}>
          <InputGroup className="rounded-2xl bg-background">
            <InputGroupTextarea
              ref={messageRef}
              aria-label="Flight planning prompt"
              placeholder="Where are you flying?"
              className="max-h-48 min-h-18 overflow-y-auto px-3.5 pt-3.5"
              value={draft}
              disabled={isSubmitting}
              enterKeyHint="send"
              onKeyDown={sendOnEnter}
              onChange={(event) => setDraft(event.target.value)}
            />
            <InputGroupAddon align="block-end">
              <InputGroupButton
                aria-label="Send message"
                className="ml-auto rounded-full"
                size="icon-sm"
                variant="default"
                type="submit"
                disabled={!draft.trim() || isSubmitting}
              >
                <ArrowUp aria-hidden="true" />
              </InputGroupButton>
            </InputGroupAddon>
          </InputGroup>
          {isSubmitting && <p role="status" className="text-sm text-muted-foreground">Starting chat…</p>}
          {error && <p role="alert" className="text-sm text-destructive">{error}</p>}

          <div className="flex flex-wrap justify-center gap-2">
            {suggestions.map(({ label, prompt }) => (
              <Button
                key={label}
                type="button"
                disabled={isSubmitting}
                variant="outline"
                size="sm"
                className="h-auto max-w-full rounded-full px-3 py-1.5 text-xs whitespace-normal"
                onClick={() => selectSuggestion(prompt)}
              >
                {label}
              </Button>
            ))}
          </div>
        </form>
      </div>
    </section>
  );
}
