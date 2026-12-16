package projectmemory

import (
	"encoding/json"
	"time"
)

// AutomaticEnabled is off unless a workspace explicitly turns it on.
func AutomaticEnabled(settings []byte) bool {
	var values map[string]any
	_ = json.Unmarshal(settings, &values)
	return values["project_memory_enabled"] == true
}

// ManagerRuntimeID returns the runtime a workspace selected to run its memory
// manager. An empty value means memory extraction stays disabled.
func ManagerRuntimeID(settings []byte) (string, bool) {
	var values map[string]any
	_ = json.Unmarshal(settings, &values)
	id, ok := values["memory_manager_runtime_id"].(string)
	return id, ok && id != ""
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
