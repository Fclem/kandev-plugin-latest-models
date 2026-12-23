package pluginsdk

import (
	"context"

	pluginv1 "github.com/kdlbs/kandev/pluginsdk/proto/kandev/plugin/v1"
)

// ProfileModelField names the model setting of an agent profile to replace.
type ProfileModelField string

const (
	ProfileModelStart    ProfileModelField = "start"
	ProfileModelFallback ProfileModelField = "fallback"
)

// ProfileModelOutcome reports what a replacement did.
type ProfileModelOutcome string

const (
	ProfileModelReplaced  ProfileModelOutcome = "replaced"
	ProfileModelUnchanged ProfileModelOutcome = "unchanged"
	ProfileModelConflict  ProfileModelOutcome = "conflict"
)

// ReplaceProfileModelInput replaces Expected with Model in one field.
type ReplaceProfileModelInput struct {
	ProfileID string
	Field     ProfileModelField
	Expected  string
	Model     string
}

// ReplaceProfileModelResult carries the model that is saved after the call.
type ReplaceProfileModelResult struct {
	Outcome      ProfileModelOutcome
	CurrentModel string
}

// AgentProfileModelHost is an optional Host extension.
type AgentProfileModelHost interface {
	AgentProfileModels() AgentProfileModelWriter
}

// AgentProfileModelWriter changes the model of a saved instance-wide profile.
// It requires api_write:agent_profiles and works without a live caller.
type AgentProfileModelWriter interface {
	Replace(ctx context.Context, in ReplaceProfileModelInput) (*ReplaceProfileModelResult, error)
}

// AgentProfileModels returns the optional profile model writer.
func AgentProfileModels(host Host) (AgentProfileModelWriter, bool) {
	provider, ok := host.(AgentProfileModelHost)
	if !ok {
		return nil, false
	}
	return provider.AgentProfileModels(), true
}

type grpcAgentProfileModelWriter struct {
	client pluginv1.HostClient
}

func (h *grpcHostClient) AgentProfileModels() AgentProfileModelWriter {
	return grpcAgentProfileModelWriter{client: h.client}
}

func (w grpcAgentProfileModelWriter) Replace(ctx context.Context, in ReplaceProfileModelInput) (*ReplaceProfileModelResult, error) {
	resp, err := w.client.ReplaceAgentProfileModel(ctx, &pluginv1.ReplaceAgentProfileModelRequest{
		ProfileId: in.ProfileID, Field: string(in.Field), ExpectedModel: in.Expected, Model: in.Model,
	})
	if err != nil {
		return nil, err
	}
	return &ReplaceProfileModelResult{
		Outcome: ProfileModelOutcome(resp.GetOutcome()), CurrentModel: resp.GetCurrentModel(),
	}, nil
}

func (s *grpcHostServer) ReplaceAgentProfileModel(ctx context.Context, req *pluginv1.ReplaceAgentProfileModelRequest) (*pluginv1.ReplaceAgentProfileModelResponse, error) {
	provider, ok := s.impl.(AgentProfileModelHost)
	if !ok {
		return nil, errUnimplementedHostData("agent_profile_models")
	}
	result, err := provider.AgentProfileModels().Replace(ctx, ReplaceProfileModelInput{
		ProfileID: req.GetProfileId(), Field: ProfileModelField(req.GetField()),
		Expected: req.GetExpectedModel(), Model: req.GetModel(),
	})
	if err != nil {
		return nil, err
	}
	return &pluginv1.ReplaceAgentProfileModelResponse{
		Outcome: string(result.Outcome), CurrentModel: result.CurrentModel,
	}, nil
}
