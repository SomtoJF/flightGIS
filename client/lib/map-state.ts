import { mapPin, type AirspaceZone, type Coordinates, type MapItem, type RouteMap } from "./chat-route";

type MapState = {
  manual: RouteMap;
  lastChatMap: RouteMap | null;
  live: RouteMap | null;
  playback: RouteMap | null;
  zones: AirspaceZone[] | null;
};

export const initialMapState: MapState = {
  manual: {},
  lastChatMap: null,
  live: null,
  playback: null,
  zones: null,
};

type MapAction =
  | { type: "dropPin"; coordinates: Coordinates }
  | { type: "syncChat"; map: RouteMap | null }
  | { type: "play"; map: RouteMap }
  | { type: "showZones"; zones: AirspaceZone[] }
  | { type: "removeZones" }
  | { type: "delete"; item: MapItem }
  | { type: "clear" };

export function mapReducer(state: MapState, action: MapAction): MapState {
  switch (action.type) {
    case "dropPin": {
      if (state.live || state.playback) return state;
      const role = state.manual.start ? "destination" : "start";
      const pin = { id: role, coordinates: action.coordinates };
      return { ...state, manual: { ...state.manual, [role]: pin } };
    }
    case "syncChat":
      return syncChatMap(state, action.map);
    case "play":
      return { ...state, playback: action.map };
    case "showZones":
      return { ...state, zones: action.zones };
    case "removeZones":
      return { ...state, zones: null };
    case "delete":
      return deleteMapItem(state, action.item);
    case "clear":
      return { ...initialMapState, lastChatMap: state.lastChatMap };
  }
}

function syncChatMap(state: MapState, next: RouteMap | null): MapState {
  if (!next) return { ...state, lastChatMap: null, live: null, playback: null, zones: null };

  const { lastChatMap, live } = state;
  const startChanged = lastChatMap?.start?.id !== next.start?.id;
  const destinationChanged = lastChatMap?.destination?.id !== next.destination?.id;
  const routeChanged = lastChatMap?.route?.id !== next.route?.id;
  const previousPins = lastChatMap?.pins ?? {};
  const nextPins = next.pins ?? {};
  const pinsChanged = Object.keys(previousPins).length !== Object.keys(nextPins).length ||
    Object.entries(nextPins).some(([slot, pin]) => previousPins[slot]?.id !== pin.id);
  const focusChanged = lastChatMap?.focus !== next.focus ||
    (next.focus && mapPin(lastChatMap ?? {}, next.focus)?.id !== mapPin(next, next.focus)?.id);
  if (
    !startChanged && !destinationChanged && !pinsChanged && !routeChanged && !focusChanged &&
    lastChatMap?.offerKey === next.offerKey
  ) return state;

  // Keep local removals until the corresponding transcript item changes.
  const updated: RouteMap = {
    start: startChanged ? next.start : live?.start,
    destination: destinationChanged ? next.destination : live?.destination,
    pins: pinsChanged ? next.pins : live?.pins,
    route: routeChanged ? next.route : live?.route,
    offerKey: next.offerKey,
  };
  const focus = focusChanged ? next.focus : live?.focus;
  if (focus && mapPin(updated, focus)) {
    updated.focus = focus;
  } else if (startChanged && updated.start) {
    updated.focus = "start";
  } else if (destinationChanged && updated.destination) {
    updated.focus = "destination";
  }

  return {
    ...state,
    lastChatMap: next,
    live: updated.start || updated.destination || updated.route || updated.offerKey || Object.keys(updated.pins ?? {}).length ? updated : null,
    playback: null,
  };
}

function deleteMapItem(state: MapState, item: MapItem): MapState {
  if (state.playback) {
    const live = state.live;
    return {
      ...state,
      playback: withoutItem(state.playback, item),
      live: live?.[item] && live[item].id === state.playback[item]?.id
        ? withoutItem(live, item)
        : live,
    };
  }
  if (state.live) return { ...state, live: withoutItem(state.live, item) };
  return { ...state, manual: withoutItem(state.manual, item) };
}

function withoutItem(map: RouteMap, item: MapItem): RouteMap {
  return {
    ...map,
    [item]: undefined,
    focus: item === "route" || item === map.focus ? undefined : map.focus,
  };
}
