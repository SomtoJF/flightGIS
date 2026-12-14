import type { ChatMessage } from "@/lib/chat";

export type Coordinates = { lng: number; lat: number };
export type LocationChoice = {
  locationName: string;
  coordinates: Coordinates;
  attribution: string;
};

export type EndpointChoiceName =
  | "StartChoice"
  | "EndChoice"
  | "PassThroughChoice"
  | "AvoidChoice";
export type EndpointChoice = {
  slotId: string;
  name: EndpointChoiceName;
  requestedLabel: string;
  choices: LocationChoice[];
};
export type EndpointUpdate = {
  slotId: string;
  name: EndpointChoiceName;
  resolved: LocationChoice | null;
  removed?: boolean;
};
export type AnswerRequest = { messageId: string; slotId: string; choiceIndex: number };
export type LocationAnswer = AnswerRequest & { location: LocationChoice };
export type LegacyLocationAnswer = Omit<LocationAnswer, "slotId">;

export type KeepOutZone = {
  id: string;
  name: string;
  source: string;
  attribution?: string;
  geometry:
    | { type: "Polygon"; coordinates: number[][][] }
    | { type: "MultiPolygon"; coordinates: number[][][][] };
};
export type AirspaceZone = KeepOutZone & { kind: string };

type Wind = { speedMps: number; fromDeg: number };
type WeatherHour = {
  hour: string;
  wind10m: Wind;
  wind80m: Wind;
  wind120m: Wind;
  gust10mMps: number;
  precipitationMm: number;
  weatherCode: number;
};
export type RouteWeather = {
  status: "checked" | "conflict" | "unavailable";
  detail?: string;
  retryPrompt?: string;
  departureAt: string;
  arrivalAt?: string;
  durationSeconds?: number;
  maxWindSpeedMps: number;
  windHeightMeters: number;
  heightClamped?: boolean;
  detoured?: boolean;
  warnings?: string[];
  cells?: {
    bounds: [number, number, number, number];
    gridCenter: Coordinates;
    source: { provider: string; model: string; retrievedAt: string };
    hours: WeatherHour[];
  }[];
};

export type RouteTerrainSample = {
  fromMeters: number;
  toMeters: number;
  surfaceMinFt?: number;
  surfaceMaxFt?: number;
  flightMinFt?: number;
  flightMaxFt?: number;
};

export type RouteTerrain = {
  status: "checked" | "conflict" | "coverage_gap" | "search_limit" | "unavailable";
  coverage: "covered" | "gap" | "unchecked";
  source: string;
  detail?: string;
  mode: "automatic_cruise" | "fixed_agl";
  minTerrainClearanceFt: number;
  corridorHalfWidthMeters: number;
  cruiseElevationFt?: number;
  heightAboveTakeoffFt?: number;
  tightestClearanceFt?: number;
  samples?: RouteTerrainSample[];
};

export type RouteDetourReason = {
  kind: "terrain_high" | "terrain_low" | "obstacle";
  name: string;
  coordinates: [number, number];
};

export type FlightRoute = {
  terrain?: RouteTerrain;
  obstacles?: {
    status: "covered" | "stale" | "partial" | "unavailable";
    source: string;
    effective?: string;
    freshUntil?: string;
    minimumHeightMeters: number;
  };
  detourReasons?: RouteDetourReason[];
  weather?: RouteWeather;
  geometry?: { type: "LineString"; coordinates: [number, number][] };
  distanceMeters: number;
  label: string;
  detail?: string;
  keepOutZones?: KeepOutZone[];
  coverage?: {
    status: string;
    unchecked: string[];
    datasets?: { source: string; country: string; boundaryAttribution?: string }[];
  };
};

type RouteRole = "start" | "destination";
export type LocationOffer = EndpointChoice & { messageId: string };
export type MapPin = {
  id: string;
  coordinates: Coordinates;
  locationName?: string;
  name?: EndpointChoiceName;
  label?: string;
};
export type MapRoute = { id: string; flightRoute: FlightRoute };
type RouteEndpoint = { location?: MapPin; offer?: LocationOffer };

export type MapItem = RouteRole | "route";
export type RouteMap = {
  start?: MapPin;
  destination?: MapPin;
  pins?: Record<string, MapPin>;
  route?: MapRoute;
  focus?: string;
  offerKey?: string;
};

export function replayRoute(messages: ChatMessage[], throughMessageId?: string) {
  const slots = new Map<string, RouteEndpoint>();
  let route: MapRoute | undefined;
  for (const message of messages) {
    const updates = endpointUpdates(message);
    const answers = endpointAnswers(message);
    if (updates.length || answers.length || message.routeInputsChanged) {
      route = undefined;
    }
    for (const update of updates) {
      if (update.removed) {
        slots.delete(update.slotId);
        continue;
      }
      const { choice, resolved, slotId } = update;
      slots.set(slotId, {
        location: resolved ? locationPin(resolved, slotId, message.id, update.name) : undefined,
        offer: choice ? { ...choice, messageId: message.id } : undefined,
      });
    }
    for (const answer of answers) {
      const offer = slots.get(answer.slotId)?.offer;
      if (offer?.messageId === answer.messageId) {
        slots.set(answer.slotId, {
          location: locationPin(answer.location, answer.slotId, message.id, offer.name),
        });
      }
    }
    if (message.flightRoute) {
      route = { id: message.id, flightRoute: message.flightRoute };
    }
    if (message.id === throughMessageId) break;
  }
  return { slots, route };
}

