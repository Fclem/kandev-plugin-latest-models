package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/kdlbs/kandev/pluginsdk"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"kandev-plugin-latest-models/server/internal/family"
	"kandev-plugin-latest-models/server/internal/follow"
)

const (
	eventSessionState  = "task_session.state_changed"
	eventSessionModels = "session_models.updated."

	actionList = "follow.list"
	actionSet  = "follow.set"

	// setWait lets a quick check finish within the action's 15 seconds. A check can
	// take longer, because Kandev can start the agent for it.
	setWait = 8 * time.Second
)

type plugin struct {
	pluginsdk.UnimplementedPlugin
	engine *follow.Engine
}

var (
	_ pluginsdk.Plugin        = (*plugin)(nil)
	_ pluginsdk.ActionHandler = (*plugin)(nil)
)

func newPlugin() *plugin {
	p := &plugin{}
	p.engine = follow.New(p.Host, time.Now)
	return p
}

// OnEvent learns which profile a session uses and which models it reported.
// Returning an error asks Kandev to deliver the event again.
func (p *plugin) OnEvent(ctx context.Context, e *pluginsdk.Event) error {
	sessionID, _ := e.Payload["session_id"].(string)
	if sessionID == "" {
		return nil
	}
	var report *follow.Report
	var err error
	switch {
	case e.EventType == eventSessionState:
		id, _ := e.Payload["agent_profile_id"].(string)
		if id == "" {
			return nil
		}
		report, err = p.engine.SessionProfile(ctx, sessionID, id)
	case strings.HasPrefix(e.EventType, eventSessionModels):
		at, _ := e.Payload["timestamp"].(string)
		report, err = p.engine.SessionModels(ctx, sessionID, at, reportedModels(e.Payload))
	}
	if err != nil {
		return err
	}
	if report != nil {
		p.engine.StartCheck(report.ProfileID, follow.Cause{Reported: report.Models})
	}
	return nil
}

func reportedModels(payload map[string]any) []family.Model {
	list, _ := payload["models"].([]any)
	models := make([]family.Model, 0, len(list))
	for _, item := range list {
		entry, _ := item.(map[string]any)
		id, _ := entry["model_id"].(string)
		name, _ := entry["name"].(string)
		if id != "" {
			models = append(models, family.Model{ID: id, Name: name})
		}
	}
	return models
}

func (p *plugin) HandleAction(ctx context.Context, req *pluginsdk.PluginActionRequest) (*pluginsdk.PluginActionResponse, error) {
	var refused string
	switch req.ActionKey {
	case actionList:
	case actionSet:
		var body struct {
			ProfileID      string `json:"profile_id"`
			On             *bool  `json:"on"`
			ExactConfirmed bool   `json:"exact_confirmed"`
		}
		if err := json.Unmarshal(req.Body, &body); err != nil || body.ProfileID == "" || body.On == nil {
			return reply(http.StatusBadRequest, map[string]string{"error": "profile_id and on are required"})
		}
		checked, err := p.engine.SetSwitch(ctx, body.ProfileID, *body.On, body.ExactConfirmed)
		switch {
		case errors.Is(err, follow.ErrExactUnconfirmed):
			refused = "confirm_exact"
		case errors.Is(err, follow.ErrMovingModel):
			refused = "moving_model"
		case err != nil:
			return replyError(err)
		case checked != nil:
			select {
			case <-checked:
			case <-time.After(setWait):
			case <-ctx.Done():
			}
		}
	default:
		return reply(http.StatusNotFound, map[string]string{"error": "unknown action"})
	}
	rows, err := p.engine.List(ctx)
	if err != nil {
		return replyError(err)
	}
	answer := map[string]any{"profiles": rows}
	if refused != "" {
		answer["refused"] = refused
	}
	return reply(http.StatusOK, answer)
}

func replyError(err error) (*pluginsdk.PluginActionResponse, error) {
	code := http.StatusBadGateway
	switch {
	case errors.Is(err, follow.ErrProfileNotFound):
		code = http.StatusNotFound
	case status.Code(err) == codes.Unavailable:
		code = http.StatusServiceUnavailable
	}
	log.Printf("action failed: %v", err)
	return reply(code, map[string]string{"error": http.StatusText(code)})
}

func reply(code int, body any) (*pluginsdk.PluginActionResponse, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return &pluginsdk.PluginActionResponse{
		Status: code, Body: data, Headers: map[string]string{"Content-Type": "application/json"},
	}, nil
}
