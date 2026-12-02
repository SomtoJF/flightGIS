import { Suspense, useState, type ReactNode } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { LogOut, SquarePen } from "lucide-react";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { Button } from "@/components/ui/button";
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import { useAuth } from "@/hooks/use-auth";
import type { User } from "@/lib/auth";
import { chatHistoryKey, type CreatedChat } from "@/lib/chat";
import type { AirspaceZone, RouteMap } from "@/lib/chat-route";
import ChatAuth from "./chat-auth";
import ChatEntry from "./chat-entry";
import ChatHistory from "./chat-history";
import ChatThread from "./chat-thread";
import FlightGISLogo from "./flightgis-logo";

function ChatHeader({
  children,
  signOut,
  isSigningOut,
}: {
  children?: ReactNode;
  signOut?: () => void;
  isSigningOut?: boolean;
}) {
  return (
    <header className="absolute inset-x-0 top-0 z-10 flex items-center justify-between bg-transparent p-3">
      <FlightGISLogo className="ml-1" />

      {signOut && (
        <TooltipProvider>
          <div className="flex items-center gap-2">
            {children}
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
          </div>
        </TooltipProvider>
      )}
    </header>
  );
}

type RouteMapProps = {
  onRouteMapChange: (route: RouteMap | null) => void;
  onRoutePlay: (route: RouteMap) => void;
  onShowZones: (zones: AirspaceZone[]) => void;
};

function ChatContent({
  user,
  onRouteMapChange,
  onRoutePlay,
  onShowZones,
  signOut,
  isSigningOut,
}: RouteMapProps & {
  user: User;
  signOut: () => void;
  isSigningOut: boolean;
}) {
  const searchParams = useSearchParams();
  const chatId = searchParams.get("chatId");
  const pathname = usePathname();
  const router = useRouter();
  const queryClient = useQueryClient();
  const [createdChat, setCreatedChat] = useState<CreatedChat>();

  function handleUpdateChat(id: string | null) {
    if (id === chatId) return;
    const params = new URLSearchParams(window.location.search);
    if (id === null) {
      params.delete("chatId");
    } else {
      params.set("chatId", id);
    }
    const query = params.toString();
    router.push(
      `${pathname}${query ? `?${query}` : ""}${window.location.hash}`,
      {
        scroll: false,
      },
    );
  }

  function openCreatedChat(chat: CreatedChat) {
    setCreatedChat(chat);
    void queryClient.invalidateQueries({ queryKey: chatHistoryKey(user.id) });
    handleUpdateChat(chat.chatId);
  }

  return (
    <>
      <ChatHeader signOut={signOut} isSigningOut={isSigningOut}>
        {chatId && (
          <Tooltip>
            <TooltipTrigger
              aria-label="New chat"
              render={
                <Button
                  variant="ghost"
                  size="icon"
                  className="rounded-full"
                  onClick={() => handleUpdateChat(null)}
                />
              }
            >
              <SquarePen aria-hidden="true" />
            </TooltipTrigger>
            <TooltipContent side="bottom">New chat</TooltipContent>
          </Tooltip>
        )}
        <ChatHistory
          userId={user.id}
          chatId={chatId}
          onSelect={handleUpdateChat}
        />
      </ChatHeader>
      {chatId ? (
        <ChatThread
          key={chatId}
          chatId={chatId}
          initialSuggestions={
            createdChat?.chatId === chatId ? createdChat.suggestions : undefined
          }
          onRouteMapChange={onRouteMapChange}
          onRoutePlay={onRoutePlay}
          onShowZones={onShowZones}
        />
      ) : (
        <ChatEntry username={user.username} onUpdateChat={openCreatedChat} />
      )}
    </>
  );
}

export default function Chat({ onRouteMapChange, onRoutePlay, onShowZones }: RouteMapProps) {
  const {
    authed,
    user,
    isPending,
    error,
    retry,
    refreshSession,
    signOut,
    isSigningOut,
    signOutError,
  } = useAuth();
  let content;

  if (isPending) {
    content = (
      <p role="status" className="grid flex-1 place-items-center text-sm">
        Checking your session…
      </p>
    );
  } else if (authed && user) {
    content = (
      <Suspense
        fallback={
          <>
            <ChatHeader />
            <p role="status" className="grid flex-1 place-items-center text-sm">
              Loading chat…
            </p>
          </>
        }
      >
        <ChatContent
          key={user.id}
          user={user}
          onRouteMapChange={onRouteMapChange}
          onRoutePlay={onRoutePlay}
          onShowZones={onShowZones}
          signOut={signOut}
          isSigningOut={isSigningOut}
        />
      </Suspense>
    );
  } else if (user === undefined && error) {
    content = (
      <div className="grid flex-1 content-center justify-items-center gap-3 p-4">
        <p role="alert" className="text-sm">
          Could not check your session.
        </p>
        <Button variant="outline" onClick={() => void retry()}>
          Retry
        </Button>
      </div>
    );
  } else {
    content = <ChatAuth onLogin={refreshSession} />;
  }

  return (
    <div className="@container relative flex min-h-56 min-w-0 flex-col rounded-xl border bg-muted/25">
      {(!authed || !user) && <ChatHeader />}
      <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
        {content}
      </div>
      {authed && signOutError && (
        <p role="alert" className="px-4 pb-3 text-sm text-destructive">
          Could not sign out. Try again.
        </p>
      )}
    </div>
  );
}
