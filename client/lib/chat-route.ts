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
export type MapPin = { id: string; coordinates: Coordinates; locationName?: string };
export type MapRoute = { id: string; flightRoute: FlightRoute };
export type RouteEndpoint = {
  location?: MapPin;
  offer?: LocationOffer;
};

export type MapItem = RouteRole | "route";
export type RouteMap = {
  start?: MapPin;
  destination?: MapPin;
  route?: MapRoute;
  focus?: RouteRole;
  offerKey?: string;
};

export function replayRoute(messages: ChatMessage[], throughMessageId?: string) {
  const state: Record<RouteRole, RouteEndpoint> & { route?: MapRoute } = {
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
    if (message.startAnswer) {
      state.start = { location: { ...message.startAnswer.location, id: message.id } };
    }
    if (message.endAnswer) {
      state.destination = { location: { ...message.endAnswer.location, id: message.id } };
    }
    if (message.flightRoute) {
      state.route = { id: message.id, flightRoute: message.flightRoute };
    }
    if (message.id === throughMessageId) break;
  }
  return state;
}

export function routePlayback(messages: ChatMessage[], messageId: string): RouteMap | undefined {
  const { start, destination, route } = replayRoute(messages, messageId);
  if (route?.id !== messageId) return;

  const [from, to] = route.flightRoute.geometry.coordinates;
  return {
    start: playbackPin(start.location, from, messageId),
    destination: playbackPin(destination.location, to, messageId),
    route,
  };
}

function playbackPin(pin: MapPin | undefined, [lng, lat]: [number, number], id: string): MapPin {
  if (pin?.coordinates.lng === lng && pin.coordinates.lat === lat) return pin;
  return { id, coordinates: { lng, lat } };
}

function endpoint(messageId: string, resolved: LocationChoice | null, choices?: LocationChoice[] | null): RouteEndpoint {
  if (resolved) return { location: { ...resolved, id: messageId } };
  return choices?.length ? { offer: { messageId, choices } } : {};
}
