import type { FormEvent } from "react";
import { Button } from "@/components/ui/button";
import { slotLabel, type AnswerRequest, type LocationOffer } from "@/lib/chat-route";

type LocationApprovalProps = {
  offer: LocationOffer;
  selected?: AnswerRequest;
  disabled: boolean;
  onSelect: (answer: AnswerRequest) => void;
  onSubmit: (event: FormEvent<HTMLFormElement>) => void;
};

export default function LocationApproval({
  offer,
  selected,
  disabled,
  onSelect,
  onSubmit,
}: LocationApprovalProps) {
  const label = slotLabel(offer.name, offer.slotId);
  return (
    <form
      onSubmit={onSubmit}
      aria-label={`Approve ${label.toLowerCase()}`}
      className="mt-2 grid gap-3 rounded-xl border bg-background p-3"
    >
      <fieldset disabled={disabled} className="min-w-0">
        <legend className="mb-1 text-sm font-semibold">
          {label}{offer.requestedLabel && ` · ${offer.requestedLabel}`}
        </legend>
        <div className="grid gap-1">
          {offer.choices.map((choice, choiceIndex) => (
            <label
              key={choiceIndex}
              className="flex cursor-pointer items-start gap-2 rounded-md px-1 py-1 text-sm hover:bg-muted"
            >
              <input
                type="radio"
                className="mt-1 accent-primary"
                name={offer.slotId}
                checked={selected?.choiceIndex === choiceIndex}
                onChange={() => onSelect({
                  slotId: offer.slotId,
                  messageId: offer.messageId,
                  choiceIndex,
                })}
              />
              <span className="wrap-anywhere">
                {choice.locationName}
                <small className="block text-xs text-muted-foreground">
                  {choice.coordinates.lng}, {choice.coordinates.lat}
                </small>
              </span>
            </label>
          ))}
        </div>
      </fieldset>
      <Button type="submit" size="sm" className="justify-self-end" disabled={disabled || !selected}>
        Approve
      </Button>
    </form>
  );
}
