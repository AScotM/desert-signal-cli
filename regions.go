// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

//go:embed snapshots/*.json
var archiveFiles embed.FS

type Region struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Site      string  `json:"site,omitempty"`
	Area      string  `json:"region,omitempty"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

func validCoordinate(lat, lon float64) bool {
	return !math.IsNaN(lat) && !math.IsInf(lat, 0) && lat >= -90 && lat <= 90 &&
		!math.IsNaN(lon) && !math.IsInf(lon, 0) && lon >= -180 && lon <= 180
}

// The region list is the same one used by Desert Signal's web edition.
func loadRegions() ([]Region, error) {
	data, err := archiveFiles.ReadFile("snapshots/regions.json")
	if err != nil {
		return nil, err
	}
	var entries []struct {
		ID   string  `json:"id"`
		Name string  `json:"name"`
		Site string  `json:"site"`
		Area string  `json:"region"`
		Lat  float64 `json:"lat"`
		Lon  float64 `json:"lon"`
	}
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, err
	}
	regions := make([]Region, 0, len(entries))
	seen := make(map[string]bool)
	for _, entry := range entries {
		if entry.ID == "" || seen[entry.ID] || !validCoordinate(entry.Lat, entry.Lon) {
			return nil, fmt.Errorf("invalid preset region %q", entry.ID)
		}
		seen[entry.ID] = true
		regions = append(regions, Region{
			ID: entry.ID, Name: entry.Name, Site: entry.Site, Area: entry.Area,
			Latitude: entry.Lat, Longitude: entry.Lon,
		})
	}
	if len(regions) == 0 {
		return nil, fmt.Errorf("no preset regions")
	}
	return regions, nil
}

func findRegion(regions []Region, id string) (Region, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	for _, region := range regions {
		if region.ID == id {
			return region, nil
		}
	}
	return Region{}, fmt.Errorf("unknown region %q; run desert-signal regions", id)
}
