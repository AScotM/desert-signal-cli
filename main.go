// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"time"
)

const version = "1.0.0"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	client := &http.Client{Timeout: 20 * time.Second}
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr, client)
	stop()
	os.Exit(code)
}

func usage(w io.Writer) {
	fmt.Fprintln(w, `Desert Signal CLI 1.0.0 — Arid environments observatory

Usage:
  desert-signal <command> [options]

Commands:
  regions    List all six preset observation sites
  weather    Modeled current weather, wind and daily daylight
  dust       CAMS modeled dust, PM10, PM2.5 and optical depth
  forecast   Hourly weather, solar radiation and atmospheric dust
  compare    Compare current modeled conditions across all six sites
  version    Show version
  help       Show this help

Data commands support --json. Network commands also support --offline.
Default location: Sahara (Grand Erg Oriental).

Examples:
  desert-signal weather --region sahara
  desert-signal dust --region gobi
  desert-signal forecast --region atacama --hours 12
  desert-signal weather --lat 25.0 --lon 45.0
  desert-signal compare --offline
  desert-signal compare --json

Run desert-signal <command> --help for command-specific options.`)
}

type options struct {
	jsonOutput bool
	offline    bool
	region     string
	lat        float64
	lon        float64
	hours      int
}

func commandFlags(name, description string, out io.Writer, network, location bool) (*flag.FlagSet, *options) {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(out)
	opts := &options{}
	flags.BoolVar(&opts.jsonOutput, "json", false, "Write structured JSON")
	if network {
		flags.BoolVar(&opts.offline, "offline", false, "Read bundled dated snapshots; make no network requests")
	}
	if location {
		flags.StringVar(&opts.region, "region", "sahara", "Preset region ID (see regions command)")
		flags.Float64Var(&opts.lat, "lat", 0, "Custom latitude in degrees; requires --lon")
		flags.Float64Var(&opts.lon, "lon", 0, "Custom longitude in degrees; requires --lat")
	}
	flags.Usage = func() {
		fmt.Fprintf(out, "Usage: desert-signal %s [options]\n\n%s\n\n", name, description)
		flags.PrintDefaults()
	}
	return flags, opts
}

func parseFlags(flags *flag.FlagSet, args []string) error {
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	return nil
}

func locationFor(flags *flag.FlagSet, opts *options, regions []Region) (Region, error) {
	var latSet, lonSet, regionSet bool
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "lat":
			latSet = true
		case "lon":
			lonSet = true
		case "region":
			regionSet = true
		}
	})
	if latSet != lonSet {
		return Region{}, fmt.Errorf("--lat and --lon must be supplied together")
	}
	if latSet {
		if regionSet {
			return Region{}, fmt.Errorf("use either --region or --lat and --lon, not both")
		}
		if opts.offline {
			return Region{}, fmt.Errorf("offline mode requires a preset region")
		}
		if !validCoordinate(opts.lat, opts.lon) {
			return Region{}, fmt.Errorf("coordinates must be finite: latitude -90 to 90, longitude -180 to 180")
		}
		return Region{ID: "custom", Name: "Custom location", Latitude: opts.lat, Longitude: opts.lon}, nil
	}
	return findRegion(regions, opts.region)
}

type SiteReport struct {
	Location Region            `json:"location"`
	Weather  *WeatherReport    `json:"weather"`
	Air      *DustReport       `json:"air"`
	Errors   map[string]string `json:"errors,omitempty"`
}

type ForecastReport struct {
	RequestedHours int        `json:"requested_hours"`
	Site           SiteReport `json:"site"`
}

type ComparisonReport struct {
	Mode  string       `json:"mode"`
	Sites []SiteReport `json:"sites"`
}

// Weather and air quality are independent providers. Preserve successful data
// even if the other request fails, without pretending a missing value is zero.
func retrieveSite(ctx context.Context, client *http.Client, region Region, offline bool, hours int) SiteReport {
	var weather *WeatherReport
	var air *DustReport
	var weatherErr, airErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		weather, weatherErr = getWeather(ctx, client, region, offline, hours)
	}()
	go func() {
		defer wg.Done()
		air, airErr = getDust(ctx, client, region, offline, hours)
	}()
	wg.Wait()
	report := SiteReport{Location: region, Weather: weather, Air: air}
	if weatherErr != nil || airErr != nil {
		report.Errors = make(map[string]string)
		if weatherErr != nil {
			report.Errors["weather"] = weatherErr.Error()
		}
		if airErr != nil {
			report.Errors["air"] = airErr.Error()
		}
	}
	return report
}

// Limit comparison to three concurrent sites (at most six concurrent HTTP
// requests), preserve the preset ordering, and report individual failures.
func compareSites(ctx context.Context, client *http.Client, regions []Region, offline bool) ComparisonReport {
	mode := "live"
	if offline {
		mode = "archive"
	}
	report := ComparisonReport{Mode: mode, Sites: make([]SiteReport, len(regions))}
	semaphore := make(chan struct{}, 3)
	var wg sync.WaitGroup
	for i, region := range regions {
		wg.Add(1)
		go func(i int, region Region) {
			defer wg.Done()
			select {
			case semaphore <- struct{}{}:
				defer func() { <-semaphore }()
				report.Sites[i] = retrieveSite(ctx, client, region, offline, 0)
			case <-ctx.Done():
				report.Sites[i] = SiteReport{Location: region, Errors: map[string]string{
					"weather": ctx.Err().Error(), "air": ctx.Err().Error(),
				}}
			}
		}(i, region)
	}
	wg.Wait()
	return report
}

