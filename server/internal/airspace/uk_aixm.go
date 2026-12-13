package airspace

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

const epsg4326 = "urn:ogc:def:crs:EPSG::4326"

type aixmMessage struct {
	XMLName xml.Name     `xml:"http://www.aixm.aero/schema/5.1/message AIXMBasicMessage"`
	Zones   []aixmZone   `xml:"hasMember>Airspace"`
	Borders []aixmBorder `xml:"hasMember>GeoBorder"`
}

type aixmBorder struct {
	ID    string    `xml:"identifier"`
	Curve aixmCurve `xml:"timeSlice>GeoBorderTimeSlice>border>Curve"`
}

type aixmZone struct {
	ID     string          `xml:"identifier"`
	Slices []aixmZoneSlice `xml:"timeSlice>AirspaceTimeSlice"`
}

type aixmZoneSlice struct {
	Effective      time.Time        `xml:"validTime>TimeInstant>timePosition"`
	Interpretation string           `xml:"interpretation"`
	Designator     string           `xml:"designator"`
	Name           string           `xml:"name"`
	Kind           string           `xml:"type"`
	LocalType      string           `xml:"localType"`
	Components     []aixmComponent  `xml:"geometryComponent>AirspaceGeometryComponent"`
	Activations    []aixmActivation `xml:"activation>AirspaceActivation"`
	Notes          []string         `xml:"annotation>Note>translatedNote>LinguisticNote>note"`
}

type aixmActivation struct {
	Status    string         `xml:"status" json:"status,omitempty"`
	Activity  string         `xml:"activity" json:"activity,omitempty"`
	Schedules []aixmSchedule `xml:"timeInterval" json:"schedules,omitempty"`
	Notes     []string       `xml:"annotation>Note>translatedNote>LinguisticNote>note" json:"notes,omitempty"`
}

type aixmSchedule struct {
	XML string `xml:",innerxml" json:"xml"`
}

type aixmComponent struct {
	Operation string       `xml:"operation"`
	Volumes   []aixmVolume `xml:"theAirspaceVolume>AirspaceVolume"`
}

type aixmVolume struct {
	Floor      aixmMeasure `xml:"lowerLimit"`
	Ceiling    aixmMeasure `xml:"upperLimit"`
	FloorRef   string      `xml:"lowerLimitReference"`
	CeilingRef string      `xml:"upperLimitReference"`
	Surface    aixmSurface `xml:"horizontalProjection>Surface"`
}

type aixmMeasure struct {
	Unit  string `xml:"uom,attr" json:"unit"`
	Value string `xml:",chardata" json:"value"`
}

type aixmSurface struct {
	CRS     string      `xml:"srsName,attr"`
	Patches []aixmPatch `xml:"patches>PolygonPatch"`
}

type aixmPatch struct {
	Exterior aixmRings   `xml:"exterior"`
	Holes    []aixmRings `xml:"interior"`
}

type aixmRings struct {
	Curved aixmRing `xml:"Ring"`
	Linear struct {
		Positions    []aixmPosition `xml:"pos"`
		PositionList aixmPosition   `xml:"posList"`
	} `xml:"LinearRing"`
}

type aixmRing struct {
	Members []aixmCurveMember `xml:"curveMember"`
}

type aixmCurveMember struct {
	Href  string    `xml:"http://www.w3.org/1999/xlink href,attr"`
	Curve aixmCurve `xml:"Curve"`
}

type aixmCurve struct {
	CRS      string `xml:"srsName,attr"`
	Segments struct {
		Items []aixmSegment `xml:",any"`
	} `xml:"segments"`
}

type aixmSegment struct {
	XMLName      xml.Name
	Points       []aixmPosition `xml:"pointProperty>Point>pos"`
	Positions    []aixmPosition `xml:"pos"`
	PositionList aixmPosition   `xml:"posList"`
	Radius       aixmMeasure    `xml:"radius"`
	Start        aixmMeasure    `xml:"startAngle"`
	End          aixmMeasure    `xml:"endAngle"`
}

type aixmPosition struct {
	CRS   string `xml:"srsName,attr"`
	Value string `xml:",chardata"`
}

func readNATSArchive(data []byte, effective string) ([]byte, error) {
	return readNATSProduct(data, "EG_UAS_FR_DS_AREA1_FULL_"+effective)
}

func readNATSProduct(data []byte, stem string) ([]byte, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	files := make(map[string]*zip.File)
	for _, member := range archive.File {
		name := path.Base(member.Name)
		if name != stem+".xml" && name != stem+".sha256" {
			continue
		}
		if files[name] != nil {
			return nil, fmt.Errorf("duplicate archive entry %s", name)
		}
		files[name] = member
	}
	manifest, err := readNATSEntry(files[stem+".sha256"], 4096)
	if err != nil {
		return nil, fmt.Errorf("publisher checksum: %w", err)
	}
	fields := strings.Fields(string(manifest))
	if len(fields) != 2 || strings.TrimPrefix(fields[1], "*") != stem+".xml" {
		return nil, errors.New("invalid publisher checksum manifest")
	}
	payload, err := readNATSEntry(files[stem+".xml"], 128<<20)
	if err != nil {
		return nil, fmt.Errorf("AIXM XML: %w", err)
	}
	if !strings.EqualFold(fields[0], fmt.Sprintf("%x", sha256.Sum256(payload))) {
		return nil, errors.New("AIXM XML does not match publisher checksum")
	}
	return payload, nil
}

func readNATSEntry(entry *zip.File, maxSize int64) ([]byte, error) {
	if entry == nil {
		return nil, errors.New("archive entry missing")
	}
	if entry.UncompressedSize64 > uint64(maxSize) {
		return nil, errors.New("archive entry exceeds size limit")
	}
	input, err := entry.Open()
	if err != nil {
		return nil, err
	}
	defer input.Close()
	data, err := io.ReadAll(io.LimitReader(input, maxSize+1))
	if int64(len(data)) > maxSize {
		return nil, errors.New("archive entry exceeds size limit")
	}
	return data, err
}

func parseAIXM(payload []byte, effective time.Time) (aixmMessage, error) {
	var message aixmMessage
	if err := xml.Unmarshal(payload, &message); err != nil {
		return message, err
	}
	if len(message.Zones) == 0 {
		return message, errors.New("AIXM snapshot contains no airspace")
	}
	seen := make(map[uuid.UUID]bool, len(message.Zones))
	for _, zone := range message.Zones {
		id, err := uuid.Parse(zone.ID)
		if err != nil || id == uuid.Nil || seen[id] {
			return message, fmt.Errorf("invalid or duplicate AIXM identifier %q", zone.ID)
		}
		if len(zone.Slices) != 1 || !zone.Slices[0].Effective.Equal(effective) {
			return message, fmt.Errorf("AIXM airspace %s has the wrong snapshot date", zone.ID)
		}
		seen[id] = true
	}
	return message, nil
}

func parseAIXMPosition(pos aixmPosition) (point, error) {
	coords := strings.Fields(pos.Value)
	if (pos.CRS != "" && pos.CRS != epsg4326) || len(coords) != 2 {
		return point{}, fmt.Errorf("invalid EPSG:4326 position %q", pos.Value)
	}
	lat, latErr := strconv.ParseFloat(coords[0], 64)
	lng, lngErr := strconv.ParseFloat(coords[1], 64)
	if latErr != nil || lngErr != nil || !(lat >= -90 && lat <= 90 && lng >= -180 && lng <= 180) {
		return point{}, fmt.Errorf("invalid EPSG:4326 position %q", pos.Value)
	}
	return point{lng, lat}, nil
}
