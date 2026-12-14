import { useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { ArrowUp, Play } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupTextarea,
} from "@/components/ui/input-group";
import {
  openChatSocket,
  type ChatEvent,
  type MessageSuggestions,
  type Transcript,
} from "@/lib/chat";
import { sendOnEnter } from "@/lib/chat-composer";

import {
  replayRoute,
  routePlayback,
  routeMapFromState,
  type AirspaceZone,
  type AnswerRequest,
  type RouteMap,
} from "@/lib/chat-route";
import ChatMarkdown from "./chat-markdown";
import LocationApproval from "./location-approval";
import RouteProfile from "./route-profile";

type Selections = Record<string, AnswerRequest | undefined>;

export default function ChatThread({
  chatId,
  initialSuggestions,
  onRouteMapChange,
  onRoutePlay,
  onShowZones,
}: {
  chatId: string;
  initialSuggestions?: MessageSuggestions;
  onRouteMapChange: (route: RouteMap | null) => void;
  onRoutePlay: (route: RouteMap) => void;
  onShowZones: (zones: AirspaceZone[]) => void;
}) {
  const [history, setHistory] = useState<Transcript | null>(null);
  const [draft, setDraft] = useState("");
  const [error, setError] = useState("");
  const [status, setStatus] = useState<"connecting" | "ready" | "closed">(
    "connecting",
  );
  const [attempt, setAttempt] = useState(0);
  const [isSending, setIsSending] = useState(false);
  const [selections, setSelections] = useState<Selections>({});
  const [focusedSlot, setFocusedSlot] = useState<string>();
  const [liveSuggestions, setLiveSuggestions] = useState(initialSuggestions);
  const latestAssistant = history?.messages.findLast(
    (message) => !message.isUserMessage,
  );
  const suggestions = liveSuggestions?.messageId === latestAssistant?.id
    ? liveSuggestions?.prompts
    : undefined;
  const route = useMemo(() => replayRoute(history?.messages ?? []), [history]);
  const offers = Array.from(route.slots.values()).flatMap(({ offer }) =>
    offer ? [offer] : [],
  );
  const socket = useRef<WebSocket | null>(null);
  const pending = useRef<"message" | "approval" | null>(null);
  const messages = useRef<HTMLDivElement>(null);
  const composer = useRef<HTMLTextAreaElement>(null);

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
          setHistory(
            (current) =>
              current && {
                ...current,
                messages: [...current.messages, update.message],
              },
          );
          if (update.type === "user_message") {
            if (pending.current === "message") setDraft("");
          } else {
            const { id, suggestions } = update.message;
            setLiveSuggestions(
              suggestions?.length ? { messageId: id, prompts: suggestions } : undefined,
            );
            pending.current = null;
            setIsSending(false);
          }
          break;
        case "error":
          setError(update.error);
          pending.current = null;
          setIsSending(false);
          break;
      }
    };
    connection.onclose = () => {
      if (pending.current) {
        setError(
          "Connection lost during send. Check the transcript after reconnecting.",
        );
      }
      pending.current = null;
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

  useEffect(() => {
    // The first snapshot comes from history. Unmount resets the map separately.
    if (!history) return;
    onRouteMapChange(routeMapFromState(route, selections, focusedSlot));
  }, [history, route, selections, focusedSlot, onRouteMapChange]);

  useEffect(() => () => onRouteMapChange(null), [onRouteMapChange]);

  function playRoute(messageId: string) {
    if (!history) return;
    const map = routePlayback(history.messages, messageId);
    if (map) onRoutePlay(map);
  }

  function reconnect() {
    setStatus("connecting");
    setError("");
    setAttempt((value) => value + 1);
  }

  function sendMessage(
    messageText: string,
    answers?: AnswerRequest[],
  ) {
    if (
      !messageText ||
      pending.current ||
      status !== "ready" ||
      socket.current?.readyState !== WebSocket.OPEN
    )
      return;

    try {
      socket.current.send(JSON.stringify({ messageText, endpointAnswers: answers }));
    } catch {
      setError("Could not send the message. Try again.");
      return;
    }
    pending.current = answers ? "approval" : "message";
    setIsSending(true);
    setError("");
  }

  function send(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    sendMessage(draft.trim());
  }

  function select(answer: AnswerRequest) {
    setFocusedSlot(answer.slotId);
    setSelections((current) => ({ ...current, [answer.slotId]: answer }));
  }

  return (
    <section
      aria-label="Chat"
      className="flex min-h-0 min-w-0 flex-1 flex-col gap-3 px-4 pb-4 pt-16"
    >
      {history && (
        <h1 className="wrap-anywhere text-lg font-semibold">{history.title}</h1>
      )}
      <div
        ref={messages}
        role="log"
        aria-label="Messages"
        className="min-h-0 flex-1 overflow-y-auto max-md:max-h-[60dvh]"
      >
        {history && (
          <ol className="grid grid-cols-1 gap-3">
            {history.messages.map(({ zones, ...message }) => (
              <li
                key={message.id}
                className={`min-w-0 max-w-[90%] rounded-xl px-3 py-2 text-sm wrap-anywhere ${message.isUserMessage ? "justify-self-end bg-muted whitespace-pre-wrap" : "justify-self-start bg-background"}`}
              >
                <span className="sr-only">
                  {message.isUserMessage ? "You: " : "FlightGIS: "}
                </span>
                {message.isUserMessage ? (
                  message.messageText
                ) : (
                  <ChatMarkdown>{message.messageText}</ChatMarkdown>
                )}
                {message.flightRoute &&
                  !message.messageText.includes(message.flightRoute.label) && (
                    <span className="mt-2 block text-xs text-muted-foreground">
                      {message.flightRoute.label}
                    </span>
                  )}
                {message.flightRoute?.geometry?.coordinates?.length ? (
                  <span className="mt-1 block text-xs text-muted-foreground">
                    {(message.flightRoute.distanceMeters / 1000).toFixed(2)} km
                  </span>
                ) : null}
                {message.flightRoute?.weather && (
                  <div className="mt-1 text-xs text-muted-foreground">
                    {message.flightRoute.weather.detail &&
                      !message.messageText.startsWith(`**${message.flightRoute.weather.detail}**`) && (
                        <p>{message.flightRoute.weather.detail}</p>
                      )}
                    {message.flightRoute.weather.arrivalAt && (
                      <p>Estimated arrival · {message.flightRoute.weather.arrivalAt.replace("T", " ").replace("Z", " UTC")}</p>
                    )}
                    {message.flightRoute.weather.warnings?.map((warning) => <p key={warning}>{warning}</p>)}
                    {message.flightRoute.weather.heightClamped && (
                      <p>ETA uses the nearest forecast height · {message.flightRoute.weather.windHeightMeters} m AGL</p>
                    )}
                    {message.flightRoute.weather.retryPrompt && route.route?.id === message.id && (
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        className="mt-2 rounded-full"
                        disabled={isSending || status !== "ready"}
                        onClick={() => sendMessage(message.flightRoute?.weather?.retryPrompt ?? "")}
                      >
                        Retry weather
                      </Button>
                    )}
                  </div>
                )}
                {message.flightRoute && <RouteProfile route={message.flightRoute} />}
                {message.flightRoute?.coverage && (
                  <div className="mt-1 text-xs text-muted-foreground">
                    {message.flightRoute.coverage.status === "stale" && (
                      <p>The airspace snapshots are stale.</p>
                    )}
                    {message.flightRoute.coverage.status === "partial" && (
                      <p>Airspace coverage is partial along this route.</p>
                    )}
                    <p>Unchecked · {message.flightRoute.coverage.unchecked.join(", ")}</p>
                    {message.flightRoute.coverage.datasets?.map((dataset) => (
                      <p key={[dataset.source, dataset.country, dataset.boundaryAttribution].join("/")}>
                        {dataset.source} · {dataset.country}
                        {dataset.boundaryAttribution && ` · Boundary ${dataset.boundaryAttribution}`}
                      </p>
                    ))}
                  </div>
                )}
                {(message.flightRoute?.geometry?.coordinates?.length ||
                  message.flightRoute?.keepOutZones?.length || message.flightRoute?.detourReasons?.length) ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="mt-2 rounded-full"
                    onClick={() => playRoute(message.id)}
                  >
                    <Play aria-hidden="true" />
                    {message.flightRoute.geometry?.coordinates?.length ? "Play route" : "Show conflict on map"}
                  </Button>
                ) : null}
                {zones && zones.length > 0 && (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="mt-2 rounded-full"
                    onClick={() => onShowZones(zones)}
                  >
                    <Play aria-hidden="true" />
                    Show zones
                  </Button>
                )}
              </li>
            ))}
          </ol>
        )}
        {offers.length > 0 && (
          <LocationApproval
            offers={offers}
            selections={selections}
            disabled={isSending || status !== "ready"}
            onSelect={select}
            onApprove={(answers) => sendMessage("Approved the selected locations.", answers)}
          />
        )}
      </div>
      {status === "connecting" && (
        <p role="status" className="text-sm text-muted-foreground">
          Connecting to chat…
        </p>
      )}
      {status === "closed" && (
        <div className="flex items-center justify-between gap-2">
          <p role="status" className="text-sm text-muted-foreground">
            Chat disconnected.
          </p>
          <Button type="button" size="sm" variant="outline" onClick={reconnect}>
            Reconnect
          </Button>
        </div>
      )}
      {isSending && (
        <p role="status" className="text-sm text-muted-foreground">
          Waiting for a reply…
        </p>
      )}
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
      {suggestions && suggestions.length > 0 && (
        <div
          role="group"
          aria-label="Suggested follow-ups"
          className="flex gap-2 overflow-x-auto overscroll-x-contain p-1 -m-1"
        >
          {suggestions.map((suggestion) => (
            <Button
              key={suggestion}
              type="button"
              variant="outline"
              size="sm"
              className="rounded-full"
              disabled={isSending || status !== "ready"}
              onClick={() => {
                setDraft(suggestion);
                composer.current?.focus();
              }}
            >
              {suggestion}
            </Button>
          ))}
        </div>
      )}
      <form onSubmit={send}>
        <InputGroup className="rounded-2xl bg-background">
          <InputGroupTextarea
            ref={composer}
            aria-label="Follow-up message"
            placeholder="Ask a follow-up"
            className="max-h-48 min-h-16 overflow-y-auto px-3.5 pt-3.5"
            value={draft}
            disabled={isSending}
            enterKeyHint="send"
            onKeyDown={sendOnEnter}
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
