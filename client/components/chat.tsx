import { Suspense } from "react";
import { Popover } from "@base-ui/react/popover";
import { History } from "lucide-react";
import { useSearchParams } from "next/navigation";
import { Button } from "@/components/ui/button";
import ChatEntry from "./chat-entry";

function ChatHeader() {
  return (
    <header className="absolute inset-x-0 top-0 z-10 flex items-center justify-between bg-transparent p-3">
      <svg
        className="ml-1 size-8 text-foreground"
        viewBox="0 0 32 32"
        role="img"
        aria-label="FlightGIS"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.65"
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        <path d="M4.5 13.3 28.5 3.5l-7.9 22.3-7.2-7.2-4 3.3.4-6.2-5.3-2.4Z" />
        <path d="m9.8 15.7 13-8-9.4 10.9" />
        <path d="M3.5 28.5c2.9-.1 5.6-1.9 7.2-4.1" strokeDasharray="1 2.7" />
      </svg>

      <Popover.Root>
        <Popover.Trigger
          aria-label="Chat history"
          render={<Button variant="ghost" size="icon" className="rounded-full" />}
        >
          <History aria-hidden="true" />
        </Popover.Trigger>
        <Popover.Portal>
          <Popover.Positioner align="end" sideOffset={8} className="z-20">
            <Popover.Popup className="w-56 max-w-(--available-width) rounded-xl border bg-popover p-4 text-popover-foreground shadow-lg outline-none">
              <Popover.Title className="text-sm font-semibold">Chat history</Popover.Title>
              <Popover.Description className="mt-1 text-sm text-muted-foreground">
                No previous chats yet
              </Popover.Description>
            </Popover.Popup>
          </Popover.Positioner>
        </Popover.Portal>
      </Popover.Root>
    </header>
  );
}

function ChatContent() {
  const chatId = useSearchParams().get("chatId");

  if (!chatId) return <ChatEntry />;

  return <div className="grid flex-1 place-items-center px-4 py-16">chat</div>;
}

export default function Chat() {
  return (
    <div className="@container relative flex min-h-56 min-w-0 flex-col rounded-xl border bg-muted/25">
      <ChatHeader />
      <Suspense fallback={<ChatEntry />}>
        <ChatContent />
      </Suspense>
    </div>
  );
}
