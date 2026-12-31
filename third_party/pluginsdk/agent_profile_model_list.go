package pluginsdk

import (
	"context"

	pluginv1 "github.com/kdlbs/kandev/pluginsdk/proto/kandev/plugin/v1"
)

// AgentProfileModelListHost is an optional Host extension. It is kept separate
// from Host so existing host implementations remain source-compatible.
type AgentProfileModelListHost interface {
	AgentProfileModelLists() AgentProfileModelListReader
}

// AgentProfileModelListReader reads the models that instance-wide agent
// profiles offer. It requires api_read:agent_profiles.
type AgentProfileModelListReader interface {
	// Get returns the models that the profile offers with its own account and
	// settings, also when it never ran a session. It can start the profile's
	// agent; the Host limits how often.
	Get(ctx context.Context, profileID string) (*AgentProfileModelList, error)
}

// AgentProfileModelLists returns the optional reader of agent-profile models.
func AgentProfileModelLists(host Host) (AgentProfileModelListReader, bool) {
	provider, ok := host.(AgentProfileModelListHost)
	if !ok {
		return nil, false
	}
	return provider.AgentProfileModelLists(), true
}

// AgentProfileModelList is one profile's models. Models is never empty.
type AgentProfileModelList struct {
	Models []AgentProfileModel
	// CheckedAt is the RFC 3339 UTC time at which the Host discovered the models.
	CheckedAt string
}

// AgentProfileModel is one model as the agent reports it.
type AgentProfileModel struct {
	ID   string
	Name string
}

func (h *grpcHostClient) AgentProfileModelLists() AgentProfileModelListReader {
	return grpcAgentProfileModelListReader{client: h.client}
}

type grpcAgentProfileModelListReader struct {
	client pluginv1.HostClient
}

func (r grpcAgentProfileModelListReader) Get(ctx context.Context, profileID string) (*AgentProfileModelList, error) {
	resp, err := r.client.ListAgentProfileModels(ctx, &pluginv1.ListAgentProfileModelsRequest{ProfileId: profileID})
	if err != nil {
		return nil, err
	}
	list := &AgentProfileModelList{
		Models:    make([]AgentProfileModel, len(resp.GetModels())),
		CheckedAt: resp.GetCheckedAt(),
	}
	for i, model := range resp.GetModels() {
		list.Models[i] = AgentProfileModel{ID: model.GetId(), Name: model.GetName()}
	}
	return list, nil
}

func (s *grpcHostServer) ListAgentProfileModels(ctx context.Context, req *pluginv1.ListAgentProfileModelsRequest) (*pluginv1.ListAgentProfileModelsResponse, error) {
	provider, ok := s.impl.(AgentProfileModelListHost)
	if !ok {
		return nil, errUnimplementedHostData("agent_profile_model_lists")
	}
	list, err := provider.AgentProfileModelLists().Get(ctx, req.GetProfileId())
	if err != nil {
		return nil, err
	}
	resp := &pluginv1.ListAgentProfileModelsResponse{
		Models:    make([]*pluginv1.AgentProfileModel, len(list.Models)),
		CheckedAt: list.CheckedAt,
	}
	for i, model := range list.Models {
		resp.Models[i] = &pluginv1.AgentProfileModel{Id: model.ID, Name: model.Name}
	}
	return resp, nil
}

func (UnimplementedHostData) AgentProfileModelLists() AgentProfileModelListReader {
	return unimplementedAgentProfileModelListReader{}
}

type unimplementedAgentProfileModelListReader struct{}

func (unimplementedAgentProfileModelListReader) Get(context.Context, string) (*AgentProfileModelList, error) {
	return nil, errUnimplementedHostData("agent_profile_model_lists")
}
