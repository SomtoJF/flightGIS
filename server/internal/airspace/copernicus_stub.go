//go:build !gdal || !cgo

package airspace

import "log/slog"

func NewCopernicusDEM() TerrainSource {
	slog.Warn("Elevation checks are disabled because this server was built without GDAL")
	return unavailableDEM{}
}
