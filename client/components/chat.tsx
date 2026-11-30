import React, { useState, useEffect } from "react";
import { useSearchParams } from "next/navigation";
import ChatEntry from "./chat-entry";

export default function Chat() {
  const searchParams = useSearchParams();
  const [chatId, setChatId] = useState<string | null>(null);

  useEffect(() => {
    const paramChatId = searchParams.get("chatId");
    if (paramChatId) {
      setChatId(chatId);
    }
  }, []);

  const handleChatIdUpdate = (chatId: string) => setChatId(chatId);

  if (!chatId) return <ChatEntry handleChatUpdate={handleChatIdUpdate} />;

  return <div>chat</div>;
}
