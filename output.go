// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"fmt"
	"io"
	"math"
	"strings"
	"text/tabwriter"
	"time"
)

func terminalText(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 32 || (r >= 127 && r <= 159) {
			return ' '
		}
		return r
	}, s)
}

func number(value *float64, digits int, units string) string {
	if value == nil {
		return "—"
	}
	return fmt.Sprintf("%.*f%s", digits, *value, units)
}

func utcStamp(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04:05 UTC")
}

func heading(w io.Writer, title string) {
	fmt.Fprintf(w, "Desert Signal | %s\n%s\n", title, strings.Repeat("-", 65))
}

func field(w io.Writer, label, value string) {
	fmt.Fprintf(w, "  %-27s %s\n", label, value)
}

func locationLabel(region Region) string {
	label := region.Name
	if region.Site != "" {
		label += " / " + region.Site
	}
	return label
}

func coordinates(lat, lon float64) string {
	return fmt.Sprintf("%.4f°, %.4f° (lat, lon)", lat, lon)
}

func printLocation(w io.Writer, region Region) {
	field(w, "Observation site", locationLabel(region))
	if region.Area != "" {
		field(w, "Region", region.Area)
	}
	field(w, "Requested coordinates", coordinates(region.Latitude, region.Longitude))
}

func printModel(w io.Writer, model ModelInfo) {
	mode := "Retrieved from source"
	if model.Feed.Mode == "archive" {
		mode = "ARCHIVE (bundled snapshot, not current)"
	}
	field(w, "Data mode", mode)
	field(w, "Retrieved at", utcStamp(model.Feed.RetrievedAt))
	field(w, "Model valid time", utcStamp(model.ValidAt))
	field(w, "Local model time", model.LocalTime+" ("+model.Timezone+")")
	field(w, "Model grid coordinates", coordinates(model.Latitude, model.Longitude))
	if model.ElevationM != nil {
		field(w, "Model grid elevation", number(model.ElevationM, 0, " m"))
	}
}

func weatherDescription(code *int) string {
	if code == nil {
		return "Unavailable"
	}
	switch *code {
	case 0:
		return "Clear sky"
	case 1:
		return "Mainly clear"
	case 2:
		return "Partly cloudy"
	case 3:
		return "Overcast"
	case 45, 48:
		return "Fog"
	case 51, 53, 55, 56, 57:
		return "Drizzle"
	case 61, 63, 65, 66, 67, 80, 81, 82:
		return "Rain"
	case 71, 73, 75, 77, 85, 86:
		return "Snow"
	case 95, 96, 99:
		return "Thunderstorm"
	default:
		return "Unrecognized weather code"
	}
}

func direction(value *float64) string {
	if value == nil {
		return "—"
	}
	names := []string{"N", "NNE", "NE", "ENE", "E", "ESE", "SE", "SSE", "S", "SSW", "SW", "WSW", "W", "WNW", "NW", "NNW"}
	angle := math.Mod(math.Mod(*value, 360)+360, 360)
	return fmt.Sprintf("From %s (%.0f°)", names[int(math.Round(angle/22.5))%16], angle)
}

func daylight(value *float64) string {
	if value == nil || *value < 0 || *value > 86400 {
		return "—"
	}
	minutes := int(math.Round(*value / 60))
	return fmt.Sprintf("%dh %02dm", minutes/60, minutes%60)
}

func eventTime(value *time.Time) string {
	if value == nil {
		return "—"
	}
	return value.Format("15:04 MST")
}

func table(w io.Writer) *tabwriter.Writer {
	return tabwriter.NewWriter(w, 0, 4, 3, ' ', 0)
}

func printRegions(w io.Writer, regions []Region) {
	heading(w, "Observation sites")
	t := table(w)
	fmt.Fprintln(t, "ID\tDESERT\tSITE\tLATITUDE\tLONGITUDE\tREGION")
	for _, r := range regions {
		fmt.Fprintf(t, "%s\t%s\t%s\t%.4f\t%.4f\t%s\n", r.ID, r.Name, r.Site, r.Latitude, r.Longitude, r.Area)
	}
	_ = t.Flush()
}

func printWeather(w io.Writer, r *WeatherReport) {
	heading(w, "Surface conditions | Open-Meteo")
	printLocation(w, r.Location)
	printModel(w, r.Model)
	fmt.Fprintln(w, "\nCurrent modeled conditions")
	field(w, "Conditions", r.Current.Description)
	field(w, "Air temperature (2 m)", number(r.Current.TemperatureC, 1, " °C"))
	field(w, "Relative humidity (2 m)", number(r.Current.HumidityPct, 0, " %"))
	field(w, "Wind speed (10 m)", number(r.Current.WindKMH, 1, " km/h"))
	field(w, "Wind direction", direction(r.Current.WindDirection))
	field(w, "Wind gusts (10 m)", number(r.Current.GustsKMH, 1, " km/h"))
	field(w, "Cloud cover", number(r.Current.CloudCoverPct, 0, " %"))
	field(w, "Interval precipitation", number(r.Current.PrecipMM, 1, " mm"))
	if r.Current.IntervalSec > 0 {
		field(w, "Current model interval", fmt.Sprintf("%d seconds", r.Current.IntervalSec))
	}
	if r.Day != nil {
		fmt.Fprintln(w, "\nLocal solar day | "+r.Day.Date)
		field(w, "Sunrise", eventTime(r.Day.Sunrise))
		field(w, "Sunset", eventTime(r.Day.Sunset))
		field(w, "Daylight duration", daylight(r.Day.DaylightSec))
		field(w, "Forecast daily minimum", number(r.Day.MinC, 1, " °C"))
		field(w, "Forecast daily maximum", number(r.Day.MaxC, 1, " °C"))
		field(w, "Forecast precipitation", number(r.Day.PrecipMM, 1, " mm"))
	}
	fmt.Fprintln(w, "\nModel estimates, not direct on-site observations.")
}

