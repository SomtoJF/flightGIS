//go:build gdal && cgo

package airspace

import (
	"container/list"
	"context"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/airbusgeo/godal"
)

const demBlockSize = 256
const gdalMaskAllValid = 0x01

type demTile struct{ lng, lat int }
type demBlockKey struct {
	demTile
	x, y int
}
type demTileInfo struct {
	transform     [6]float64
	width, height int
	noData        float64
	hasNoData     bool
}
type demBlock struct {
	pixels []float32
	mask   []byte
	width  int
}
type copernicusDEM struct {
	tiles  *demCache[demTile, demTileInfo]
	blocks *demCache[demBlockKey, demBlock]
	slots  chan struct{}
}

func NewCopernicusDEM() TerrainSource {
	if godal.RegisterRaster(godal.GTiff) != nil {
		return unavailableDEM{}
	}
	return &copernicusDEM{tiles: newDEMCache[demTile, demTileInfo](192),
		blocks: newDEMCache[demBlockKey, demBlock](192), slots: make(chan struct{}, 8)}
}

func (t demTile) path() string {
	lat, lng := 'N', 'E'
	if t.lat < 0 {
		lat = 'S'
	}
	if t.lng < 0 {
		lng = 'W'
	}
	stem := fmt.Sprintf("Copernicus_DSM_COG_10_%c%02d_00_%c%03d_00_DEM", lat, absInt(t.lat), lng, absInt(t.lng))
	return "/vsicurl/https://copernicus-dem-30m.s3.amazonaws.com/" + stem + "/" + stem + ".tif"
}

func absInt(n int) int { return max(n, -n) }

var demConfig = godal.ConfigOption("GDAL_DISABLE_READDIR_ON_OPEN=EMPTY_DIR",
	"GDAL_HTTP_CONNECTTIMEOUT=3", "GDAL_HTTP_TIMEOUT=10", "GDAL_HTTP_MAX_RETRY=1", "GDAL_HTTP_RETRY_DELAY=1",
	"GDAL_CACHEMAX=32", "CPL_VSIL_CURL_CACHE_SIZE=16777216")

func (d *copernicusDEM) Extrema(ctx context.Context, a, b [2]float64, halfWidthMeters float64) (TerrainExtrema, error) {
	area := segmentBounds(a, b).pad(halfWidthMeters)
	yPad := halfWidthMeters / 110000
	latitude := min(89.999, max(math.Abs(area.minY), math.Abs(area.maxY)))
	xPad := yPad / math.Cos(latitude*math.Pi/180)
	// Include a cell when its rectangle touches the conservative square-ended corridor.
	corridor := func(box bounds) bool {
		box = bounds{box.minX - xPad, box.minY - yPad, box.maxX + xPad, box.maxY + yPad}
		return rectangleHits(box, a, b)
	}
	result := TerrainExtrema{LowMeters: math.Inf(1), HighMeters: math.Inf(-1)}
	// Public COGs omit their former east and south overlap samples. Their
	// actual pixel footprints are shifted half a cell from the nominal tile.
	const maxHalfPixel = 5.0 / 3600
	for lat := max(-90, int(math.Floor(area.minY-maxHalfPixel))); lat <= min(89, int(math.Floor(area.maxY+maxHalfPixel))); lat++ {
		for lng := max(-180, int(math.Floor(area.minX-maxHalfPixel))); lng <= min(179, int(math.Floor(area.maxX+maxHalfPixel))); lng++ {
			tile := demTile{lng, lat}
			if !corridor(tile.footprint()) {
				continue
			}
			if err := d.scanTile(ctx, tile, area, corridor, &result); err != nil {
				return TerrainExtrema{}, err
			}
		}
	}
	if math.IsInf(result.LowMeters, 1) {
		return TerrainExtrema{}, errTerrainGap
	}
	return result, nil
}

