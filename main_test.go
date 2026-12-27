// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

func presets(t *testing.T) []Region {
	t.Helper()
	r, err := loadRegions()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRegions(t *testing.T) {
	regions := presets(t)
	if len(regions) != 6 {
		t.Fatalf("got %d regions", len(regions))
	}
	sahara, err := findRegion(regions, "SAHARA")
	if err != nil || sahara.Latitude != 31.25 || sahara.Longitude != 7.5 {
		t.Fatalf("invalid Sahara preset: %+v, %v", sahara, err)
	}
	if _, err := findRegion(regions, "invalid"); err == nil {
		t.Fatal("accepted invalid region")
	}
	for _, coordinates := range [][2]float64{{91, 0}, {0, 181}, {math.NaN(), 0}, {0, math.Inf(1)}} {
		if validCoordinate(coordinates[0], coordinates[1]) {
			t.Fatalf("accepted invalid coordinates: %v", coordinates)
		}
	}
}

func TestFeedURLs(t *testing.T) {
	for _, region := range presets(t) {
		for _, kind := range []string{"weather", "air"} {
			address, err := feedURL(kind, region)
			if err != nil {
				t.Fatal(err)
			}
			u, err := url.Parse(address)
			if err != nil {
				t.Fatal(err)
			}
			q := u.Query()
			lat, _ := strconv.ParseFloat(q.Get("latitude"), 64)
			lon, _ := strconv.ParseFloat(q.Get("longitude"), 64)
			if lat != region.Latitude || lon != region.Longitude || q.Get("timeformat") != "unixtime" || q.Get("timezone") != "auto" {
				t.Errorf("incorrect query for %s: %v", region.ID, q)
			}
			if kind == "air" && (u.Host != "air-quality-api.open-meteo.com" || q.Get("domains") != "cams_global") {
				t.Errorf("invalid CAMS query: %v", u)
			}
			if kind == "weather" && (u.Host != "api.open-meteo.com" || q.Get("wind_speed_unit") != "kmh" || !strings.Contains(q.Get("hourly"), "shortwave_radiation")) {
				t.Errorf("invalid weather query: %v", u)
			}
		}
	}
}

func TestArchiveAllRegions(t *testing.T) {
	ctx := context.Background()
	for _, region := range presets(t) {
		t.Run(region.ID, func(t *testing.T) {
			weather, err := getWeather(ctx, nil, region, true, 24)
			if err != nil {
				t.Fatal(err)
			}
			air, err := getDust(ctx, nil, region, true, 24)
			if err != nil {
				t.Fatal(err)
			}
			if weather.Model.Feed.Mode != "archive" || air.Model.Feed.Mode != "archive" ||
				weather.Model.Feed.RetrievedAt.IsZero() || air.Model.Feed.RetrievedAt.IsZero() ||
				weather.Current.TemperatureC == nil || air.Current.DustUGM3 == nil {
				t.Fatalf("archive provenance or values missing")
			}
			if weather.Location.ID != region.ID || air.Location.ID != region.ID ||
				len(weather.Forecast) == 0 || len(weather.Forecast) > 24 || len(air.Forecast) == 0 || len(air.Forecast) > 24 {
				t.Fatal("invalid location or forecast size")
			}
			if weather.Day == nil || weather.Day.Sunrise == nil || weather.Day.Sunset == nil || weather.Day.Sunset.Before(*weather.Day.Sunrise) {
				t.Fatalf("invalid local day: %+v", weather.Day)
			}
			zone, err := time.LoadLocation(weather.Model.Timezone)
			if err != nil || weather.Day.Date != weather.Model.ValidAt.In(zone).Format("2006-01-02") {
				t.Fatalf("wrong calendar day: %+v", weather.Day)
			}
			for i, hour := range weather.Forecast {
				if hour.ValidAt.Before(weather.Model.ValidAt) || (i > 0 && !hour.ValidAt.After(weather.Forecast[i-1].ValidAt)) {
					t.Fatal("weather forecast timestamps are not increasing")
				}
			}
		})
	}
}

func TestMissingAndZero(t *testing.T) {
	raw := []byte(`{"latitude":0,"longitude":0,"timezone":"UTC","current":{"time":1798368300,"temperature_2m":0,"weather_code":0},"hourly":{"time":[1798370000,1798373600],"temperature_2m":[0,null]}}`)
	weather, err := parseWeather(raw, FeedInfo{}, Region{}, 2)
	if err != nil || weather.Current.TemperatureC == nil || *weather.Current.TemperatureC != 0 ||
		weather.Current.HumidityPct != nil || weather.Current.Description != "Clear sky" ||
		len(weather.Forecast) != 2 || weather.Forecast[1].TemperatureC != nil {
		t.Fatalf("zero or missing weather data mishandled: %+v, %v", weather, err)
	}
	airRaw := []byte(`{"latitude":0,"longitude":0,"timezone":"UTC","current":{"time":1798368300,"dust":0,"pm10":null},"hourly":{"time":[1798370000],"dust":[0]}}`)
	air, err := parseDust(airRaw, FeedInfo{}, Region{}, 1)
	if err != nil || air.Current.DustUGM3 == nil || *air.Current.DustUGM3 != 0 || air.Current.PM10UGM3 != nil {
		t.Fatalf("zero or missing CAMS data mishandled: %+v, %v", air, err)
	}
	if _, err := parseWeather([]byte(`{"latitude":0,"longitude":0,"timezone":"UTC","current":{"time":1798368300}}`), FeedInfo{}, Region{}, 0); err == nil {
		t.Fatal("accepted empty modeled weather")
	}
	if _, err := parseDust([]byte(`{"latitude":0,"longitude":0,"timezone":"UTC","current":{"time":1798368300,"dust":0},"hourly":{"time":[1798370000],"dust":[null]}}`), FeedInfo{}, Region{}, 1); err == nil {
		t.Fatal("accepted a completely missing hourly forecast")
	}
}

func TestHourSelection(t *testing.T) {
	start := int64(1798368000)
	times := []int64{start + 7200, start, start + 3600, start + 3600, start + 10800, start + 100000}
	got := hourlyIndices(times, start+1800, 2)
	if !reflect.DeepEqual(got, []int{2, 0}) {
		t.Fatalf("invalid hourly indices: %v", got)
	}
	if len(hourlyIndices(times, start+200000, 24)) != 0 {
		t.Fatal("accepted forecasts before model time")
	}
}

func TestFormatting(t *testing.T) {
	zero := 0.0
	angle := 270.0
	seconds := float64(10*3600 + 7*60)
	if number(&zero, 1, "") != "0.0" || number(nil, 1, "") != "—" ||
		direction(&angle) != "From W (270°)" || daylight(&seconds) != "10h 07m" ||
		daylight(nil) != "—" || terminalText("x\x1by") != "x y" {
		t.Fatal("invalid formatting")
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestHTTPValidation(t *testing.T) {
	for _, tc := range []struct {
		name      string
		code      int
		body      string
		wantError bool
	}{
		{"valid", 200, `{"ok":true}`, false},
		{"http status", 503, `{"error":"unavailable"}`, true},
		{"bad JSON", 200, "bad", true},
		{"response limit", 200, strings.Repeat(" ", maxResponse+1), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
				if req.Header.Get("User-Agent") != "Desert-Signal-CLI/"+version {
					t.Fatal("missing user agent")
				}
				return &http.Response{StatusCode: tc.code, Body: io.NopCloser(strings.NewReader(tc.body)), Header: make(http.Header)}, nil
			})}
			_, err := fetchJSON(context.Background(), client, "https://example.invalid")
			if (err != nil) != tc.wantError {
				t.Fatalf("got %v, want error %v", err, tc.wantError)
			}
		})
	}
}

