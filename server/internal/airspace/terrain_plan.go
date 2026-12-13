package airspace

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/somtoJF/flightGIS/internal/model"
	"gorm.io/gorm"
)

func (p Planner) planTerrain(ctx context.Context, tx *gorm.DB, request Request, direct []point, zones []zone) (*model.FlightRoute, error) {
	relevant := make(map[string]bool)
	markBlockers(direct, zones, relevant)
	for i, required := range direct {
		if blocker := firstCollision(required, required, zones); blocker != nil {
			relevant[blocker.ID] = true
			return checkedResult(tx, nil, []point{required}, request, zones, relevant, "conflict",
				"Route conflict · required point inside a keep-out zone.",
				fmt.Sprintf("%s intersects %s.", request.Points[i].Name, blocker.Name))
		}
	}
	path := slices.Compact(slices.Clone(direct))
	if len(path) < 2 {
		return nil, errors.New("route points must include at least two distinct coordinates")
	}

	terrainCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	check := newTerrainCheck(terrainCtx, p.Terrain, request.Options)
	directTerrain := check.line(path)
	finalTerrain := directTerrain
	var err error
	blocksDirect := len(relevant) > 0
	switch {
	case request.Options.AltitudeFt != nil && *request.Options.AltitudeFt < request.Options.TerrainClearanceFt():
		return terrainFallback(tx, request, path, zones, relevant, check, directTerrain, "conflict",
			"Fixed AGL altitude is below the minimum modeled terrain clearance.", false)
	case errors.Is(directTerrain.err, errTerrainLimit):
		err = directTerrain.err
	case directTerrain.err != nil || !directTerrain.band.fits() || blocksDirect:
		path, err = findTerrainDetour(check, path, zones)
		if err == nil {
			finalTerrain = check.line(path)
			err = finalTerrain.err
			if err == nil && !finalTerrain.band.fits() {
				err = errTerrainLimit
			}
		}
	}
	if err != nil {
		status, detail := terrainFailure(err)
		return terrainFallback(tx, request, direct, zones, relevant, check, directTerrain, status, detail, !blocksDirect)
	}
	if tx == nil {
		result := unavailable(path, request)
		attachCheckedTerrain(result, check.profile(finalTerrain, path[0], "checked", ""), directTerrain.blockers)
		return result, nil
	}
	intersects, err := verifyRoute(tx, path, zones, relevant)
	if err != nil {
		return nil, err
	}
	if intersects {
		status, detail := terrainFailure(errTerrainLimit)
		return terrainFallback(tx, request, direct, zones, relevant, check, directTerrain, status, detail, false)
	}

	result, err := checkedResult(tx, path, path, request, zones, relevant, "draft",
		"Recreational draft · terrain and known keep-outs checked.", "")
	if err != nil {
		return nil, err
	}
	attachCheckedTerrain(result, check.profile(finalTerrain, path[0], "checked", ""), directTerrain.blockers)
	return result, nil
}

func attachCheckedTerrain(route *model.FlightRoute, profile *model.RouteTerrain, reasons []model.RouteDetourReason) {
	attachTerrain(route, profile, reasons)
	if route.Status == "preview" && route.Coverage.Status == "unavailable" {
		route.Status = "draft_with_gaps"
		route.Label = "Recreational draft · terrain checked · airspace coverage unavailable."
	}
}

func terrainFailure(err error) (string, string) {
	if errors.Is(err, errTerrainGap) {
		return "coverage_gap", "Missing elevation data prevented terrain verification."
	}
	return "search_limit", "No terrain-verified route found within the search budget."
}

func terrainFallback(tx *gorm.DB, request Request, direct []point, zones []zone, relevant map[string]bool,
	check *terrainCheck, terrain terrainLine, status, detail string, preview bool,
) (*model.FlightRoute, error) {
	var route *model.FlightRoute
	var err error
	var path []point
	routeStatus, label := status, "Draft unavailable · terrain constraints unresolved."
	if preview {
		path, routeStatus, label = direct, "preview", "Direct preview · terrain unchecked."
	}
	if tx == nil {
		route = unavailable(path, request)
		route.Status, route.Label, route.Detail = routeStatus, label, detail
	} else {
		route, err = checkedResult(tx, path, direct, request, zones, relevant, routeStatus, label, detail)
		if err != nil {
			return nil, err
		}
	}
	attachTerrain(route, check.profile(terrain, direct[0], status, detail), terrain.blockers)
	return route, nil
}
