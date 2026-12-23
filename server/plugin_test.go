package main

import (
	"net/http"
	"testing"

	"github.com/kdlbs/kandev/pluginsdk"
	"github.com/stretchr/testify/require"

	"kandev-plugin-latest-models/server/internal/family"
)

func TestReportedModelsSkipsUnusableEntries(t *testing.T) {
	require.Equal(t, []family.Model{{ID: "a/opus-5-6", Name: "Opus 5.6"}, {ID: "x"}}, reportedModels(map[string]any{
		"models": []any{
			map[string]any{"model_id": "a/opus-5-6", "name": "Opus 5.6", "description": "d"},
			map[string]any{"name": "no id"}, "text", nil,
			map[string]any{"model_id": "x"},
		},
	}))
	require.Empty(t, reportedModels(map[string]any{}))
}

func TestActionsRejectBadRequestsAndReportAMissingHost(t *testing.T) {
	p := newPlugin()
	for _, tc := range []struct {
		key, body string
		want      int
	}{
		{actionSet, `{"profile_id":"p"}`, http.StatusBadRequest},
		{actionSet, `{"on":true}`, http.StatusBadRequest},
		{actionSet, `nonsense`, http.StatusBadRequest},
		{"follow.other", `{}`, http.StatusNotFound},
		{actionList, ``, http.StatusServiceUnavailable},
		{actionSet, `{"profile_id":"p","on":true}`, http.StatusServiceUnavailable},
	} {
		resp, err := p.HandleAction(t.Context(), &pluginsdk.PluginActionRequest{ActionKey: tc.key, Body: []byte(tc.body)})
		require.NoError(t, err)
		require.Equal(t, tc.want, resp.Status, tc.key+tc.body)
	}
}
