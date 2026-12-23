package projectmemory

import (
	"strings"
	"testing"
)

func validAutomaticWrite() Write {
	return Write{
		Key:           "mcp-browser-login",
		Title:         "网页验收复用登录态",
		Summary:       "网页验收通过 MCP 操作已登录浏览器。",
		Content:       "本项目网页验收统一通过 MCP 操作用户已登录浏览器，复用现有登录态。",
		Applicability: "网页验收",
		Keywords:      "MCP, 浏览器, 登录态",
	}
}

func TestValidateAutomaticAcceptsCompactChineseEntry(t *testing.T) {
	w := validAutomaticWrite()
	if err := w.ValidateAutomatic(); err != nil {
		t.Fatalf("expected compact entry to pass: %v", err)
	}
}

func TestValidateAutomaticRejectsOverlongFields(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Write)
		want   string
	}{
		{"title", func(w *Write) { w.Title = strings.Repeat("标", 31) }, "title too long"},
		{"summary", func(w *Write) { w.Summary = strings.Repeat("摘", 81) }, "summary too long"},
		{"content", func(w *Write) { w.Content = strings.Repeat("正", 301) }, "content too long"},
		{"applicability", func(w *Write) { w.Applicability = strings.Repeat("条", 81) }, "applicability too long"},
		{"keywords", func(w *Write) { w.Keywords = "一,二,三,四,五,六" }, "too many keywords"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := validAutomaticWrite()
			tc.mutate(&w)
			err := w.ValidateAutomatic()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q rejection, got %v", tc.want, err)
			}
			if base := validAutomaticWrite(); base.Validate() != nil {
				t.Fatalf("base write should pass Validate: %v", base.Validate())
			}
		})
	}
}

func TestValidateStillAllowsHumanLongEntry(t *testing.T) {
	w := validAutomaticWrite()
	w.Content = strings.Repeat("正", 400)
	if err := w.Validate(); err != nil {
		t.Fatalf("human-curated long entry should pass Validate: %v", err)
	}
	if err := w.ValidateAutomatic(); err == nil {
		t.Fatal("automatic extraction must reject the same long entry")
	}
}
