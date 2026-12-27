// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"time"
	_ "time/tzdata" // IANA timezones also work on systems without zoneinfo.
)

const (
	weatherEndpoint = "https://api.open-meteo.com/v1/forecast"
	airEndpoint     = "https://air-quality-api.open-meteo.com/v1/air-quality"
	maxResponse     = 8 * 1024 * 1024
)

type FeedInfo struct {
	Source      string    `json:"source"`
	Mode        string    `json:"mode"`
	RetrievedAt time.Time `json:"retrieved_at"`
}

type ModelInfo struct {
	Feed       FeedInfo  `json:"feed"`
	ValidAt    time.Time `json:"valid_at"`
	LocalTime  string    `json:"local_time"`
	Timezone   string    `json:"timezone"`
	Latitude   float64   `json:"grid_latitude"`
	Longitude  float64   `json:"grid_longitude"`
	ElevationM *float64  `json:"grid_elevation_m"`
}

type WeatherReport struct {
	Location Region        `json:"location"`
	Model    ModelInfo     `json:"model"`
	Current  WeatherNow    `json:"current"`
	Day      *DayValues    `json:"local_day"`
	Forecast []WeatherHour `json:"forecast,omitempty"`
}

type WeatherNow struct {
	TemperatureC  *float64 `json:"temperature_c"`
	HumidityPct   *float64 `json:"relative_humidity_pct"`
	WindKMH       *float64 `json:"wind_speed_km_h"`
	WindDirection *float64 `json:"wind_direction_deg"`
	GustsKMH      *float64 `json:"wind_gusts_km_h"`
	CloudCoverPct *float64 `json:"cloud_cover_pct"`
	PrecipMM      *float64 `json:"current_interval_precipitation_mm"`
	IntervalSec   int64    `json:"current_interval_seconds"`
	Code          *int     `json:"weather_code"`
	Description   string   `json:"description"`
}

type DayValues struct {
	Date        string     `json:"local_date"`
	Sunrise     *time.Time `json:"sunrise_local"`
	Sunset      *time.Time `json:"sunset_local"`
	DaylightSec *float64   `json:"daylight_seconds"`
	MinC        *float64   `json:"temperature_min_c"`
	MaxC        *float64   `json:"temperature_max_c"`
	PrecipMM    *float64   `json:"precipitation_sum_mm"`
}

type WeatherHour struct {
	ValidAt      time.Time `json:"valid_at"`
	LocalTime    string    `json:"local_time"`
	TemperatureC *float64  `json:"temperature_c"`
	WindKMH      *float64  `json:"wind_speed_km_h"`
	RadiationWM2 *float64  `json:"shortwave_radiation_w_m2"`
	PrecipMM     *float64  `json:"precipitation_mm"`
}

type DustReport struct {
	Location Region     `json:"location"`
	Model    ModelInfo  `json:"model"`
	Current  DustValues `json:"current"`
	Forecast []DustHour `json:"forecast,omitempty"`
}

type DustValues struct {
	DustUGM3 *float64 `json:"dust_ug_m3"`
	PM10UGM3 *float64 `json:"pm10_ug_m3"`
	PM25UGM3 *float64 `json:"pm2_5_ug_m3"`
	AOD      *float64 `json:"aerosol_optical_depth"`
}

type DustHour struct {
	ValidAt   time.Time `json:"valid_at"`
	LocalTime string    `json:"local_time"`
	DustUGM3  *float64  `json:"dust_ug_m3"`
	PM10UGM3  *float64  `json:"pm10_ug_m3"`
	PM25UGM3  *float64  `json:"pm2_5_ug_m3"`
}

// API types follow the provider's JSON keys, with pointers distinguishing
// genuinely zero measurements from null or missing values.
type gridResponse struct {
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
	Elevation *float64 `json:"elevation"`
	Timezone  string   `json:"timezone"`
}

