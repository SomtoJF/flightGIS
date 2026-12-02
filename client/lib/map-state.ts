import type { Coordinates, MapItem, RouteMap } from "./chat-route";

type MapState = {
  manual: RouteMap;
  lastChatMap: RouteMap | null;
  live: RouteMap | null;
  playback: RouteMap | null;
};

export const initialMapState: MapState = {
  manual: {},
  lastChatMap: null,
  live: null,
  playback: null,
};

type MapAction =
  | { type: "dropPin"; coordinates: Coordinates }
  | { type: "syncChat"; map: RouteMap | null }
  | { type: "play"; map: RouteMap }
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
    case "delete":
      return deleteMapItem(state, action.item);
    case "clear":
      return { ...initialMapState, lastChatMap: state.lastChatMap };
  }
}

function syncChatMap(state: MapState, next: RouteMap | null): MapState {
  if (!next) return { ...state, lastChatMap: null, live: null, playback: null };

  const { lastChatMap, live } = state;
  const startChanged = lastChatMap?.start?.id !== next.start?.id;
  const destinationChanged = lastChatMap?.destination?.id !== next.destination?.id;
  const routeChanged = lastChatMap?.route?.id !== next.route?.id;
  const focusChanged = lastChatMap?.focus !== next.focus ||
    (next.focus === "start" && startChanged) ||
    (next.focus === "destination" && destinationChanged);
  if (
    !startChanged && !destinationChanged && !routeChanged && !focusChanged &&
    lastChatMap?.offerKey === next.offerKey
  ) return state;

  // Keep local removals unless the transcript changes that item.
  const updated: RouteMap = {
    start: startChanged ? next.start : live?.start,
    destination: destinationChanged ? next.destination : live?.destination,
    route: routeChanged ? next.route : live?.route,
    offerKey: next.offerKey,
  };
  const focus = focusChanged ? next.focus : live?.focus;
  if (focus && updated[focus]) {
    updated.focus = focus;
  } else if (startChanged && updated.start) {
    updated.focus = "start";
  } else if (destinationChanged && updated.destination) {
    updated.focus = "destination";
  }

  return {
    ...state,
    lastChatMap: next,
    live: updated.start || updated.destination || updated.route || updated.offerKey ? updated : null,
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
