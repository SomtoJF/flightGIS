import { useState } from "react";
import { Popover } from "@base-ui/react/popover";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { History, Pin, PinOff } from "lucide-react";
import { Button } from "@/components/ui/button";
import { chatHistoryKey, listChats, setChatPinned } from "@/lib/chat";

export default function ChatHistory({ userId, chatId, onSelect }: {
  userId: string;
  chatId: string | null;
  onSelect: (id: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const queryClient = useQueryClient();
  const queryKey = chatHistoryKey(userId);
  const history = useQuery({ queryKey, queryFn: ({ signal }) => listChats(signal), enabled: open });
  const pin = useMutation({
    mutationFn: ({ id, pinned }: { id: string; pinned: boolean }) => setChatPinned(id, pinned),
    onSuccess: () => queryClient.invalidateQueries({ queryKey }),
  });
  const chats = history.data ? [
    ...history.data.pinned.map((chat) => ({ chat, pinned: true })),
    ...history.data.unpinned.map((chat) => ({ chat, pinned: false })),
  ] : [];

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
          <Popover.Popup className="w-72 max-w-(--available-width) rounded-xl border bg-popover p-3 text-popover-foreground shadow-lg outline-none">
            <Popover.Title className="px-1 pb-2 text-sm font-semibold">Chat history</Popover.Title>
            {history.isPending && <p role="status" className="px-1 text-sm text-muted-foreground">Loading chats…</p>}
            {history.isError && (
              <div className="flex items-center justify-between gap-2 px-1">
                <p role="alert" className="text-sm text-destructive">{history.error.message}</p>
                <Button variant="outline" size="xs" onClick={() => void history.refetch()}>Retry</Button>
              </div>
            )}
            {history.isSuccess && chats.length === 0 && (
              <p className="px-1 text-sm text-muted-foreground">No previous chats yet</p>
            )}
            {chats.length > 0 && (
              <ul className="max-h-[min(22rem,50dvh)] space-y-1 overflow-y-auto">
                {chats.map(({ chat, pinned }) => {
                  const pinLabel = `${pinned ? "Unpin" : "Pin"} ${chat.title}`;
                  const PinIcon = pinned ? PinOff : Pin;
                  return (
                    <li key={chat.externalId} className="flex min-w-0 items-center gap-1">
                      <Button
                        variant={chatId === chat.externalId ? "secondary" : "ghost"}
                        aria-current={chatId === chat.externalId ? "page" : undefined}
                        className="h-auto min-w-0 flex-1 flex-col items-start gap-0 px-2 py-1.5 text-left"
                        onClick={() => {
                          setOpen(false);
                          onSelect(chat.externalId);
                        }}
                      >
                        <span className="w-full truncate">{chat.title}</span>
                        <time dateTime={chat.createdAt} className="text-xs font-normal text-muted-foreground">
                          {new Date(chat.createdAt).toLocaleDateString()}
                        </time>
                      </Button>
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        aria-label={pinLabel}
                        title={pinLabel}
                        disabled={pin.isPending}
                        onClick={() => pin.mutate({ id: chat.externalId, pinned: !pinned })}
                      >
                        <PinIcon aria-hidden="true" />
                      </Button>
                    </li>
                  );
                })}
              </ul>
            )}
            {pin.isError && <p role="alert" className="px-1 pt-2 text-sm text-destructive">{pin.error.message}</p>}
          </Popover.Popup>
        </Popover.Positioner>
      </Popover.Portal>
    </Popover.Root>
  );
}
