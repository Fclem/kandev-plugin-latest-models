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

	// Kandev can start the agent once to confirm a model, which takes longer
	// than an event delivery or an action may last.
	checkTimeout = 2 * time.Minute
	// setWait lets a quick check finish within the action's 15 seconds.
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
	var profileID string
	var err error
	switch {
	case e.EventType == eventSessionState:
		id, _ := e.Payload["agent_profile_id"].(string)
		if id == "" {
			return nil
		}
		profileID, err = p.engine.SessionProfile(ctx, sessionID, id)
	case strings.HasPrefix(e.EventType, eventSessionModels):
		profileID, err = p.engine.SessionModels(ctx, sessionID, reportedModels(e.Payload))
	}
	if err != nil {
		return err
	}
	if profileID != "" {
		p.startCheck(profileID)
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

// startCheck runs a check that outlives the call that caused it.
func (p *plugin) startCheck(profileID string) <-chan struct{} {
	finished := make(chan struct{})
	done := p.engine.Expect(profileID)
	go func() {
		defer close(finished)
		defer done()
		ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
		defer cancel()
		if err := p.engine.Check(ctx, profileID); err != nil {
			log.Printf("check of agent profile %s: %v", profileID, status.Code(err))
		}
	}()
	return finished
}

func (p *plugin) HandleAction(ctx context.Context, req *pluginsdk.PluginActionRequest) (*pluginsdk.PluginActionResponse, error) {
	switch req.ActionKey {
	case actionList:
	case actionSet:
		var body struct {
			ProfileID string `json:"profile_id"`
			On        *bool  `json:"on"`
		}
		if err := json.Unmarshal(req.Body, &body); err != nil || body.ProfileID == "" || body.On == nil {
			return reply(http.StatusBadRequest, map[string]string{"error": "profile_id and on are required"})
		}
		if err := p.engine.SetSwitch(ctx, body.ProfileID, *body.On); err != nil {
			return replyError(err)
		}
		if *body.On {
			select {
			case <-p.startCheck(body.ProfileID):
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
	return reply(http.StatusOK, map[string]any{"profiles": rows})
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
