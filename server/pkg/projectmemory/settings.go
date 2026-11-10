package projectmemory

import "encoding/json"

// AutomaticEnabled defaults to enabled for workspaces without an explicit setting.
func AutomaticEnabled(settings []byte) bool {
	var values map[string]any
	_ = json.Unmarshal(settings, &values)
	return values["project_memory_enabled"] != false
}
