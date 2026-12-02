import type { FormEvent } from "react";
import { Button } from "@/components/ui/button";
import type { AnswerRequest, LocationOffer, RouteRole } from "@/lib/chat-route";

type LocationApprovalProps = {
  start?: LocationOffer;
  destination?: LocationOffer;
  selected: Partial<Record<RouteRole, AnswerRequest>>;
  disabled: boolean;
  onSelect: (role: RouteRole, answer: AnswerRequest) => void;
  onSubmit: (event: FormEvent<HTMLFormElement>) => void;
};

export default function LocationApproval({
  start,
  destination,
  selected,
  disabled,
  onSelect,
  onSubmit,
}: LocationApprovalProps) {
  if (!start && !destination) return null;

  const groups = [
    { role: "start", label: "Start Point", offer: start },
    { role: "destination", label: "Destination Point", offer: destination },
  ] as const;

  return (
    <form
      onSubmit={onSubmit}
      aria-label="Location approval"
      className="mt-2 grid gap-3 rounded-xl border bg-background p-3"
    >
      {groups.map(
        ({ role, label, offer }) =>
          offer && (
            <fieldset key={role} disabled={disabled} className="min-w-0">
              <legend className="mb-1 text-sm font-semibold">{label}</legend>
              <div className="grid gap-1">
                {offer.choices.map((choice, choiceIndex) => (
                  <label
                    key={choiceIndex}
                    className="flex cursor-pointer items-start gap-2 rounded-md px-1 py-1 text-sm hover:bg-muted"
                  >
                    <input
                      type="radio"
                      className="mt-1 accent-primary"
                      name={role}
                      checked={selected[role]?.choiceIndex === choiceIndex}
                      onChange={() =>
                        onSelect(role, {
                          messageId: offer.messageId,
                          choiceIndex,
                        })
                      }
                    />
                    <span className="wrap-anywhere">
                      {choice.locationName}
                      <small className="block text-xs text-muted-foreground">
                        {`(${choice.coordinates.lng}, ${choice.coordinates.lat})`}
                      </small>
                    </span>
                  </label>
                ))}
              </div>
            </fieldset>
          ),
      )}
      <Button
        type="submit"
        size="sm"
        className="justify-self-end"
        disabled={disabled || !(selected.start || selected.destination)}
      >
        Approve
      </Button>
    </form>
  );
}