func printDust(w io.Writer, r *DustReport) {
	heading(w, "Air & aerosols | Open-Meteo / CAMS global")
	printLocation(w, r.Location)
	printModel(w, r.Model)
	fmt.Fprintln(w, "\nModeled atmospheric composition")
	field(w, "Dust concentration", number(r.Current.DustUGM3, 1, " µg/m³"))
	field(w, "PM10", number(r.Current.PM10UGM3, 1, " µg/m³"))
	field(w, "PM2.5", number(r.Current.PM25UGM3, 1, " µg/m³"))
	field(w, "Aerosol optical depth", number(r.Current.AOD, 2, " (550 nm)"))
	fmt.Fprintln(w, "\nRegional-scale model. Dust and particulate estimates are separate fields;")
	fmt.Fprintln(w, "not a local air-quality or dust-storm warning.")
}

func printForecast(w io.Writer, r ForecastReport) {
	heading(w, "Hourly model outlook")
	printLocation(w, r.Site.Location)
	field(w, "Requested window", fmt.Sprintf("%d hours from each feed's next hourly timestamp", r.RequestedHours))
	if s := r.Site.Weather; s != nil {
		fmt.Fprintln(w, "\nWeather and solar radiation | Open-Meteo")
		printModel(w, s.Model)
		t := table(w)
		fmt.Fprintln(t, "\nLOCAL TIME\tTEMP °C\tWIND km/h\tSOLAR W/m²\tPRECIP mm")
		for _, hour := range s.Forecast {
			fmt.Fprintf(t, "%s\t%s\t%s\t%s\t%s\n", hour.LocalTime, number(hour.TemperatureC, 1, ""),
				number(hour.WindKMH, 1, ""), number(hour.RadiationWM2, 0, ""), number(hour.PrecipMM, 1, ""))
		}
		_ = t.Flush()
		fmt.Fprintln(w, "Solar radiation is the shortwave mean over the preceding hour.")
	} else {
		fmt.Fprintln(w, "\nWeather forecast unavailable.")
	}
	if s := r.Site.Air; s != nil {
		fmt.Fprintln(w, "\nAtmospheric composition | Open-Meteo / CAMS global")
		printModel(w, s.Model)
		t := table(w)
		fmt.Fprintln(t, "\nLOCAL TIME\tDUST µg/m³\tPM10 µg/m³\tPM2.5 µg/m³")
		for _, hour := range s.Forecast {
			fmt.Fprintf(t, "%s\t%s\t%s\t%s\n", hour.LocalTime, number(hour.DustUGM3, 1, ""),
				number(hour.PM10UGM3, 1, ""), number(hour.PM25UGM3, 1, ""))
		}
		_ = t.Flush()
	} else {
		fmt.Fprintln(w, "\nAtmospheric composition forecast unavailable.")
	}
	fmt.Fprintln(w, "\nWeather and CAMS windows are independent; model times and grids may differ.")
}

func printComparison(w io.Writer, report ComparisonReport) {
	heading(w, "Six-desert comparison")
	if report.Mode == "archive" {
		fmt.Fprintln(w, "ARCHIVE — bundled dated snapshots; not current conditions.")
	} else {
		fmt.Fprintln(w, "Live retrieval — model valid times shown in UTC.")
	}
	fmt.Fprintln(w, "Temperature in °C, humidity in %, wind in km/h, concentrations in µg/m³.")
	t := table(w)
	fmt.Fprintln(t, "\nREGION\tTEMP\tHUM\tWIND\tDUST\tPM10\tPM2.5\tWEATHER UTC\tAIR UTC")
	for _, site := range report.Sites {
		var temp, humidity, wind, dust, pm10, pm25 *float64
		weatherTime, airTime := "—", "—"
		if site.Weather != nil {
			temp, humidity, wind = site.Weather.Current.TemperatureC, site.Weather.Current.HumidityPct, site.Weather.Current.WindKMH
			weatherTime = site.Weather.Model.ValidAt.UTC().Format("01-02 15:04")
		}
		if site.Air != nil {
			dust, pm10, pm25 = site.Air.Current.DustUGM3, site.Air.Current.PM10UGM3, site.Air.Current.PM25UGM3
			airTime = site.Air.Model.ValidAt.UTC().Format("01-02 15:04")
		}
		fmt.Fprintf(t, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			site.Location.Name, number(temp, 1, ""), number(humidity, 0, ""), number(wind, 1, ""),
			number(dust, 1, ""), number(pm10, 1, ""), number(pm25, 1, ""), weatherTime, airTime)
	}
	_ = t.Flush()
	fmt.Fprintln(w, "\nUTC format: MM-DD HH:MM; — = unavailable. Full times and provenance in --json.")
	fmt.Fprintln(w, "Model values are not direct observations; the feeds are not necessarily synchronized.")
}