// A deterministic HTTP test uses the real bundled source data to exercise
// the live parsing path without depending on external network access.
func fixtureClient(t *testing.T, failAir bool) *http.Client {
	t.Helper()
	regions := presets(t)
	return &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		kind := "weather"
		if strings.Contains(req.URL.Host, "air-quality") {
			kind = "air"
			if failAir {
				return nil, errors.New("simulated CAMS failure")
			}
		}
		q := req.URL.Query()
		lat, _ := strconv.ParseFloat(q.Get("latitude"), 64)
		lon, _ := strconv.ParseFloat(q.Get("longitude"), 64)
		region := regions[0]
		for _, r := range regions {
			if r.Latitude == lat && r.Longitude == lon {
				region = r
				break
			}
		}
		raw, _, err := readFeed(req.Context(), nil, kind, region, true)
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(raw)), Header: make(http.Header)}, nil
	})}
}

func TestCLICompleteCommands(t *testing.T) {
	client := &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("offline test unexpectedly accessed network")
	})}
	for _, args := range [][]string{
		{"regions", "--json"},
		{"weather", "--offline", "--json"},
		{"dust", "--region", "gobi", "--offline", "--json"},
		{"--json", "forecast", "--region", "namib", "--offline", "--hours", "3"},
		{"compare", "--offline", "--json"},
	} {
		var out, diag bytes.Buffer
		if code := run(context.Background(), args, &out, &diag, client); code != 0 || !json.Valid(out.Bytes()) || diag.Len() != 0 {
			t.Fatalf("%v: exit %d: %s (%s)", args, code, out.String(), diag.String())
		}
	}
	for _, args := range [][]string{
		{"regions"}, {"weather", "--offline"}, {"dust", "--offline"}, {"forecast", "--offline", "--hours", "3"}, {"compare", "--offline"},
	} {
		var out, diag bytes.Buffer
		if code := run(context.Background(), args, &out, &diag, client); code != 0 || !strings.Contains(out.String(), "Desert Signal") || diag.Len() != 0 {
			t.Fatalf("%v: exit %d: %s (%s)", args, code, out.String(), diag.String())
		}
		if args[0] != "regions" && !strings.Contains(out.String(), "ARCHIVE") {
			t.Fatalf("missing archive indicator: %v", args)
		}
	}
}

