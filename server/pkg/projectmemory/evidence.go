package projectmemory

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/multica-ai/multica/server/pkg/redact"
)

const EvidenceTokenBudget = 16000
const ToolOutputTokenBudget = 2000

type Evidence struct {
	ID      string          `json:"message_id,omitempty"`
	TaskID  string          `json:"task_id,omitempty"`
	Content json.RawMessage `json:"content"`
}

var inlineMedia = regexp.MustCompile(`(?i)data:(?:image|audio)/[^\s"<>]+`)

// EstimateTokens uses three ASCII characters or one non-ASCII rune per token.
// The estimate deliberately leaves room for the provider's tokenizer differences.
func EstimateTokens(text string) int {
	ascii, other := 0, 0
	for _, r := range text {
		if r < utf8.RuneSelf {
			ascii++
		} else {
			other++
		}
	}
	return (ascii+2)/3 + other
}

func trimTokens(text string, budget int) string {
	if EstimateTokens(text) <= budget {
		return text
	}
	units := 0
	var out strings.Builder
	for _, r := range text {
		cost := 3
		if r < utf8.RuneSelf {
			cost = 1
		}
		if units+cost > (budget-32)*3 {
			break
		}
		out.WriteRune(r)
		units += cost
	}
	return out.String() + "\n[truncated; request source details when needed]"
}

func sanitizeEvidence(body []byte, fieldBudget, outputBudget int) json.RawMessage {
	var value any
	if json.Unmarshal(body, &value) != nil {
		return json.RawMessage(`{}`)
	}
	var clean func(any, int) any
	clean = func(v any, budget int) any {
		switch x := v.(type) {
		case string:
			return trimTokens(redact.Text(inlineMedia.ReplaceAllString(x, "[media omitted]")), budget)
		case map[string]any:
			kind, _ := x["type"].(string)
			lower := strings.ToLower(kind)
			if strings.Contains(lower, "image") {
				return map[string]any{"type": "text", "text": "[image omitted]"}
			}
			if strings.Contains(lower, "audio") {
				return map[string]any{"type": "text", "text": "[audio omitted]"}
			}
			for k, child := range x {
				key := strings.ToLower(k)
				sensitive := false
				for _, word := range []string{"password", "passwd", "secret", "authorization", "cookie", "api_key", "apikey", "access_token", "refresh_token", "private_key"} {
					if strings.Contains(key, word) {
						sensitive = true
						break
					}
				}
				if sensitive {
					x[k] = "[REDACTED]"
					continue
				}
				if key == "image" || key == "image_url" || key == "audio" || key == "input_audio" {
					x[k] = "[media omitted]"
					continue
				}
				limit := budget
				if key == "output" {
					limit = min(limit, outputBudget)
				}
				x[k] = clean(child, limit)
				if key == "output" {
					encoded, _ := json.Marshal(x[k])
					if EstimateTokens(string(encoded)) > limit {
						x[k] = trimTokens(string(encoded), limit-32)
					}
				}
			}
			return x
		case []any:
			for i := range x {
				x[i] = clean(x[i], budget)
			}
			return x
		default:
			return v
		}
	}
	out, _ := json.Marshal(clean(value, fieldBudget))
	if EstimateTokens(string(out)) > fieldBudget || len(out) > fieldBudget*6 {
		excerpt := map[string]any{"excerpt": trimTokens(string(out), fieldBudget-128), "truncated": true}
		if root, ok := value.(map[string]any); ok {
			for _, key := range []string{"kind", "role", "type", "tool"} {
				if v, ok := root[key]; ok {
					excerpt[key] = v
				}
			}
		}
		out, _ = json.Marshal(excerpt)
	}
	return out
}

func SanitizeEvidence(body []byte) json.RawMessage {
	outputBudget := ToolOutputTokenBudget
	var root map[string]any
	_ = json.Unmarshal(body, &root)
	if root["kind"] == "run" {
		outputBudget = 6000
	}
	return sanitizeEvidence(body, 6000, outputBudget)
}
func EvidenceDetail(body []byte) json.RawMessage { return sanitizeEvidence(body, 12000, 12000) }

func evidencePriority(row Evidence) int {
	var body struct {
		Kind string `json:"kind"`
		Role string `json:"role"`
		Type string `json:"type"`
		Tool string `json:"tool"`
	}
	_ = json.Unmarshal(row.Content, &body)
	if body.Kind == "issue" || body.Role == "user" || body.Role == "member" {
		return 0
	}
	if body.Kind == "run" || body.Kind == "comment" || body.Kind == "chat_message" || body.Type == "result" || body.Type == "final" {
		return 1
	}
	if body.Tool != "" || strings.Contains(body.Type, "tool") {
		return 3
	}
	return 2
}

// SelectEvidence spends the batch budget on user requirements and final answers
// first, then reasoning and tool evidence. Returned material stays chronological.
func SelectEvidence(rows []Evidence) []Evidence {
	order := make([]int, len(rows))
	for i := range rows {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool { return evidencePriority(rows[order[i]]) < evidencePriority(rows[order[j]]) })
	selected := make(map[int]Evidence)
	remaining := EvidenceTokenBudget - 256 - len(rows)*16
	important := 0
	for _, i := range order {
		if evidencePriority(rows[i]) <= 1 {
			important++
		}
	}
	for _, i := range order {
		row := rows[i]
		priority := evidencePriority(row)
		if remaining < 128 {
			break
		}
		budget := remaining
		if priority <= 1 && important > 0 {
			budget = remaining / important
			important--
		}
		encoded, _ := json.Marshal(row)
		if EstimateTokens(string(encoded)) > budget {
			if priority >= 2 {
				continue
			}
			row.Content = sanitizeEvidence(row.Content, max(64, budget-128), ToolOutputTokenBudget)
			encoded, _ = json.Marshal(row)
		}
		cost := EstimateTokens(string(encoded))
		if cost > remaining {
			continue
		}
		selected[i] = row
		remaining -= cost
	}
	result := make([]Evidence, 0, len(selected))
	for i := range rows {
		if row, ok := selected[i]; ok {
			result = append(result, row)
		}
	}
	if len(result) < len(rows) {
		omitted := make([]string, 0, len(rows)-len(result))
		for i, row := range rows {
			if _, ok := selected[i]; !ok {
				omitted = append(omitted, row.ID)
			}
		}
		note, _ := json.Marshal(map[string]any{"kind": "omitted_evidence", "message_ids": omitted, "reason": "Input budget; retrieve essential details with sources --message."})
		result = append(result, Evidence{Content: note})
	}
	return result
}
