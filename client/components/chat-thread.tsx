import { useEffect, useRef, useState, type FormEvent } from "react";
import { ArrowUp } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupTextarea,
} from "@/components/ui/input-group";
import { openChatSocket, type ChatEvent, type Transcript } from "@/lib/chat";

export default function ChatThread({ chatId }: { chatId: string }) {
  const [history, setHistory] = useState<Transcript | null>(null);
  const [draft, setDraft] = useState("");
  const [error, setError] = useState("");
  const [status, setStatus] = useState<"connecting" | "ready" | "closed">("connecting");
  const [attempt, setAttempt] = useState(0);
  const [isSending, setIsSending] = useState(false);
  const socket = useRef<WebSocket | null>(null);
  const pending = useRef(false);
  const messages = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const connection = openChatSocket(chatId);
    socket.current = connection;

    connection.onmessage = (event: MessageEvent<string>) => {
      const update = JSON.parse(event.data) as ChatEvent;
      switch (update.type) {
        case "history":
          setHistory(update.history);
          setStatus("ready");
          break;
        case "user_message":
        case "assistant_message":
          setHistory((current) => current && {
            ...current,
            messages: [...current.messages, update.message],
          });
          if (update.type === "user_message") {
            setDraft("");
          } else {
            pending.current = false;
            setIsSending(false);
          }
          break;
        case "error":
          setError(update.error);
          pending.current = false;
          setIsSending(false);
          break;
      }
    };
    connection.onclose = () => {
      if (pending.current) {
        setError("Connection lost during send. Check the transcript after reconnecting.");
      }
      pending.current = false;
      setIsSending(false);
      setStatus("closed");
    };

    return () => {
      socket.current = null;
      connection.onmessage = null;
      connection.onclose = null;
      connection.close();
    };
  }, [chatId, attempt]);

  useEffect(() => {
    const viewport = messages.current;
    if (viewport) viewport.scrollTop = viewport.scrollHeight;
  }, [history]);

  function reconnect() {
    setStatus("connecting");
    setError("");
    setAttempt((value) => value + 1);
  }

  function send(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const text = draft.trim();
    if (!text || pending.current || socket.current?.readyState !== WebSocket.OPEN) return;

    socket.current.send(JSON.stringify({ messageText: text }));
    pending.current = true;
    setIsSending(true);
    setError("");
  }

  return (
    <section aria-label="Chat" className="flex min-w-0 flex-1 flex-col gap-3 px-4 pb-4 pt-16">
      {history && <h1 className="wrap-anywhere text-lg font-semibold">{history.title}</h1>}
      <div ref={messages} role="log" aria-label="Messages" className="max-h-[60dvh] min-h-0 flex-1 overflow-y-auto">
        {history && (
          <ol className="grid gap-3">
            {history.messages.map((message) => (
              <li
                key={message.id}
                className={`max-w-[90%] rounded-xl px-3 py-2 text-sm wrap-anywhere whitespace-pre-wrap ${message.isUserMessage ? "justify-self-end bg-muted" : "justify-self-start bg-background"}`}
              >
                <span className="sr-only">{message.isUserMessage ? "You: " : "FlightGIS: "}</span>
                {message.messageText}
              </li>
            ))}
          </ol>
        )}
      </div>
      {status === "connecting" && <p role="status" className="text-sm text-muted-foreground">Connecting to chat…</p>}
      {status === "closed" && (
        <div className="flex items-center justify-between gap-2">
          <p role="status" className="text-sm text-muted-foreground">Chat disconnected.</p>
          <Button type="button" size="sm" variant="outline" onClick={reconnect}>Reconnect</Button>
        </div>
      )}
      {isSending && <p role="status" className="text-sm text-muted-foreground">Waiting for a reply…</p>}
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      <form onSubmit={send}>
        <InputGroup className="rounded-2xl bg-background">
          <InputGroupTextarea
            aria-label="Follow-up message"
            placeholder="Ask a follow-up"
            className="max-h-48 min-h-16 overflow-y-auto px-3.5 pt-3.5"
            value={draft}
            disabled={isSending}
            onChange={(event) => setDraft(event.target.value)}
          />
          <InputGroupAddon align="block-end">
            <InputGroupButton
              type="submit"
              aria-label="Send message"
              className="ml-auto rounded-full"
              size="icon-sm"
              variant="default"
              disabled={!draft.trim() || isSending || status !== "ready"}
            >
              <ArrowUp aria-hidden="true" />
            </InputGroupButton>
          </InputGroupAddon>
        </InputGroup>
      </form>
    </section>
  );
}
