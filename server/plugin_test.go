package main

import (
	"context"
	"encoding/json"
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

// oneProfile is a Kandev with one profile and without the model calls.
type oneProfile struct {
	pluginsdk.Host
	profile pluginsdk.AgentProfile
	state   map[string]map[string]any
}

func (h *oneProfile) AgentProfiles() pluginsdk.AgentProfileReader { return h }
func (h *oneProfile) List(context.Context, pluginsdk.Page) ([]pluginsdk.AgentProfile, *pluginsdk.PageInfo, error) {
	return []pluginsdk.AgentProfile{h.profile}, &pluginsdk.PageInfo{}, nil
}
func (h *oneProfile) ListState(context.Context, string, string) ([]pluginsdk.StateEntry, error) {
	var out []pluginsdk.StateEntry
	for key, value := range h.state {
		out = append(out, pluginsdk.StateEntry{Key: key, Value: value})
	}
	return out, nil
}
func (h *oneProfile) GetState(_ context.Context, _, _, key string) (map[string]any, bool, error) {
	value, ok := h.state[key]
	return value, ok, nil
}
func (h *oneProfile) SetState(_ context.Context, _, _, key string, value map[string]any) error {
	h.state[key] = value
	return nil
}

func TestSetAnswersWithTheRowsAndTheReasonForARefusal(t *testing.T) {
	for _, tc := range []struct {
		profile        pluginsdk.AgentProfile
		body, want     string
		on, followable bool
	}{
		{pluginsdk.AgentProfile{ID: "p", Model: "a/opus-5-5"}, `{"profile_id":"p","on":true}`, "", true, true},
		{pluginsdk.AgentProfile{ID: "p", Model: "opus"}, `{"profile_id":"p","on":true}`, "moving_model", false, false},
		{pluginsdk.AgentProfile{ID: "p", Model: "a/opus-5-5", RequireExactModel: true}, `{"profile_id":"p","on":true}`, "confirm_exact", false, true},
		{pluginsdk.AgentProfile{ID: "p", Model: "a/opus-5-5", RequireExactModel: true}, `{"profile_id":"p","on":true,"exact_confirmed":true}`, "", true, true},
	} {
		p := newPlugin()
		p.SetHost(&oneProfile{profile: tc.profile, state: map[string]map[string]any{}})
		resp, err := p.HandleAction(t.Context(), &pluginsdk.PluginActionRequest{ActionKey: actionSet, Body: []byte(tc.body)})
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.Status)
		var got struct {
			Refused  string `json:"refused"`
			Profiles []struct {
				On        bool `json:"on"`
				CanFollow bool `json:"can_follow"`
			} `json:"profiles"`
		}
		require.NoError(t, json.Unmarshal(resp.Body, &got))
		require.Equal(t, tc.want, got.Refused)
		require.Len(t, got.Profiles, 1)
		require.Equal(t, tc.on, got.Profiles[0].On)
		require.Equal(t, tc.followable, got.Profiles[0].CanFollow)
	}
}