func (t demTile) footprint() bounds {
	latitude := max(t.lat, -t.lat-1)
	dx := 1.0
	switch {
	case latitude >= 85:
		dx = 10
	case latitude >= 80:
		dx = 5
	case latitude >= 70:
		dx = 3
	case latitude >= 60:
		dx = 2
	case latitude >= 50:
		dx = 1.5
	}
	x, y := float64(t.lng)-dx/7200, float64(t.lat)+1.0/7200
	return bounds{x, y, x + 1, y + 1}
}

func rectangleHits(box bounds, a, b point) bool {
	if !box.intersects(segmentBounds(a, b)) {
		return false
	}
	polygon := [5]point{{box.minX, box.minY}, {box.maxX, box.minY}, {box.maxX, box.maxY},
		{box.minX, box.maxY}, {box.minX, box.minY}}
	if box.intersects(segmentBounds(a, a)) || box.intersects(segmentBounds(b, b)) {
		return true
	}
	for i := 1; i < len(polygon); i++ {
		c, d := polygon[i-1], polygon[i]
		if segmentBounds(a, b).intersects(segmentBounds(c, d)) && segmentsTouch(a, b, c, d) {
			return true
		}
	}
	return false
}

func (d *copernicusDEM) scanTile(ctx context.Context, tile demTile, area bounds, corridor func(bounds) bool, result *TerrainExtrema) error {
	info, err := d.tiles.get(ctx, d.slots, tile, func() (demTileInfo, error) { return readDEMTile(tile) })
	if err != nil {
		return err
	}
	x0, dx, y0, dy := info.transform[0], info.transform[1], info.transform[3], -info.transform[5]
	minX := max(area.minX, x0)
	maxX := min(area.maxX, x0+float64(info.width)*dx)
	minY := max(area.minY, y0-float64(info.height)*dy)
	maxY := min(area.maxY, y0)
	pixel := func(offset, step float64, size int) int {
		return min(size-1, max(0, int(math.Floor(offset/step))))
	}
	colStart := pixel(math.Nextafter(minX-x0, math.Inf(-1)), dx, info.width)
	rowStart := pixel(math.Nextafter(y0-maxY, math.Inf(-1)), dy, info.height)
	colEnd := pixel(maxX-x0, dx, info.width)
	rowEnd := pixel(y0-minY, dy, info.height)
	for by := rowStart / demBlockSize; by <= rowEnd/demBlockSize; by++ {
		for bx := colStart / demBlockSize; bx <= colEnd/demBlockSize; bx++ {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			col, row := bx*demBlockSize, by*demBlockSize
			var block demBlock
			for y := max(row, rowStart); y <= min(row+demBlockSize-1, rowEnd); y++ {
				for x := max(col, colStart); x <= min(col+demBlockSize-1, colEnd); x++ {
					box := bounds{x0 + float64(x)*dx, y0 - float64(y+1)*dy, x0 + float64(x+1)*dx, y0 - float64(y)*dy}
					if !corridor(box) {
						continue
					}
					if block.pixels == nil {
						key := demBlockKey{tile, bx, by}
						block, err = d.blocks.get(ctx, d.slots, key, func() (demBlock, error) { return readDEMBlock(key, info) })
						if err != nil {
							return err
						}
					}
					index := (y-row)*block.width + x - col
					value := float64(block.pixels[index])
					if (block.mask != nil && block.mask[index] == 0) || math.IsNaN(value) || math.IsInf(value, 0) || (info.hasNoData && value == float64(float32(info.noData))) {
						return errTerrainGap
					}
					center := point{x0 + (float64(x)+0.5)*dx, y0 - (float64(y)+0.5)*dy}
					if value < result.LowMeters {
						result.LowMeters, result.LowPoint = value, center
					}
					if value > result.HighMeters {
						result.HighMeters, result.HighPoint = value, center
					}
				}
			}
		}
	}
	return nil
}

