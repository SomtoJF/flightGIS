import { Suspense } from "react";
import { Popover } from "@base-ui/react/popover";
import { History, LogOut } from "lucide-react";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { Button } from "@/components/ui/button";
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
import { useAuth } from "@/hooks/use-auth";
import ChatAuth from "./chat-auth";
import ChatEntry from "./chat-entry";
import ChatThread from "./chat-thread";

function ChatHeader({ authed, signOut, isSigningOut }: {
  authed: boolean;
  signOut: () => void;
  isSigningOut: boolean;
}) {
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

      {authed && (
        <div className="flex items-center gap-2">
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
          <TooltipProvider>
            <Tooltip>
              <TooltipTrigger
                aria-label="Logout"
                render={
                  <Button
                    variant="ghost"
                    size="icon"
                    className="rounded-full hover:bg-destructive/10"
                    onClick={signOut}
                    disabled={isSigningOut}
                  />
                }
              >
                <LogOut className="text-destructive" aria-hidden="true" />
              </TooltipTrigger>
              <TooltipContent side="bottom">Logout</TooltipContent>
            </Tooltip>
          </TooltipProvider>
        </div>
      )}
    </header>
  );
}

function ChatContent({ username }: { username: string }) {
  const searchParams = useSearchParams();
  const chatId = searchParams.get("chatId");
  const pathname = usePathname();
  const router = useRouter();

  function handleUpdateChat(id: string) {
    const params = new URLSearchParams(window.location.search);
    params.set("chatId", id);
    router.push(`${pathname}?${params}${window.location.hash}`, { scroll: false });
  }

  if (!chatId) return <ChatEntry username={username} onUpdateChat={handleUpdateChat} />;

  return <ChatThread key={chatId} chatId={chatId} />;
}

export default function Chat() {
  const { authed, user, isPending, error, retry, refreshSession, signOut, isSigningOut, signOutError } = useAuth();
  let content;

  if (isPending) {
    content = <p role="status" className="grid flex-1 place-items-center text-sm">Checking your session…</p>;
  } else if (authed && user) {
    content = (
      <Suspense fallback={<p role="status" className="grid flex-1 place-items-center text-sm">Loading chat…</p>}>
        <ChatContent username={user.username} />
      </Suspense>
    );
  } else if (user === undefined && error) {
    content = (
      <div className="grid flex-1 content-center justify-items-center gap-3 p-4">
        <p role="alert" className="text-sm">Could not check your session.</p>
        <Button variant="outline" onClick={() => void retry()}>Retry</Button>
      </div>
    );
  } else {
    content = <ChatAuth onLogin={refreshSession} />;
  }

  return (
    <div className="@container relative flex min-h-56 min-w-0 flex-col rounded-xl border bg-muted/25">
      <ChatHeader authed={authed} signOut={signOut} isSigningOut={isSigningOut} />
      {content}
      {authed && signOutError && (
        <p role="alert" className="px-4 pb-3 text-sm text-destructive">Could not sign out. Try again.</p>
      )}
    </div>
  );
}
