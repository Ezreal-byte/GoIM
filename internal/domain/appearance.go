package domain

import (
	"encoding/json"
	"slices"
)

func ColorSchemes() [6]string {
	return [6]string{"light", "dark", "cobalt", "pine", "crimson", "warm"}
}

func ValidColorScheme(value string) bool {
	schemes := ColorSchemes()
	return slices.Contains(schemes[:], value)
}

// UnmarshalJSON carries the old wallpaper overlay strength forward as a
// transparency percentage, and migrates legacy classic+theme pairs into the
// flat 6-theme scheme list.
func (s *Settings) UnmarshalJSON(data []byte) error {
	type settingsValue Settings
	var wire struct {
		settingsValue
		BackgroundShade int
	}
	wire.BackgroundTransparency = -1
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	if wire.BackgroundTransparency == -1 {
		shade := min(max(wire.BackgroundShade, 0), 100)
		wire.BackgroundTransparency = 60 + (11*shade+50)/100
		if wire.Theme == "dark" {
			wire.BackgroundTransparency = 63 + (32*shade+50)/100
		}
	}
	if wire.ColorScheme == "" || wire.ColorScheme == "classic" || !ValidColorScheme(wire.ColorScheme) {
		if wire.Theme == "dark" {
			wire.ColorScheme = "dark"
		} else {
			wire.ColorScheme = "light"
		}
	}
	if wire.ColorScheme == "dark" {
		wire.Theme = "dark"
	} else {
		wire.Theme = "light"
	}
	*s = Settings(wire.settingsValue)
	return nil
}