func readDEMTile(tile demTile) (demTileInfo, error) {
	ds, err := godal.Open(tile.path(), demConfig)
	if err != nil {
		return demTileInfo{}, err
	}
	defer ds.Close()
	transform, err := ds.GeoTransform()
	if err != nil {
		return demTileInfo{}, err
	}
	size := ds.Structure()
	bands := ds.Bands()
	box := tile.footprint()
	const coordinateTolerance = 1e-8
	if len(bands) != 1 || transform[1] <= 0 || transform[5] >= 0 || transform[2] != 0 || transform[4] != 0 ||
		size.SizeX < 1 || size.SizeY < 1 ||
		math.Abs(transform[0]-box.minX) > coordinateTolerance ||
		math.Abs(transform[3]-box.maxY) > coordinateTolerance ||
		math.Abs(transform[0]+float64(size.SizeX)*transform[1]-box.maxX) > coordinateTolerance ||
		math.Abs(transform[3]+float64(size.SizeY)*transform[5]-box.minY) > coordinateTolerance {
		return demTileInfo{}, errTerrainGap
	}
	noData, hasNoData := bands[0].NoData()
	return demTileInfo{transform, size.SizeX, size.SizeY, noData, hasNoData}, nil
}

func readDEMBlock(key demBlockKey, info demTileInfo) (demBlock, error) {
	ds, err := godal.Open(key.demTile.path(), demConfig)
	if err != nil {
		return demBlock{}, err
	}
	defer ds.Close()
	x, y := key.x*demBlockSize, key.y*demBlockSize
	width, height := min(demBlockSize, info.width-x), min(demBlockSize, info.height-y)
	pixels := make([]float32, width*height)
	band := ds.Bands()[0]
	if err := band.Read(x, y, pixels, width, height, demConfig); err != nil {
		return demBlock{}, err
	}
	block := demBlock{pixels: pixels, width: width}
	if band.MaskFlags()&gdalMaskAllValid == 0 {
		block.mask = make([]byte, len(pixels))
		if err := band.MaskBand().Read(x, y, block.mask, width, height, demConfig); err != nil {
			return demBlock{}, err
		}
	}
	return block, nil
}

type demEntry[K comparable, V any] struct {
	key     K
	value   V
	err     error
	expires time.Time
}

type demLoad[V any] struct {
	done  chan struct{}
	value V
	err   error
}

type demCache[K comparable, V any] struct {
	mu      sync.Mutex
	limit   int
	order   *list.List
	entries map[K]*list.Element
	pending map[K]*demLoad[V]
}

func newDEMCache[K comparable, V any](limit int) *demCache[K, V] {
	return &demCache[K, V]{limit: limit, order: list.New(), entries: make(map[K]*list.Element), pending: make(map[K]*demLoad[V])}
}

func (c *demCache[K, V]) get(ctx context.Context, slots chan struct{}, key K, fetch func() (V, error)) (V, error) {
	c.mu.Lock()
	if element := c.entries[key]; element != nil {
		entry := element.Value.(demEntry[K, V])
		if entry.expires.IsZero() || time.Now().Before(entry.expires) {
			c.order.MoveToFront(element)
			c.mu.Unlock()
			return entry.value, entry.err
		}
		c.order.Remove(element)
		delete(c.entries, key)
	}
	pending := c.pending[key]
	if pending == nil {
		select {
		case slots <- struct{}{}:
		default:
			c.mu.Unlock()
			var zero V
			return zero, errTerrainGap
		}
		pending = &demLoad[V]{done: make(chan struct{})}
		c.pending[key] = pending
		go c.load(slots, key, pending, fetch)
	}
	c.mu.Unlock()
	select {
	case <-ctx.Done():
		var zero V
		return zero, ctx.Err()
	case <-pending.done:
		return pending.value, pending.err
	}
}

func (c *demCache[K, V]) load(slots chan struct{}, key K, pending *demLoad[V], fetch func() (V, error)) {
	defer func() { <-slots }()
	pending.value, pending.err = fetch()
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.pending, key)
	entry := demEntry[K, V]{key: key, value: pending.value, err: pending.err}
	if entry.err != nil {
		entry.expires = time.Now().Add(time.Minute)
	}
	c.entries[key] = c.order.PushFront(entry)
	if c.order.Len() > c.limit {
		oldest := c.order.Back()
		delete(c.entries, oldest.Value.(demEntry[K, V]).key)
		c.order.Remove(oldest)
	}
	close(pending.done)
}
