package lark

import (
	"encoding/json"
	"strings"
)

const (
	WorkspaceSettingsControlPhrasesKey = "feishu_control_phrases"
	ControlActionProgressOverview      = "progress_overview"
)

type ControlPhrase struct {
	Phrase string `json:"phrase"`
	Action string `json:"action"`
}

var defaultControlPhrases = []ControlPhrase{
	{Phrase: "当前进展", Action: ControlActionProgressOverview},
}

func ControlPhrasesFromSettings(settings []byte) []ControlPhrase {
	if len(settings) == 0 {
		return defaultControlPhrases
	}
	var stored map[string]json.RawMessage
	if err := json.Unmarshal(settings, &stored); err != nil {
		return defaultControlPhrases
	}
	raw, ok := stored[WorkspaceSettingsControlPhrasesKey]
	if !ok {
		return defaultControlPhrases
	}
	var configured []ControlPhrase
	if err := json.Unmarshal(raw, &configured); err != nil {
		return defaultControlPhrases
	}
	phrases := make([]ControlPhrase, 0, len(configured))
	seen := make(map[string]bool, len(configured))
	for _, item := range configured {
		phrase := strings.TrimSpace(item.Phrase)
		action := strings.TrimSpace(item.Action)
		if phrase == "" || action == "" || seen[strings.ToLower(phrase)] {
			continue
		}
		seen[strings.ToLower(phrase)] = true
		phrases = append(phrases, ControlPhrase{Phrase: phrase, Action: action})
	}
	if len(phrases) == 0 {
		return defaultControlPhrases
	}
	return phrases
}

func MatchControlPhrase(text string, phrases []ControlPhrase) (string, bool) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "", false
	}
	for _, item := range phrases {
		if strings.EqualFold(trimmed, item.Phrase) {
			return item.Action, true
		}
	}
	return "", false
}
