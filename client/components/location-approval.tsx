import type { FormEvent } from "react";
import { Button } from "@/components/ui/button";
import { selectedAnswer, slotLabel, type AnswerRequest, type LocationOffer } from "@/lib/chat-route";

type LocationApprovalProps = {
  offers: LocationOffer[];
  selections: Record<string, AnswerRequest | undefined>;
  disabled: boolean;
  onSelect: (answer: AnswerRequest) => void;
  onApprove: (answers: AnswerRequest[]) => void;
};

export default function LocationApproval({
  offers,
  selections,
  disabled,
  onSelect,
  onApprove,
}: LocationApprovalProps) {
  const answers = offers.map((offer) => selectedAnswer(offer, selections));
  const selected = answers.filter((answer) => answer !== undefined);
  const canApprove = !disabled && selected.length === offers.length;

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (canApprove) onApprove(selected);
  }

  return (
    <form
      onSubmit={submit}
      aria-label="Approve locations"
      className="mt-3 grid gap-3 rounded-xl border bg-background p-3"
    >
      {offers.map((offer, index) => (
        <fieldset key={`${offer.messageId}:${offer.slotId}`} disabled={disabled} className="min-w-0">
          <legend className="mb-1 text-sm font-semibold">
            {slotLabel(offer.name, offer.slotId)}{offer.requestedLabel && ` · ${offer.requestedLabel}`}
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
                  checked={answers[index]?.choiceIndex === choiceIndex}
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
      ))}
      <Button type="submit" size="sm" className="justify-self-end" disabled={!canApprove}>
        Approve
      </Button>
    </form>
  );
}
