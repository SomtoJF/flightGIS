import { useState } from "react";
import { Popover } from "@base-ui/react/popover";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { History, MessageCircle, Pin, PinOff } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  chatHistoryKey,
  listChats,
  setChatPinned,
  type ChatSummary,
} from "@/lib/chat";

function ChatHistorySkeleton() {
  return (
    <>
      <Popover.Description role="status" className="sr-only">
        Loading chats…
      </Popover.Description>
      <ul aria-hidden="true" className="space-y-1 motion-safe:animate-pulse">
        {["w-3/4", "w-1/2", "w-2/3"].map((titleWidth) => (
          <li key={titleWidth} className="flex h-12 items-center gap-1">
            <div className="flex flex-1 flex-col gap-1.5 px-2">
              <div
                className={`h-3 rounded-sm bg-muted-foreground/20 ${titleWidth}`}
              />
              <div className="h-2.5 w-14 rounded-sm bg-muted-foreground/20" />
            </div>
            <div className="mx-2 size-4 rounded-sm bg-muted-foreground/20" />
          </li>
        ))}
      </ul>
    </>
  );
}

function ChatHistoryGroup({
  label,
  chats,
  pinned,
  chatId,
  onSelect,
  onPin,
  isPinning,
}: {
  label: string;
  chats: ChatSummary[];
  pinned: boolean;
  chatId: string | null;
  onSelect: (id: string) => void;
  onPin: (id: string, pinned: boolean) => void;
  isPinning: boolean;
}) {
  if (chats.length === 0) return null;

  const PinIcon = pinned ? PinOff : Pin;
  return (
    <div>
      <h3 className="px-2 pb-1 text-xs font-medium text-muted-foreground">
        {label}
      </h3>
      <ul className="space-y-1" aria-label={label}>
        {chats.map((chat) => {
          const pinLabel = `${pinned ? "Unpin" : "Pin"} ${chat.title}`;
          return (
            <li
              key={chat.externalId}
              className="flex min-w-0 items-center gap-1"
            >
              <Button
                variant={chatId === chat.externalId ? "secondary" : "ghost"}
                aria-current={chatId === chat.externalId ? "page" : undefined}
                className="h-auto min-w-0 flex-1 flex-col items-start gap-0 px-2 py-1.5 text-left"
                onClick={() => onSelect(chat.externalId)}
              >
                <span className="w-full truncate">{chat.title}</span>
                <time
                  dateTime={chat.createdAt}
                  className="text-xs font-normal text-muted-foreground"
                >
                  {new Date(chat.createdAt).toLocaleDateString()}
                </time>
              </Button>
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label={pinLabel}
                title={pinLabel}
                disabled={isPinning}
                onClick={() => onPin(chat.externalId, !pinned)}
              >
                <PinIcon aria-hidden="true" />
              </Button>
            </li>
          );
        })}
      </ul>
    </div>
  );
}

export default function ChatHistory({
  userId,
  chatId,
  onSelect,
}: {
  userId: string;
  chatId: string | null;
  onSelect: (id: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const queryClient = useQueryClient();
  const queryKey = chatHistoryKey(userId);
  const history = useQuery({
    queryKey,
    queryFn: ({ signal }) => listChats(signal),
    enabled: open,
  });
  const pin = useMutation({
    mutationFn: ({ id, pinned }: { id: string; pinned: boolean }) =>
      setChatPinned(id, pinned),
    onSuccess: () => queryClient.invalidateQueries({ queryKey }),
  });
  const groups = history.data
    ? [
        { label: "Pinned", chats: history.data.pinned, pinned: true },
        { label: "Recent", chats: history.data.unpinned, pinned: false },
      ]
    : [];

  function selectChat(id: string) {
    setOpen(false);
    onSelect(id);
  }

  return (
    <Popover.Root open={open} onOpenChange={setOpen}>
      <Popover.Trigger
        aria-label="Chat history"
        render={<Button variant="ghost" size="icon" className="rounded-full" />}
      >
        <History aria-hidden="true" />
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Positioner align="end" sideOffset={8} className="z-20">
          <Popover.Popup className="flex max-h-(--available-height) w-72 max-w-(--available-width) flex-col rounded-xl border bg-popover p-3 text-popover-foreground shadow-lg outline-none">
            <Popover.Title className="shrink-0 px-1 pb-2 text-sm font-semibold">
              Chat history
            </Popover.Title>
            <div className="min-h-0 max-h-[min(22rem,50dvh)] space-y-2 overflow-y-auto p-1">
              {history.isPending && <ChatHistorySkeleton />}
              {history.isError && (
                <div className="flex items-center justify-between gap-2">
                  <p role="alert" className="text-sm text-destructive">
                    {history.error.message}
                  </p>
                  <Button
                    variant="outline"
                    size="xs"
                    onClick={() => void history.refetch()}
                  >
                    Retry
                  </Button>
                </div>
              )}
              {history.data &&
                groups.every(({ chats }) => chats.length === 0) && (
                  <div className="flex flex-col items-center gap-1 px-2 py-5 text-center">
                    <MessageCircle
                      aria-hidden="true"
                      className="mb-1 size-6 text-muted-foreground"
                    />
                    <p className="text-sm font-medium">No chats yet</p>
                    <p className="text-xs text-muted-foreground">
                      Send your first message to start a chat.
                    </p>
                  </div>
                )}
              {groups.map((group) => (
                <ChatHistoryGroup
                  key={group.label}
                  {...group}
                  chatId={chatId}
                  onSelect={selectChat}
                  onPin={(id, pinned) => pin.mutate({ id, pinned })}
                  isPinning={pin.isPending}
                />
              ))}
              {pin.isError && (
                <p role="alert" className="text-sm text-destructive">
                  {pin.error.message}
                </p>
              )}
            </div>
          </Popover.Popup>
        </Popover.Positioner>
      </Popover.Portal>
    </Popover.Root>
  );
}
