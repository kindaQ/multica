package lark

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/integrations/channel"
	"github.com/multica-ai/multica/server/internal/integrations/channel/engine"
)

func TestControlPhrasesFromSettings(t *testing.T) {
	cases := []struct {
		name     string
		settings string
		expected []ControlPhrase
	}{
		{
			name:     "empty uses default",
			settings: "",
			expected: defaultControlPhrases,
		},
		{
			name:     "missing key uses default",
			settings: `{"feishu_issue_thread":{"enabled":true}}`,
			expected: defaultControlPhrases,
		},
		{
			name:     "invalid json uses default",
			settings: `{`,
			expected: defaultControlPhrases,
		},
		{
			name:     "custom phrases replace default",
			settings: `{"feishu_control_phrases":[{"phrase":"当前进展","action":"progress_overview"},{"phrase":"看板","action":"progress_overview"},{"phrase":" ","action":"progress_overview"},{"phrase":"无动作"}]}`,
			expected: []ControlPhrase{
				{Phrase: "当前进展", Action: ControlActionProgressOverview},
				{Phrase: "看板", Action: ControlActionProgressOverview},
			},
		},
		{
			name:     "empty list uses default",
			settings: `{"feishu_control_phrases":[]}`,
			expected: defaultControlPhrases,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ControlPhrasesFromSettings([]byte(tc.settings))
			if len(got) != len(tc.expected) {
				t.Fatalf("got %d phrases, want %d: %+v", len(got), len(tc.expected), got)
			}
			for i := range got {
				if got[i] != tc.expected[i] {
					t.Fatalf("phrase %d = %+v, want %+v", i, got[i], tc.expected[i])
				}
			}
		})
	}
}

func TestMatchControlPhraseExactOnly(t *testing.T) {
	phrases := []ControlPhrase{
		{Phrase: "当前进展", Action: ControlActionProgressOverview},
		{Phrase: "看板", Action: ControlActionProgressOverview},
	}
	if action, ok := MatchControlPhrase("  当前进展  ", phrases); !ok || action != ControlActionProgressOverview {
		t.Fatalf("expected exact match, got %q %v", action, ok)
	}
	for _, text := range []string{
		"当前进展如何",
		"请告诉我当前进展",
		"当前进展 另加一条任务",
		"",
	} {
		if _, ok := MatchControlPhrase(text, phrases); ok {
			t.Fatalf("unexpected match for %q", text)
		}
	}
}

func TestMatchControlPhraseWithNilStoreUsesDefault(t *testing.T) {
	r := NewRouteResolver(nil)
	action, ok := r.matchControlPhrase(context.Background(), pgtype.UUID{}, "当前进展")
	if !ok || action != ControlActionProgressOverview {
		t.Fatalf("expected default phrase match, got %q %v", action, ok)
	}
}

func TestHandleUnknownControlAction(t *testing.T) {
	r := NewRouteResolver(nil)
	result, err := r.handleControlAction(context.Background(), engine.RouteResolution{}, channel.InboundMessage{}, "unknown_action")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Handled || result.Message == "" {
		t.Fatalf("expected handled control response with message, got %+v", result)
	}
}
