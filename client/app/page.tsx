"use client";

import { useCallback, useReducer, useState } from "react";
import Chat from "@/components/chat";
import MapControls from "@/components/map-controls";
import MapView from "@/components/map-view";
import RouteWeatherControls, { defaultWeatherView } from "@/components/route-weather-controls";
import type { WeatherView } from "@/lib/map-weather";
import { Button } from "@/components/ui/button";
import type { AirspaceZone, Coordinates, RouteMap } from "@/lib/chat-route";
import { initialMapState, mapReducer } from "@/lib/map-state";
import {
  ResizableHandle,
  ResizablePanel,
  ResizablePanelGroup,
} from "@/components/ui/resizable";

const INITIAL_ZOOM = 10;

export default function Home() {
  const [zoom, setZoom] = useState(INITIAL_ZOOM);
  const [zoomRequest, setZoomRequest] = useState<{ level: number }>();
  const [map, dispatch] = useReducer(mapReducer, initialMapState);
  const chatMap = map.playback ?? map.live;
  const visibleMap = chatMap ?? map.manual;
  const weather = visibleMap.route?.flightRoute.weather;
  const routeId = visibleMap.route?.id;
  const [weatherSelection, setWeatherSelection] = useState<{ routeId: string; view: WeatherView }>();
  const weatherView = weatherSelection && weatherSelection.routeId === routeId
    ? weatherSelection.view : weather?.cells?.length ? defaultWeatherView(weather) : undefined;

  const syncChatMap = useCallback((map: RouteMap | null) => {
    dispatch({ type: "syncChat", map });
  }, []);
  const playRoute = useCallback((map: RouteMap) => {
    dispatch({ type: "play", map });
  }, []);
  const showZones = useCallback((zones: AirspaceZone[]) => {
    dispatch({ type: "showZones", zones: [...zones] });
  }, []);
  const dropPin = useCallback((coordinates: Coordinates) => {
    dispatch({ type: "dropPin", coordinates });
  }, []);

  function changeZoom(level: number) {
    setZoom(level);
    setZoomRequest({ level });
  }

  return (
    <main className="h-dvh overflow-y-auto overscroll-y-none p-3 sm:p-4">
      <ResizablePanelGroup
        orientation="horizontal"
        className="max-md:grid! max-md:h-auto! max-md:min-h-full max-md:gap-3 sm:max-md:gap-4 md:min-h-[22rem]"
      >
        <ResizablePanel
          id="map-panel"
          defaultSize="66.67%"
          minSize="30%"
          className="grid min-w-0"
        >
          <section className="relative isolate min-h-[max(22rem,55dvh)] overflow-hidden rounded-xl md:min-h-[22rem]">
            <div className="absolute inset-0">
              <MapView
                initialZoom={INITIAL_ZOOM}
                zoomRequest={zoomRequest}
                onZoomChange={setZoom}
                routeMap={visibleMap}
                chatMapActive={Boolean(chatMap || map.zones)}
                animateRoute={Boolean(map.playback)}
                onMapClick={dropPin}
                zones={map.zones}
                weatherView={weatherView}
              />
            </div>
            {(chatMap || map.zones || map.manual.start || map.manual.destination) && (
              <Button
                className="absolute top-4 right-4 z-10 min-h-11 rounded-xl shadow-lg"
                type="button"
                variant="outline"
                onClick={() => dispatch({ type: "clear" })}
              >
                Clear map
              </Button>
            )}
            {routeId && weather && weatherView && (
              <RouteWeatherControls
                weather={weather}
                view={weatherView}
                onChange={(view) => setWeatherSelection({ routeId, view })}
              />
            )}
            <MapControls
              zoom={zoom}
              onZoomChange={changeZoom}
              routeMap={visibleMap}
              onDeleteItem={(item) => dispatch({ type: "delete", item })}
              zonesVisible={Boolean(map.zones)}
              onRemoveZones={() => dispatch({ type: "removeZones" })}
            />
          </section>
        </ResizablePanel>
        <ResizableHandle
          withHandle
          aria-label="Resize map and chat panels"
          className="w-4 shrink-0 rounded-md bg-transparent max-md:hidden!"
        />
        <ResizablePanel
          id="chat-panel"
          defaultSize="33.33%"
          minSize="22%"
          className="grid min-w-0 md:min-h-0"
          style={{ overflow: "clip" }}
        >
          <Chat onRouteMapChange={syncChatMap} onRoutePlay={playRoute} onShowZones={showZones} />
        </ResizablePanel>
      </ResizablePanelGroup>
    </main>
  );
}
