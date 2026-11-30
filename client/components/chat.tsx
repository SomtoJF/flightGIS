import { Suspense, type ReactNode } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { LogOut } from "lucide-react";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { Button } from "@/components/ui/button";
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
import { useAuth } from "@/hooks/use-auth";
import type { User } from "@/lib/auth";
import { chatHistoryKey } from "@/lib/chat";
import ChatAuth from "./chat-auth";
import ChatEntry from "./chat-entry";
import ChatHistory from "./chat-history";
import ChatThread from "./chat-thread";

function ChatHeader({ children, signOut, isSigningOut }: {
  children?: ReactNode;
  signOut?: () => void;
  isSigningOut?: boolean;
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

      {signOut && (
        <div className="flex items-center gap-2">
          {children}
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

function ChatContent({ user, signOut, isSigningOut }: {
  user: User;
  signOut: () => void;
  isSigningOut: boolean;
}) {
  const searchParams = useSearchParams();
  const chatId = searchParams.get("chatId");
  const pathname = usePathname();
  const router = useRouter();
  const queryClient = useQueryClient();

  function handleUpdateChat(id: string) {
    if (id === chatId) return;
    const params = new URLSearchParams(window.location.search);
    params.set("chatId", id);
    router.push(`${pathname}?${params}${window.location.hash}`, { scroll: false });
  }

  function openNewChat(id: string) {
    void queryClient.invalidateQueries({ queryKey: chatHistoryKey(user.id) });
    handleUpdateChat(id);
  }

  return (
    <>
      <ChatHeader signOut={signOut} isSigningOut={isSigningOut}>
        <ChatHistory userId={user.id} chatId={chatId} onSelect={handleUpdateChat} />
      </ChatHeader>
      {chatId
        ? <ChatThread key={chatId} chatId={chatId} />
        : <ChatEntry username={user.username} onUpdateChat={openNewChat} />}
    </>
  );
}

export default function Chat() {
  const { authed, user, isPending, error, retry, refreshSession, signOut, isSigningOut, signOutError } = useAuth();
  let content;

  if (isPending) {
    content = <p role="status" className="grid flex-1 place-items-center text-sm">Checking your session…</p>;
  } else if (authed && user) {
    content = (
      <Suspense fallback={
        <>
          <ChatHeader />
          <p role="status" className="grid flex-1 place-items-center text-sm">Loading chat…</p>
        </>
      }>
        <ChatContent key={user.id} user={user} signOut={signOut} isSigningOut={isSigningOut} />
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
      {(!authed || !user) && <ChatHeader />}
      {content}
      {authed && signOutError && (
        <p role="alert" className="px-4 pb-3 text-sm text-destructive">Could not sign out. Try again.</p>
      )}
    </div>
  );
}
