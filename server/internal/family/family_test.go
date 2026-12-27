package family

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseFamilyAndVersion(t *testing.T) {
	for _, tc := range []struct {
		id, name, key, label string
		version              []int
		snapshot             string
	}{
		{"anthropic/claude-opus-5-6", "Claude Opus 5.6", "anthropic/claude opus", "Claude Opus", []int{5, 6}, ""},
		{"openai-codex/gpt-6.2-sol", "GPT-6.2 Sol", "openai-codex/gpt sol", "GPT Sol", []int{6, 2}, ""},
		{"openai-codex/gpt-6-luna", "", "openai-codex/gpt luna", "gpt luna", []int{6}, ""},
		{"litellm-fi/Qwen3.8-27b-IQ3_S", "", "litellm-fi/qwen 27b iq3 s", "Qwen 27b IQ3 S", []int{3, 8}, ""},
		{"deepseek/deepseek-flash", "DeepSeek-V4.1-Flash", "deepseek/deepseek flash", "DeepSeek Flash", []int{4, 1}, ""},
		{"claude-3-5-sonnet-20241022", "", "claude sonnet", "claude sonnet", []int{3, 5}, "20241022"},
		{"claude-sonnet-4-5-2025-09-29", "", "claude sonnet", "claude sonnet", []int{4, 5}, "20250929"},
		{"claude-opus-4-20250514", "", "claude opus", "claude opus", []int{4}, "20250514"},
		{"google/gemini-2.5-flash-preview-09-2025", "", "google/gemini flash preview", "gemini flash preview", []int{2, 5}, "202509"},
		{"google/gemini-2.5-flash-lite", "", "google/gemini flash lite", "gemini flash lite", []int{2, 5}, ""},
		{"claude-opus-4-6[1m]", "", "claude opus[1m]", "claude opus", []int{4, 6}, ""},
		{"opencode/glm-v4:free", "", "opencode/glm free", "glm free", []int{4}, ""},
		{"a/b/gpt-5.1-codex-high", "", "a/b/gpt codex high", "gpt codex high", []int{5, 1}, ""},
	} {
		t.Run(tc.id, func(t *testing.T) {
			got, ok := Parse(Model{ID: tc.id, Name: tc.name})
			require.True(t, ok)
			require.Equal(t, Parsed{Key: tc.key, Label: tc.label, version: tc.version, snapshot: tc.snapshot}, got)
		})
	}
}

func TestParseRefusesModelsWithoutARecognizableVersion(t *testing.T) {
	for _, m := range []Model{
		{ID: "default", Name: "Default (Opus 5.6)"},
		{ID: "anthropic/claude-sonnet-latest", Name: "Claude Sonnet 5.6"},
		{ID: "sonnet", Name: "Sonnet 5.6 (latest)"},
		{ID: "opus", Name: "Opus 5.6"}, {ID: "Haiku[1m]", Name: "Haiku 5"}, {ID: "fable", Name: "Fable 1"},
		{ID: "auto"}, {ID: ""}, {ID: "openai/"}, {ID: "openai/5.6"},
		{ID: "openai/gpt-4o-2024-11-20"},
		{ID: "gpt-oss-120b"},
		{ID: "gemini-exp-1206"},
		{ID: "mistral-2411"},
	} {
		_, ok := Parse(m)
		require.False(t, ok, m.ID)
	}
}

func TestNewestStaysInTheFamily(t *testing.T) {
	models := []Model{
		{ID: "p/opus-5.9"}, {ID: "p/opus-5.10-20260101"}, {ID: "p/opus-5.10"}, {ID: "p/opus-5.10-20260301"},
		{ID: "q/opus-7"}, {ID: "p/opus-6-preview"}, {ID: "p/opus-6-free"}, {ID: "p/opus-6-high"},
		{ID: "p/opus-6[1m]"}, {ID: "p/opus-mini-6"}, {ID: "p/opus-latest"},
	}
	current, ok := Parse(Model{ID: "p/opus-5.9"})
	require.True(t, ok)

	best, parsed, ok := Newest(models, current.Key)
	require.True(t, ok)
	require.Equal(t, "p/opus-5.10", best.ID)
	require.True(t, parsed.Newer(current))
	require.False(t, current.Newer(parsed))

	dated, _, ok := Newest(models[1:2:2], current.Key)
	require.True(t, ok)
	require.Equal(t, "p/opus-5.10-20260101", dated.ID)

	latest, _, ok := Newest([]Model{models[1], models[3]}, current.Key)
	require.True(t, ok)
	require.Equal(t, "p/opus-5.10-20260301", latest.ID)

	_, _, ok = Newest(models, "p/haiku")
	require.False(t, ok)
}

func TestNewerIgnoresSnapshotsAndTrailingZeros(t *testing.T) {
	parse := func(id string) Parsed {
		p, ok := Parse(Model{ID: id})
		require.True(t, ok, id)
		return p
	}
	require.False(t, parse("opus-5-20260301").Newer(parse("opus-5-20260101")))
	require.False(t, parse("opus-5.0").Newer(parse("opus-5")))
	require.False(t, parse("opus-5").Newer(parse("opus-5.0")))
	require.True(t, parse("opus-5.0.1").Newer(parse("opus-5")))
}

func TestFollowable(t *testing.T) {
	for id, want := range map[string]bool{
		"claude-opus-5-6": true, "a/deepseek-flash": true, "opusplan": true, "a/opus": true,
		"": false, "a/": false, "default": false, "auto": false, "a/claude-sonnet-latest": false,
		"opus": false, "opus[1m]": false, "Sonnet": false, "haiku": false, "fable": false,
	} {
		require.Equal(t, want, Followable(id), id)
	}
}