type weatherResponse struct {
	gridResponse
	Current *struct {
		Time        int64    `json:"time"`
		Interval    int64    `json:"interval"`
		Temperature *float64 `json:"temperature_2m"`
		Humidity    *float64 `json:"relative_humidity_2m"`
		Wind        *float64 `json:"wind_speed_10m"`
		Direction   *float64 `json:"wind_direction_10m"`
		Gusts       *float64 `json:"wind_gusts_10m"`
		Cloud       *float64 `json:"cloud_cover"`
		Precip      *float64 `json:"precipitation"`
		Code        *int     `json:"weather_code"`
	} `json:"current"`
	Hourly struct {
		Time        []int64    `json:"time"`
		Temperature []*float64 `json:"temperature_2m"`
		Wind        []*float64 `json:"wind_speed_10m"`
		Radiation   []*float64 `json:"shortwave_radiation"`
		Precip      []*float64 `json:"precipitation"`
	} `json:"hourly"`
	Daily struct {
		Time     []int64    `json:"time"`
		Sunrise  []*int64   `json:"sunrise"`
		Sunset   []*int64   `json:"sunset"`
		Daylight []*float64 `json:"daylight_duration"`
		Min      []*float64 `json:"temperature_2m_min"`
		Max      []*float64 `json:"temperature_2m_max"`
		Precip   []*float64 `json:"precipitation_sum"`
	} `json:"daily"`
}

type airResponse struct {
	gridResponse
	Current *struct {
		Time int64    `json:"time"`
		Dust *float64 `json:"dust"`
		PM10 *float64 `json:"pm10"`
		PM25 *float64 `json:"pm2_5"`
		AOD  *float64 `json:"aerosol_optical_depth"`
	} `json:"current"`
	Hourly struct {
		Time []int64    `json:"time"`
		Dust []*float64 `json:"dust"`
		PM10 []*float64 `json:"pm10"`
		PM25 []*float64 `json:"pm2_5"`
	} `json:"hourly"`
}

func feedURL(kind string, region Region) (string, error) {
	params := url.Values{
		"latitude":      {strconv.FormatFloat(region.Latitude, 'f', -1, 64)},
		"longitude":     {strconv.FormatFloat(region.Longitude, 'f', -1, 64)},
		"timezone":      {"auto"},
		"timeformat":    {"unixtime"},
		"forecast_days": {"2"},
	}
	var endpoint string
	switch kind {
	case "weather":
		endpoint = weatherEndpoint
		params.Set("current", "temperature_2m,relative_humidity_2m,wind_speed_10m,wind_direction_10m,wind_gusts_10m,cloud_cover,precipitation,weather_code")
		params.Set("hourly", "temperature_2m,wind_speed_10m,shortwave_radiation,precipitation")
		params.Set("daily", "sunrise,sunset,daylight_duration,temperature_2m_max,temperature_2m_min,precipitation_sum")
		params.Set("wind_speed_unit", "kmh")
		params.Set("temperature_unit", "celsius")
	case "air":
		endpoint = airEndpoint
		params.Set("domains", "cams_global")
		params.Set("current", "dust,pm10,pm2_5,aerosol_optical_depth")
		params.Set("hourly", "dust,pm10,pm2_5")
	default:
		return "", fmt.Errorf("unknown feed %q", kind)
	}
	return endpoint + "?" + params.Encode(), nil
}

func fetchJSON(ctx context.Context, client *http.Client, address string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Desert-Signal-CLI/"+version)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("server returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if len(body) > maxResponse {
		return nil, fmt.Errorf("response exceeds %d bytes", maxResponse)
	}
	if !json.Valid(body) {
		return nil, fmt.Errorf("invalid JSON response")
	}
	return body, nil
}

