import type { ChatMessage } from "@/lib/chat";

export type Coordinates = { lng: number; lat: number };

export type LocationChoice = {
  locationName: string;
  coordinates: Coordinates;
  attribution: string;
};

export type AnswerRequest = { messageId: string; choiceIndex: number };
export type LocationAnswer = AnswerRequest & { location: LocationChoice };

export type FlightRoute = {
  geometry: { type: "LineString"; coordinates: [[number, number], [number, number]] };
  distanceMeters: number;
  label: string;
};

export type RouteRole = "start" | "destination";
export type LocationOffer = { messageId: string; choices: LocationChoice[] };
export type RouteEndpoint = {
  location?: LocationChoice;
  offer?: LocationOffer;
};

export type RouteMap = {
  start?: LocationChoice;
  destination?: LocationChoice;
  route?: FlightRoute;
  focus?: Coordinates;
};

export function replayRoute(messages: ChatMessage[]) {
  const state: Record<RouteRole, RouteEndpoint> & { route?: FlightRoute } = {
    start: {},
    destination: {},
  };
  for (const message of messages) {
    if (message.startUpdate || message.endUpdate || message.startAnswer || message.endAnswer) {
      state.route = undefined;
    }
    if (message.startUpdate) {
      state.start = endpoint(message.id, message.startUpdate.resolved, message.startChoices);
    }
    if (message.endUpdate) {
      state.destination = endpoint(message.id, message.endUpdate.resolved, message.endChoices);
    }
    if (message.startAnswer) state.start = { location: message.startAnswer.location };
    if (message.endAnswer) state.destination = { location: message.endAnswer.location };
    if (message.flightRoute) state.route = message.flightRoute;
  }
  return state;
}

function endpoint(messageId: string, resolved: LocationChoice | null, choices?: LocationChoice[] | null): RouteEndpoint {
  if (resolved) return { location: resolved };
  return choices?.length ? { offer: { messageId, choices } } : {};
}
