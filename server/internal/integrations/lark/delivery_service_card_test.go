package lark

import (
	"encoding/json"
	"testing"
)

func TestCardSummaryText(t *testing.T) {
	cases := []struct {
		name string
		card string
		want string
	}{
		{
			name: "card 2.0 header title",
			card: `{"schema":"2.0","header":{"title":{"tag":"plain_text","content":"工作区总览"}}}`,
			want: "工作区总览",
		},
		{
			name: "legacy title",
			card: `{"title":"进度看板"}`,
			want: "进度看板",
		},
		{
			name: "fallback",
			card: `{"elements":[]}`,
			want: "工作区总览卡片",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := cardSummaryText(json.RawMessage(tc.card)); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