func readFeed(ctx context.Context, client *http.Client, kind string, region Region, offline bool) ([]byte, FeedInfo, error) {
	address, err := feedURL(kind, region)
	if err != nil {
		return nil, FeedInfo{}, err
	}
	if !offline {
		data, err := fetchJSON(ctx, client, address)
		if err != nil {
			return nil, FeedInfo{}, err
		}
		return data, FeedInfo{Source: address, Mode: "live", RetrievedAt: time.Now().UTC()}, nil
	}
	if region.ID == "custom" {
		return nil, FeedInfo{}, fmt.Errorf("offline mode requires a preset region")
	}
	raw, err := archiveFiles.ReadFile("snapshots/" + region.ID + ".json")
	if err != nil {
		return nil, FeedInfo{}, err
	}
	var snapshot struct {
		ID    string `json:"id"`
		Feeds map[string]struct {
			Source      string          `json:"source"`
			RetrievedAt time.Time       `json:"retrieved_at"`
			Data        json.RawMessage `json:"data"`
		} `json:"feeds"`
	}
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return nil, FeedInfo{}, err
	}
	feed, ok := snapshot.Feeds[kind]
	if !ok || snapshot.ID != region.ID || feed.RetrievedAt.IsZero() || len(feed.Data) == 0 {
		return nil, FeedInfo{}, fmt.Errorf("no valid %s archive for %s", kind, region.ID)
	}
	return feed.Data, FeedInfo{Source: feed.Source, Mode: "archive", RetrievedAt: feed.RetrievedAt.UTC()}, nil
}

func validTimestamp(t int64) bool {
	// Restrict values to positive Unix seconds representable in RFC3339.
	return t > 0 && t <= 253402300799
}

func localStamp(t time.Time, loc *time.Location) string {
	return t.In(loc).Format("2006-01-02 15:04 MST")
}

func gridInfo(grid gridResponse, valid int64, feed FeedInfo) (ModelInfo, *time.Location, error) {
	if grid.Latitude == nil || grid.Longitude == nil || !validCoordinate(*grid.Latitude, *grid.Longitude) || !validTimestamp(valid) {
		return ModelInfo{}, nil, fmt.Errorf("invalid model coordinates or timestamp")
	}
	if grid.Timezone == "" {
		return ModelInfo{}, nil, fmt.Errorf("model timezone missing")
	}
	loc, err := time.LoadLocation(grid.Timezone)
	if err != nil {
		return ModelInfo{}, nil, fmt.Errorf("invalid model timezone: %w", err)
	}
	t := time.Unix(valid, 0).UTC()
	return ModelInfo{
		Feed: feed, ValidAt: t, LocalTime: localStamp(t, loc), Timezone: grid.Timezone,
		Latitude: *grid.Latitude, Longitude: *grid.Longitude, ElevationM: grid.Elevation,
	}, loc, nil
}

func valueAt[T any](values []*T, index int) *T {
	if index < 0 || index >= len(values) {
		return nil
	}
	return values[index]
}

// Select at most N hourly values, starting at the first valid timestamp at
// or after the model's current time, preserving chronological order.
func hourlyIndices(times []int64, current int64, hours int) []int {
	if hours <= 0 {
		return nil
	}
	indices := make([]int, 0, len(times))
	for i, t := range times {
		if validTimestamp(t) && t >= current {
			indices = append(indices, i)
		}
	}
	sort.SliceStable(indices, func(i, j int) bool { return times[indices[i]] < times[indices[j]] })
	if len(indices) == 0 {
		return nil
	}
	start := times[indices[0]]
	out := make([]int, 0, hours)
	var previous int64
	for _, i := range indices {
		t := times[i]
		if t >= start+int64(hours)*3600 || len(out) >= hours {
			break
		}
		if t != previous {
			out = append(out, i)
			previous = t
		}
	}
	return out
}

func localEvent(value *int64, loc *time.Location) *time.Time {
	if value == nil || !validTimestamp(*value) {
		return nil
	}
	t := time.Unix(*value, 0).In(loc)
	return &t
}

