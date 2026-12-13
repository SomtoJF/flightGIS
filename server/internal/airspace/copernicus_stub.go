//go:build !gdal || !cgo

package airspace

func NewCopernicusDEM() TerrainSource { return unavailableDEM{} }