func emit(w io.Writer, opts *options, report any, human func(io.Writer)) error {
	if opts.jsonOutput {
		encoder := json.NewEncoder(w)
		encoder.SetIndent("", "  ")
		return encoder.Encode(report)
	}
	var buffer bytes.Buffer
	human(&buffer)
	_, err := buffer.WriteTo(w)
	return err
}

func reportErrors(w io.Writer, report SiteReport) bool {
	for _, key := range []string{"weather", "air"} {
		if message, ok := report.Errors[key]; ok {
			fmt.Fprintf(w, "desert-signal: %s %s: %s\n", report.Location.ID, key, terminalText(message))
		}
	}
	return len(report.Errors) > 0
}

func run(ctx context.Context, args []string, out, errOut io.Writer, client *http.Client) int {
	if len(args) == 0 || (len(args) == 1 && (args[0] == "--help" || args[0] == "-h" || args[0] == "help")) {
		usage(out)
		return 0
	}

	// Permit common flags either before or after a subcommand.
	var leading []string
	for len(args) > 0 && (args[0] == "--json" || args[0] == "--offline") {
		leading = append(leading, args[0])
		args = args[1:]
	}
	if len(args) == 0 {
		fmt.Fprintln(errOut, "desert-signal: command required")
		return 2
	}
	command := args[0]
	args = append(append([]string{}, leading...), args[1:]...)
	if command == "version" || command == "--version" || command == "-v" {
		if len(args) != 0 {
			fmt.Fprintln(errOut, "desert-signal: version takes no arguments")
			return 2
		}
		fmt.Fprintf(out, "desert-signal-cli %s\n", version)
		return 0
	}
	if command == "help" {
		if len(args) != 1 || args[0] == "help" {
			fmt.Fprintln(errOut, "Usage: desert-signal help <command>")
			return 2
		}
		return run(ctx, []string{args[0], "--help"}, out, errOut, client)
	}
	fail := func(code int, err error) int {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(errOut, "desert-signal: %s: %s\n", command, terminalText(err.Error()))
		return code
	}
	regions, err := loadRegions()
	if err != nil {
		return fail(1, err)
	}

	switch command {
	case "regions":
		flags, opts := commandFlags(command, "List preset desert observation sites.", errOut, false, false)
		if err := parseFlags(flags, args); err != nil {
			return fail(2, err)
		}
		if err := emit(out, opts, regions, func(w io.Writer) { printRegions(w, regions) }); err != nil {
			return fail(1, err)
		}

	case "weather", "dust", "forecast":
		description := map[string]string{
			"weather":  "Modeled weather and local solar-day information.",
			"dust":     "CAMS global modeled dust and particulate concentrations.",
			"forecast": "Hourly model forecasts for weather and atmospheric composition.",
		}[command]
		flags, opts := commandFlags(command, description, errOut, true, true)
		if command == "forecast" {
			flags.IntVar(&opts.hours, "hours", 24, "Forecast window in hours (1–24)")
		}
		if err := parseFlags(flags, args); err != nil {
			return fail(2, err)
		}
		region, err := locationFor(flags, opts, regions)
		if err != nil {
			return fail(2, err)
		}
		switch command {
		case "weather":
			report, err := getWeather(ctx, client, region, opts.offline, 0)
			if err != nil {
				return fail(1, err)
			}
			if err := emit(out, opts, report, func(w io.Writer) { printWeather(w, report) }); err != nil {
				return fail(1, err)
			}
		case "dust":
			report, err := getDust(ctx, client, region, opts.offline, 0)
			if err != nil {
				return fail(1, err)
			}
			if err := emit(out, opts, report, func(w io.Writer) { printDust(w, report) }); err != nil {
				return fail(1, err)
			}
		case "forecast":
			if opts.hours < 1 || opts.hours > 24 {
				return fail(2, fmt.Errorf("--hours must be between 1 and 24"))
			}
			report := ForecastReport{RequestedHours: opts.hours, Site: retrieveSite(ctx, client, region, opts.offline, opts.hours)}
			if err := emit(out, opts, report, func(w io.Writer) { printForecast(w, report) }); err != nil {
				return fail(1, err)
			}
			if reportErrors(errOut, report.Site) {
				return 1
			}
		}

	case "compare":
		flags, opts := commandFlags(command, "Compare all six observation sites; model times may differ.", errOut, true, false)
		if err := parseFlags(flags, args); err != nil {
			return fail(2, err)
		}
		report := compareSites(ctx, client, regions, opts.offline)
		if err := emit(out, opts, report, func(w io.Writer) { printComparison(w, report) }); err != nil {
			return fail(1, err)
		}
		failed := false
		for _, site := range report.Sites {
			if reportErrors(errOut, site) {
				failed = true
			}
		}
		if failed {
			return 1
		}

	default:
		fmt.Fprintf(errOut, "desert-signal: unknown command %q\nUse desert-signal --help to list commands.\n", command)
		return 2
	}
	return 0
}