function endpointUpdates(message: ChatMessage): (EndpointUpdate & { choice?: EndpointChoice })[] {
  if (message.endpointUpdates) {
    const choices = new Map(message.endpointChoices?.map((choice) => [choice.slotId, choice]));
    return message.endpointUpdates.map((update) => ({ ...update, choice: choices.get(update.slotId) }));
  }
  const updates: (EndpointUpdate & { choice?: EndpointChoice })[] = [];
  if (message.startUpdate) {
    updates.push(legacyUpdate("start", "StartChoice", message.startUpdate.resolved, message.startChoices));
  }
  if (message.endUpdate) {
    updates.push(legacyUpdate("destination", "EndChoice", message.endUpdate.resolved, message.endChoices));
  }
  return updates;
}

function legacyUpdate(
  slotId: RouteRole,
  name: EndpointChoiceName,
  resolved: LocationChoice | null,
  choices?: LocationChoice[] | null,
) {
  return {
    slotId, name, resolved,
    choice: choices?.length ? { slotId, name, choices, requestedLabel: "" } : undefined,
  };
}

function endpointAnswers(message: ChatMessage): LocationAnswer[] {
  if (message.endpointAnswers) return message.endpointAnswers;
  const answers: LocationAnswer[] = [];
  if (message.startAnswer) answers.push({ ...message.startAnswer, slotId: "start" });
  if (message.endAnswer) answers.push({ ...message.endAnswer, slotId: "destination" });
  return answers;
}

export function slotLabel(name: EndpointChoiceName, slotId: string): string {
  switch (name) {
    case "StartChoice": return "Start";
    case "EndChoice": return "Destination";
    case "PassThroughChoice": return `Waypoint ${Number(slotId.split("-").at(-1))}`;
    case "AvoidChoice": return "Avoid area";
  }
}

function locationPin(location: LocationChoice, slotId: string, id: string, name: EndpointChoiceName): MapPin {
  return { ...location, id: `${id}:${slotId}`, name, label: slotLabel(name, slotId) };
}

export function routeMapFromState(
  { slots, route }: ReturnType<typeof replayRoute>,
  selections: Record<string, AnswerRequest | undefined> = {},
  focusedSlot?: string,
  showOffers = true,
): RouteMap {
  const map: RouteMap = { route };
  const pins: Record<string, MapPin> = {};
  const offers: string[] = [];
  for (const [slotId, endpoint] of slots) {
    let pin = endpoint.location;
    if (showOffers && endpoint.offer) {
      const offer = endpoint.offer;
      const index = selectedAnswer(offer, selections)?.choiceIndex ?? 0;
      const location = offer.choices[index];
      if (location) pin = locationPin(location, slotId, `${offer.messageId}:${index}`, offer.name);
      offers.push(`${slotId}:${offer.messageId}`);
    }
    if (!pin) continue;
    if (slotId === "start" || slotId === "destination") map[slotId] = pin;
    else pins[slotId] = pin;
  }
  map.pins = pins;
  map.offerKey = offers.length ? offers.join("|") : undefined;
  map.focus = focusedSlot && mapPin(map, focusedSlot) ? focusedSlot
    : map.start ? "start" : map.destination ? "destination" : Object.keys(pins)[0];
  return map;
}

export function selectedAnswer(offer: LocationOffer, selections: Record<string, AnswerRequest | undefined>) {
  const answer = selections[offer.slotId];
  return answer?.messageId === offer.messageId ? answer : undefined;
}

export function mapPin(map: RouteMap, slotId: string): MapPin | undefined {
  if (slotId === "start" || slotId === "destination") return map[slotId];
  return map.pins?.[slotId];
}

export function routePlayback(messages: ChatMessage[], messageId: string): RouteMap | undefined {
  const state = replayRoute(messages, messageId);
  if (state.route?.id !== messageId) return;

  const map = routeMapFromState(state, {}, undefined, false);
  const coordinates = state.route.flightRoute.geometry?.coordinates;
  const from = coordinates?.[0];
  const to = coordinates?.at(-1);
  if (from && to) {
    map.start = playbackPin(map.start, from, messageId);
    map.destination = playbackPin(map.destination, to, messageId);
  }
  return map;
}

function playbackPin(pin: MapPin | undefined, [lng, lat]: [number, number], id: string): MapPin {
  if (pin?.coordinates.lng === lng && pin.coordinates.lat === lat) return pin;
  return { id, coordinates: { lng, lat } };
}
