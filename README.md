# Desert Signal CLI

Desert Signal CLI is a standalone Go terminal utility for exploring arid
environments using real atmospheric model data. It complements the
Desert Signal web observatory without requiring a browser or server.

## Features

- Six predefined desert observation sites, with custom coordinates supported.
- Current modeled weather: temperature, relative humidity, wind direction
  and speed, gusts, cloud cover, precipitation, sunrise, sunset and daylight.
- CAMS global modeled dust, PM10, PM2.5 and aerosol optical depth.
- Hourly weather, wind, solar radiation, precipitation and atmospheric
  composition forecasts.
- Side-by-side comparison of the six preset regions.
- Human-readable terminal output, JSON export, site-local time and UTC
  provenance timestamps.
- Explicit offline archive mode using dated, genuine feed snapshots.
- Independent provider requests, bounded comparison concurrency, HTTP
  status checks, response size limits, timeout and missing-value handling.
- Native Go standard library only. No external dependencies.

## Build and install

Go 1.22 or newer and optionally Make.

```bash
go build -o desert-signal .
./desert-signal --help
```

Or:

```bash
make
./desert-signal version
sudo make install
```

The Makefile builds a native executable called `desert-signal` and installs
it to `/usr/local/bin` by default. Override `PREFIX`, `BINDIR` or `DESTDIR`
if required. Run `make uninstall` to remove it. Root privileges are not
required to run the CLI.

## Commands

```bash
desert-signal regions
desert-signal weather --region sahara
desert-signal dust --region gobi
desert-signal forecast --region atacama
desert-signal forecast --region namib --hours 12
desert-signal compare
```

The default region is Sahara. All presets use the same coordinates as the
Desert Signal web edition:

| Region ID | Observation site | Latitude | Longitude |
| --- | --- | ---: | ---: |
| sahara | Grand Erg Oriental, Algeria/Tunisia | 31.2500 | 7.5000 |
| arabian | Rub’ al Khali, Arabian Peninsula | 20.2500 | 50.5500 |
| namib | Sossusvlei, Namibia | -24.7300 | 15.2900 |
| atacama | Salar de Atacama region, Chile | -23.8600 | -69.1000 |
| gobi | Khongoryn Els region, Mongolia | 43.7500 | 102.2500 |
| mojave | Death Valley region, United States | 36.2400 | -116.8200 |

Use both latitude and longitude for a custom site (decimal degrees).
Custom coordinates and `--region` are mutually exclusive.

```bash
desert-signal weather --lat 25.0 --lon 45.0
desert-signal dust --lat -23.5 --lon -68.5
desert-signal forecast --lat 25.0 --lon 45.0 --hours 6
```

The forecast window is 1–24 hours. Each provider's forecast begins at its
first available hourly timestamp at or after its current model time.
Weather and CAMS windows are shown separately because the model time and
grid can differ; missing hours or values are not interpolated.

## JSON output

All data commands, including `regions`, support `--json`. Use normal
shell redirection to save a report:

```bash
desert-signal weather --region namib --json
desert-signal compare --json > deserts.json
desert-signal forecast --region sahara --hours 6 --json > forecast.json
```

JSON uses UTC RFC3339 timestamps for retrieval and model validity, a
separate formatted local time and timezone, explicit units in numeric
field names, and `null` when a measurement is unavailable. Successful
JSON output is not mixed with diagnostic text. The common flags
`--json` and `--offline` may also precede the command.

## Offline mode

```bash
desert-signal weather --offline --region arabian
desert-signal dust --offline --region gobi
desert-signal forecast --offline --region atacama --hours 6
desert-signal compare --offline
```

The binary includes genuine source snapshots originally retrieved on
27 December 2026 (UTC), with original model timestamps preserved.
Archive mode is explicitly labeled in terminal and JSON output. It
provides data for the six preset locations only. There is no automatic
fallback to archived data on network failure.

## Data and accuracy

- [Open-Meteo Forecast API](https://open-meteo.com/en/docs) provides
  modeled current and hourly weather, shortwave solar radiation, daily
  sunrise/sunset and daylight duration.
- [Open-Meteo Air Quality API](https://open-meteo.com/en/docs/air-quality-api)
  uses the [Copernicus Atmosphere Monitoring Service (CAMS)](https://atmosphere.copernicus.eu/)
  global atmospheric composition forecast. The grid is regional-scale
  (approximately 45 km in the documented global forecast). The provider
  dust variable is described as Saharan dust near the surface. It is not
  a direct local dust or dust-storm observation; dust and particulate
  estimates are separate fields and should not be added together.

Weather and air composition are **model estimates**, not on-site
instrument measurements. Shortwave radiation is the hourly mean over
the preceding hour. Forecast precipitation is the provider's corresponding
hourly or daily sum. The CLI shows both the requested observation
coordinates and each provider's model grid coordinates.

Live mode indicates successful retrieval from a provider, not that the
model time necessarily matches the current instant. The comparison
includes each source's own valid time in UTC, and JSON retains complete
dates and retrieval provenance. No navigation, emergency alerts,
air-quality warnings or operational meteorological decisions are intended.

The free hosted Open-Meteo API is intended for noncommercial use; review
[commercial API terms and pricing](https://open-meteo.com/en/pricing) before
commercial deployment. Provider terms, coverage, quotas and availability
can change. The comparison makes two provider requests per preset site
(12 requests), bounded to a maximum of six concurrent requests.

## Exit codes and partial results

- 0 — successful report.
- 1 — retrieval, model data or output failure.
- 2 — invalid command or arguments.

Weather and dust commands fail independently. Forecast and comparison
preserve successful provider results if another request fails, return
exit status 1, and print diagnostics to standard error. JSON contains
per-site error descriptions and null unavailable provider records.

## Development

```text
main.go       Command dispatch, argument validation, concurrency
regions.go    Preset sites and coordinate validation
feeds.go      HTTP, embedded archives, model parsing and time conversion
output.go     Human-readable terminal reports
main_test.go  Unit and CLI tests with genuine and simulated feed responses
snapshots/    Dated real provider data and preset coordinates
Makefile      Build, test, vet and installation targets
LICENSE       GNU GPL version 3
```

```bash
make test
make vet
go test -cover ./...
```

## License

The original Desert Signal CLI source code is licensed under the GNU
General Public License, version 3 (GPL-3.0-only). See LICENSE.

The bundled Open-Meteo and CAMS model data retain their source attribution
and applicable provider terms. No provider endorsement is implied.
