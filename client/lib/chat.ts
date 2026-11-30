import { apiUrl } from "@/lib/api";

export type ChatMessage = {
  id: string;
  createdAt: string;
  isUserMessage: boolean;
  messageText: string;
};

export type Transcript = {
  title: string;
  messages: ChatMessage[];
};

export type ChatEvent =
  | { type: "history"; history: Transcript }
  | { type: "user_message" | "assistant_message"; message: ChatMessage }
  | { type: "error"; error: string };

export async function createChat(messageText: string, signal: AbortSignal) {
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
  const { chatId } = await response.json() as { chatId: string };
  return chatId;
}

export function openChatSocket(chatId: string) {
  const url = new URL(`${apiUrl}/chats/${encodeURIComponent(chatId)}/messages`, window.location.href);
  url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
  return new WebSocket(url);
}
