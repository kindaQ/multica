package projectmemory

import (
	"encoding/json"
	"time"
)

// AutomaticEnabled defaults to enabled for workspaces without an explicit setting.
func AutomaticEnabled(settings []byte) bool {
	var values map[string]any
	_ = json.Unmarshal(settings, &values)
	return values["project_memory_enabled"] != false
}

// IdleDuration defaults to three hours for existing workspaces.
func IdleDuration(settings []byte) time.Duration {
	var values map[string]any
	_ = json.Unmarshal(settings, &values)
	if hours, ok := values["memory_idle_hours"].(float64); ok && hours >= 1 && hours <= 48 && hours == float64(int(hours)) {
		return time.Duration(hours) * time.Hour
	}
	return 3 * time.Hour
}
