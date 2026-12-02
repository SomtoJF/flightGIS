import { apiUrl } from "@/lib/api";
import type { AirspaceZone, EndpointChoice, EndpointUpdate, FlightRoute, LegacyLocationAnswer, LocationAnswer, LocationChoice } from "@/lib/chat-route";

export type ChatMessage = {
  id: string;
  createdAt: string;
  isUserMessage: boolean;
  messageText: string;
  suggestions?: string[];
  endpointChoices?: EndpointChoice[];
  endpointUpdates?: EndpointUpdate[];
  endpointAnswers?: LocationAnswer[];
  routeInputsChanged?: boolean;
  startChoices?: LocationChoice[] | null;
  endChoices?: LocationChoice[] | null;
  startAnswer?: LegacyLocationAnswer | null;
  endAnswer?: LegacyLocationAnswer | null;
  flightRoute?: FlightRoute | null;
  zones?: AirspaceZone[];
  startUpdate?: { resolved: LocationChoice | null };
  endUpdate?: { resolved: LocationChoice | null };
};

export type Transcript = {
  title: string;
  messages: ChatMessage[];
};

export type MessageSuggestions = {
  messageId: string;
  prompts: string[];
};

export type CreatedChat = {
  chatId: string;
  suggestions?: MessageSuggestions;
};

export type ChatSummary = {
  externalId: string;
  title: string;
  createdAt: string;
};

export type ChatList = {
  pinned: ChatSummary[];
  unpinned: ChatSummary[];
};

export function chatHistoryKey(userId: string) {
  return ["chat-history", userId] as const;
}

export type ChatEvent =
  | { type: "history"; history: Transcript }
  | { type: "user_message" | "assistant_message"; message: ChatMessage }
  | { type: "error"; error: string };

export async function createChat(messageText: string, signal: AbortSignal): Promise<CreatedChat> {
  const response = await fetch(`${apiUrl}/chats`, {
    method: "POST",
    credentials: "include",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ messageText }),
    signal,
  });
  if (!response.ok) {
    const body = await response.json().catch(() => null);
    throw new Error(body?.error || "Could not start the chat. Try again.");
  }
  return response.json();
}

export async function listChats(signal: AbortSignal): Promise<ChatList> {
  const response = await fetch(`${apiUrl}/chats`, { credentials: "include", signal });
  if (!response.ok) throw new Error("Could not load chat history");
  return response.json();
}

export async function setChatPinned(chatId: string, pinned: boolean) {
  const response = await fetch(`${apiUrl}/chats/${encodeURIComponent(chatId)}/pin`, {
    method: "PATCH",
    credentials: "include",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ pinned }),
  });
  if (!response.ok) throw new Error("Could not update the chat pin");
}

export function openChatSocket(chatId: string) {
  const url = new URL(`${apiUrl}/chats/${encodeURIComponent(chatId)}/messages`, window.location.href);
  url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
  return new WebSocket(url);
}