func TestCLIInvalidArguments(t *testing.T) {
	for _, args := range [][]string{
		{"weather", "--region", "unknown"},
		{"weather", "--lat", "0"},
		{"weather", "--lat", "NaN", "--lon", "0"},
		{"weather", "--lat", "0", "--lon", "181"},
		{"dust", "--lat", "0", "--lon", "0", "--offline"},
		{"weather", "--region", "sahara", "--lat", "0", "--lon", "0"},
		{"forecast", "--hours", "25"},
		{"compare", "--region", "gobi"},
		{"unknown"},
	} {
		var out, diag bytes.Buffer
		if code := run(context.Background(), args, &out, &diag, nil); code != 2 || diag.Len() == 0 {
			t.Errorf("%v: exit %d, diagnostics %q", args, code, diag.String())
		}
	}
}

func TestComparisonAndCustomLivePath(t *testing.T) {
	client := fixtureClient(t, false)
	var out, diag bytes.Buffer
	if code := run(context.Background(), []string{"weather", "--lat", "0", "--lon", "0", "--json"}, &out, &diag, client); code != 0 {
		t.Fatalf("custom coordinate path failure %d: %s", code, diag.String())
	}
	var weather WeatherReport
	if err := json.Unmarshal(out.Bytes(), &weather); err != nil || weather.Location.ID != "custom" ||
		weather.Location.Latitude != 0 || weather.Model.Feed.Mode != "live" {
		t.Fatalf("custom coordinate report: %+v, %v", weather, err)
	}
	report := compareSites(context.Background(), client, presets(t), false)
	if report.Mode != "live" || len(report.Sites) != 6 {
		t.Fatalf("bad comparison: %+v", report)
	}
	for i, site := range report.Sites {
		if site.Location.ID != presets(t)[i].ID || site.Weather == nil || site.Air == nil || len(site.Errors) != 0 {
			t.Fatalf("comparison row failed: %+v", site)
		}
	}
}

func TestPartialFailurePreservesData(t *testing.T) {
	client := fixtureClient(t, true)
	for _, command := range []string{"compare", "forecast"} {
		var out, diag bytes.Buffer
		code := run(context.Background(), []string{command, "--json"}, &out, &diag, client)
		if code != 1 || !json.Valid(out.Bytes()) || !strings.Contains(diag.String(), "simulated CAMS failure") {
			t.Fatalf("%s: exit %d, diagnostics %s", command, code, diag.String())
		}
		if command == "compare" {
			var r ComparisonReport
			if err := json.Unmarshal(out.Bytes(), &r); err != nil || len(r.Sites) != 6 {
				t.Fatalf("partial compare decode: %v", err)
			}
			for _, row := range r.Sites {
				if row.Weather == nil || row.Air != nil || row.Errors["air"] == "" {
					t.Fatalf("partial comparison not preserved: %+v", row)
				}
			}
		} else {
			var r ForecastReport
			if err := json.Unmarshal(out.Bytes(), &r); err != nil || r.Site.Weather == nil || r.Site.Air != nil || r.Site.Errors["air"] == "" {
				t.Fatalf("partial forecast not preserved: %+v, %v", r, err)
			}
		}
	}
}
