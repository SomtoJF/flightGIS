import { useRef, useState } from "react";
import { ArrowUp } from "lucide-react";
import { Fraunces } from "next/font/google";
import { Button } from "@/components/ui/button";
import {
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupTextarea,
} from "@/components/ui/input-group";

const fraunces = Fraunces({ subsets: ["latin"], display: "swap" });

const suggestions = [
  {
    label: "Plan a survey",
    prompt: "Help me plan a drone survey for [location].",
  },
  {
    label: "Build a preflight checklist",
    prompt: "Build a preflight checklist for my drone flight at [location].",
  },
  {
    label: "Review a flight plan",
    prompt: "Help me review this drone flight plan: ",
  },
];

interface ChatEntryProps {
  handleChatUpdate: (chatId: string) => void;
}

export default function ChatEntry(props: ChatEntryProps) {
  const [draft, setDraft] = useState("");
  const messageRef = useRef<HTMLTextAreaElement>(null);

  function selectSuggestion(prompt: string) {
    setDraft(prompt);
    messageRef.current?.focus();
  }

  return (
    <section
      aria-labelledby="chat-entry-title"
      className="@container flex min-w-0 items-center justify-center rounded-xl border bg-muted/25 px-4 py-10 lg:px-6"
    >
      <div className="grid w-full max-w-md gap-6">
        <h1
          id="chat-entry-title"
          className={`${fraunces.className} text-center text-3xl font-semibold tracking-tight text-balance @xs:text-4xl @md:text-5xl`}
        >
          Plan your next drone flight
        </h1>

        <div className="grid gap-3">
          <InputGroup className="rounded-2xl bg-background">
            <InputGroupTextarea
              ref={messageRef}
              aria-label="Flight planning prompt"
              placeholder="Where are you flying?"
              className="max-h-48 min-h-18 overflow-y-auto px-3.5 pt-3.5"
              value={draft}
              onChange={(event) => setDraft(event.target.value)}
            />
            <InputGroupAddon align="block-end">
              <InputGroupButton
                aria-label="Send message"
                className="ml-auto rounded-full"
                size="icon-sm"
                variant="default"
                disabled
              >
                <ArrowUp aria-hidden="true" />
              </InputGroupButton>
            </InputGroupAddon>
          </InputGroup>

          <div className="flex flex-wrap justify-center gap-2">
            {suggestions.map(({ label, prompt }) => (
              <Button
                key={label}
                type="button"
                variant="outline"
                size="sm"
                className="h-auto max-w-full rounded-full px-3 py-1.5 text-xs whitespace-normal"
                onClick={() => selectSuggestion(prompt)}
              >
                {label}
              </Button>
            ))}
          </div>
        </div>
      </div>
    </section>
  );
}
