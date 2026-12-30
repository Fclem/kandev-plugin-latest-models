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

// The models and names are from provider catalogs.
func TestNewestIsNotAnOlderRelease(t *testing.T) {
	for name, tc := range map[string]struct {
		older, newer Model
	}{
		"compact ID": {
			Model{ID: "venice/openai-gpt-56-luna", Name: "GPT-5.6 Luna"},
			Model{ID: "venice/openai-gpt-6-luna", Name: "GPT-6 Luna"},
		},
		"both IDs compact": {
			Model{ID: "venice/openai-gpt-61-sol", Name: "GPT-6.1 Sol"},
			Model{ID: "venice/openai-gpt-62-sol", Name: "GPT-6.2 Sol"},
		},
		"real two-digit version": {
			Model{ID: "p/gpt-9-sol", Name: "GPT-9 Sol"},
			Model{ID: "p/gpt-10-sol", Name: "GPT-10 Sol"},
		},
		"Grok 4.20 is 4.2": {
			Model{ID: "openrouter/x-ai/grok-4.20", Name: "xAI: Grok 4.20"},
			Model{ID: "openrouter/x-ai/grok-4.3", Name: "xAI: Grok 4.3"},
		},
		"Grok 4-20 without names": {Model{ID: "grok-4-20"}, Model{ID: "grok-4-7"}},
		"Grok 4.20 follows 4.1":   {Model{ID: "x-ai/grok-4.1"}, Model{ID: "x-ai/grok-4.20"}},
		"two-digit minor":         {Model{ID: "p/glm-5.9"}, Model{ID: "p/glm-5.20"}},
	} {
		t.Run(name, func(t *testing.T) {
			older, ok := Parse(tc.older)
			require.True(t, ok)
			best, newer, ok := Newest([]Model{tc.newer, tc.older}, older.Key)
			require.True(t, ok)
			require.Equal(t, tc.newer, best)
			require.True(t, newer.Newer(older))
			require.False(t, older.Newer(newer))
		})
	}
}

// The models and names are from provider catalogs.
func TestATierThatOnlyTheNameHasSeparatesFamilies(t *testing.T) {
	for _, tc := range []struct {
		current, offered Model
		same             bool
	}{
		{Model{"b/us.moonshotai.kimi-k3", "Kimi K3 (US)"}, Model{"b/us.moonshotai.kimi-k3.1", "Kimi K3.1 Pro Highspeed (US)"}, false},
		{Model{"b/us.moonshotai.kimi-k3", ""}, Model{"b/us.moonshotai.kimi-k3.1", "Kimi K3.1 Pro Highspeed (US)"}, false},
		{Model{"morph/morph-kimik3", "Kimi K3"}, Model{"morph/morph-kimik31", "Kimi K3.1 Pro"}, false},
		{Model{"p/kimi-k3", "Kimi K3 (Pro)"}, Model{"p/kimi-k3.1", "Kimi K3.1 [pro]"}, true},
		{Model{"s/glm-5.2-fast", "GLM-5.2 Turbo (SCX.ai)"}, Model{"s/glm-5.3-fast", "GLM 5.3 Fast (SCX.ai)"}, true},
		{Model{"d/gemini-3-flash", "Gemini 3 Flash Preview"}, Model{"d/gemini-3-8-flash", "Gemini 3.8 Flash"}, true},
		{Model{"o/hy4-flash", "Tencent: Hy4 flash"}, Model{"o/hy4.1-flash", "Tencent: Hy4.1 flash (new)"}, true},
		{Model{"x-pro/glm-5", "x-pro/glm-5"}, Model{"x-pro/glm-6", "GLM 6"}, true},
	} {
		current, ok := Parse(tc.current)
		require.True(t, ok, tc)
		_, latest, ok := Newest([]Model{tc.offered}, current.Key)
		require.Equal(t, tc.same, ok, tc)
		if ok {
			require.True(t, latest.Newer(current), tc)
		}
	}
}

func TestNameRefinesTheVersionInTheID(t *testing.T) {
	refined, ok := Parse(Model{ID: "p/deepseek-v4-flash", Name: "DeepSeek V4.1 Flash 1214"})
	require.True(t, ok)
	exact, ok := Parse(Model{ID: "p/deepseek-v4.1-flash", Name: "DeepSeek V4.1 Flash"})
	require.True(t, ok)
	require.False(t, exact.Newer(refined))
	require.False(t, refined.Newer(exact))
}

func TestNameMatters(t *testing.T) {
	for _, tc := range []struct {
		id, name string
		want     bool
	}{
		{"p/deepseek-v4-flash", "DeepSeek V4.1 Flash", true},
		{"p/deepseek-flash", "DeepSeek V4.1 Flash", true},
		{"p/gpt-56-luna", "GPT-5.6 Luna", true},
		{"p/opus-5-6", "Opus 5.6 (latest)", true},
		{"p/kimi-k3.1", "Kimi K3.1 Pro Highspeed", true},
		{"p/kimi-k3.1", "p/kimi-k3.1", false},
		{"p/opus-5-6", "Opus 5.6", false},
		{"p/opus-5-6", "", false},
		{"p/opus", "Opus", false},
	} {
		require.Equal(t, tc.want, NameMatters(Model{ID: tc.id, Name: tc.name}), tc)
	}
}

func TestParseRefusesAnUnexplainedTwoDigitVersion(t *testing.T) {
	for _, name := range []string{"", "gpt-56-luna", "p/gpt-56-luna", "Luna", "GPT-7 Luna"} {
		_, ok := Parse(Model{ID: "p/gpt-56-luna", Name: name})
		require.False(t, ok, name)
	}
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