func parseWeather(raw []byte, feed FeedInfo, region Region, hours int) (*WeatherReport, error) {
	var response weatherResponse
	if err := json.Unmarshal(raw, &response); err != nil {
		return nil, fmt.Errorf("decode weather response: %w", err)
	}
	c := response.Current
	if c == nil || (c.Temperature == nil && c.Humidity == nil && c.Wind == nil && c.Direction == nil &&
		c.Gusts == nil && c.Cloud == nil && c.Precip == nil && c.Code == nil) {
		return nil, fmt.Errorf("weather response has no modeled conditions")
	}
	model, zone, err := gridInfo(response.gridResponse, c.Time, feed)
	if err != nil {
		return nil, err
	}
	report := &WeatherReport{Location: region, Model: model, Current: WeatherNow{
		TemperatureC: c.Temperature, HumidityPct: c.Humidity, WindKMH: c.Wind, WindDirection: c.Direction,
		GustsKMH: c.Gusts, CloudCoverPct: c.Cloud, PrecipMM: c.Precip, IntervalSec: c.Interval,
		Code: c.Code, Description: weatherDescription(c.Code),
	}}
	date := model.ValidAt.In(zone).Format("2006-01-02")
	d := response.Daily
	for i, t := range d.Time {
		if validTimestamp(t) && time.Unix(t, 0).In(zone).Format("2006-01-02") == date {
			report.Day = &DayValues{
				Date: date, Sunrise: localEvent(valueAt(d.Sunrise, i), zone), Sunset: localEvent(valueAt(d.Sunset, i), zone),
				DaylightSec: valueAt(d.Daylight, i), MinC: valueAt(d.Min, i), MaxC: valueAt(d.Max, i), PrecipMM: valueAt(d.Precip, i),
			}
			break
		}
	}
	h := response.Hourly
	for _, i := range hourlyIndices(h.Time, c.Time, hours) {
		t := time.Unix(h.Time[i], 0).UTC()
		report.Forecast = append(report.Forecast, WeatherHour{
			ValidAt: t, LocalTime: localStamp(t, zone), TemperatureC: valueAt(h.Temperature, i),
			WindKMH: valueAt(h.Wind, i), RadiationWM2: valueAt(h.Radiation, i), PrecipMM: valueAt(h.Precip, i),
		})
	}
	if hours > 0 {
		available := false
		for _, row := range report.Forecast {
			if row.TemperatureC != nil || row.WindKMH != nil || row.RadiationWM2 != nil || row.PrecipMM != nil {
				available = true
				break
			}
		}
		if !available {
			return nil, fmt.Errorf("weather response has no available forecast values in range")
		}
	}
	return report, nil
}

func parseDust(raw []byte, feed FeedInfo, region Region, hours int) (*DustReport, error) {
	var response airResponse
	if err := json.Unmarshal(raw, &response); err != nil {
		return nil, fmt.Errorf("decode CAMS response: %w", err)
	}
	c := response.Current
	if c == nil || (c.Dust == nil && c.PM10 == nil && c.PM25 == nil && c.AOD == nil) {
		return nil, fmt.Errorf("CAMS response has no modeled concentrations")
	}
	model, zone, err := gridInfo(response.gridResponse, c.Time, feed)
	if err != nil {
		return nil, err
	}
	report := &DustReport{Location: region, Model: model, Current: DustValues{
		DustUGM3: c.Dust, PM10UGM3: c.PM10, PM25UGM3: c.PM25, AOD: c.AOD,
	}}
	h := response.Hourly
	for _, i := range hourlyIndices(h.Time, c.Time, hours) {
		t := time.Unix(h.Time[i], 0).UTC()
		report.Forecast = append(report.Forecast, DustHour{
			ValidAt: t, LocalTime: localStamp(t, zone), DustUGM3: valueAt(h.Dust, i),
			PM10UGM3: valueAt(h.PM10, i), PM25UGM3: valueAt(h.PM25, i),
		})
	}
	if hours > 0 {
		available := false
		for _, row := range report.Forecast {
			if row.DustUGM3 != nil || row.PM10UGM3 != nil || row.PM25UGM3 != nil {
				available = true
				break
			}
		}
		if !available {
			return nil, fmt.Errorf("CAMS response has no available forecast values in range")
		}
	}
	return report, nil
}

func getWeather(ctx context.Context, client *http.Client, region Region, offline bool, hours int) (*WeatherReport, error) {
	raw, feed, err := readFeed(ctx, client, "weather", region, offline)
	if err != nil {
		return nil, err
	}
	return parseWeather(raw, feed, region, hours)
}

func getDust(ctx context.Context, client *http.Client, region Region, offline bool, hours int) (*DustReport, error) {
	raw, feed, err := readFeed(ctx, client, "air", region, offline)
	if err != nil {
		return nil, err
	}
	return parseDust(raw, feed, region, hours)
}
