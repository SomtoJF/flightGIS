package model

import "time"

type WeatherSource struct {
	Provider    string    `json:"provider"`
	Model       string    `json:"model"`
	RetrievedAt time.Time `json:"retrievedAt"`
}

type Wind struct {
	SpeedMps float64 `json:"speedMps"`
	FromDeg  float64 `json:"fromDeg"`
}

type WeatherHour struct {
	Hour            time.Time `json:"hour"`
	Wind10m         Wind      `json:"wind10m"`
	Wind80m         Wind      `json:"wind80m"`
	Wind120m        Wind      `json:"wind120m"`
	Gust10mMps      float64   `json:"gust10mMps"`
	PrecipitationMm float64   `json:"precipitationMm"`
	WeatherCode     int       `json:"weatherCode"`
}

type WeatherCell struct {
	Bounds     [4]float64    `json:"bounds"`
	GridCenter Coordinates   `json:"gridCenter"`
	Source     WeatherSource `json:"source"`
	Hours      []WeatherHour `json:"hours"`
}

type WindComponents struct {
	HeadwindMps           float64 `json:"headwindMps"`
	CrosswindFromRightMps float64 `json:"crosswindFromRightMps"`
}

type RouteWindSegment struct {
	From           [2]float64 `json:"from"`
	To             [2]float64 `json:"to"`
	StartAt        time.Time  `json:"startAt"`
	EndAt          time.Time  `json:"endAt"`
	GroundspeedMps float64    `json:"groundspeedMps"`
	WindComponents
}

type RouteWeather struct {
	Status           string             `json:"status"`
	Detail           string             `json:"detail,omitempty"`
	RetryPrompt      string             `json:"retryPrompt,omitempty"`
	DepartureAt      time.Time          `json:"departureAt"`
	ArrivalAt        *time.Time         `json:"arrivalAt,omitempty"`
	DurationSeconds  float64            `json:"durationSeconds,omitempty"`
	MaxWindSpeedMps  float64            `json:"maxWindSpeedMps"`
	WindHeightMeters float64            `json:"windHeightMeters"`
	HeightClamped    bool               `json:"heightClamped,omitempty"`
	Detoured         bool               `json:"detoured,omitempty"`
	Warnings         []string           `json:"warnings,omitempty"`
	CheckedHours     []time.Time        `json:"checkedHours,omitempty"`
	Cells            []WeatherCell      `json:"cells,omitempty"`
	Segments         []RouteWindSegment `json:"segments,omitempty"`
}
