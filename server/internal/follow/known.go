package follow

import (
	"context"
	"slices"

	"github.com/kdlbs/kandev/pluginsdk"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"kandev-plugin-latest-models/server/internal/family"
)

// maxSessions bounds the session cache. Kandev repeats both events, so a
// dropped entry fills again.
const maxSessions = 2000

// Report is a session's model list whose profile is known.
type Report struct {
	ProfileID string
	Models    []family.Model
}

type session struct {
	profileID string
	at        string
	models    []family.Model
}

// knownList is the last model list of a profile.
type knownList struct {
	at string
	// read marks the profile's own list. A session's list never replaces it,
	// because a session keeps the account it started with.
	read   bool
	models []family.Model
	// gone has the models that only other lists had, if the family or version needs their name.
	gone []family.Model
}

// with returns the list with what another list knows about missing names and models. It
// covers every model, because the user can select any of them at any time.
func (k knownList) with(other knownList) knownList {
	others := slices.Concat(other.models, other.gone)
	names := make(map[string]string, len(others))
	for _, m := range others {
		if names[m.ID] == "" && family.Named(m) {
			names[m.ID] = m.Name
		}
	}
	k.models = slices.Clone(k.models)
	for i, m := range k.models {
		if name := names[m.ID]; name != "" && !family.Named(m) {
			k.models[i].Name = name
		}
	}
	seen := make(map[string]bool, len(k.models)+len(k.gone))
	for _, m := range slices.Concat(k.models, k.gone) {
		seen[m.ID] = true
	}
	for _, m := range others {
		if !seen[m.ID] && family.NameMatters(m) {
			seen[m.ID] = true
			k.gone = append(k.gone, m)
		}
	}
	return k
}

// describe adds the known name to a model ID.
func (k knownList) describe(id string) family.Model {
	for _, list := range [][]family.Model{k.models, k.gone} {
		for _, m := range list {
			if m.ID == id {
				return m
			}
		}
	}
	return family.Model{ID: id}
}

// SessionProfile records which profile a session uses. It returns the session's
// report if its models were already known.
func (e *Engine) SessionProfile(ctx context.Context, sessionID, profileID string) (*Report, error) {
	return e.join(ctx, sessionID, func(s *session) { s.profileID = profileID })
}

// SessionModels records the models a session reported at a time. It returns the
// report if the session's profile is known.
func (e *Engine) SessionModels(ctx context.Context, sessionID, at string, models []family.Model) (*Report, error) {
	if len(models) == 0 {
		return nil, nil // a session starts with an empty list before its agent answers
	}
	if at == "" {
		at = e.timestamp()
	}
	return e.join(ctx, sessionID, func(s *session) { s.at, s.models = at, models })
}

// join combines the two events of a session, which arrive in either order.
func (e *Engine) join(ctx context.Context, sessionID string, update func(*session)) (*Report, error) {
	e.mu.Lock()
	if _, known := e.sessions[sessionID]; !known && len(e.sessions) >= maxSessions {
		clear(e.sessions)
	}
	s := e.sessions[sessionID]
	update(&s)
	e.sessions[sessionID] = s
	e.mu.Unlock()
	if s.profileID == "" || len(s.models) == 0 {
		return nil, nil
	}
	if err := e.saveReport(ctx, s); err != nil {
		return nil, err // the host delivers the event again
	}
	e.mu.Lock()
	if current := e.sessions[sessionID]; current.at == s.at && slices.Equal(current.models, s.models) {
		current.models = nil
		e.sessions[sessionID] = current
	}
	e.mu.Unlock()
	return &Report{ProfileID: s.profileID, Models: s.models}, nil
}

// saveReport stores a session's list. If the known list is the profile's own, the
// session only adds the names that are missing there.
func (e *Engine) saveReport(ctx context.Context, s session) error {
	host, err := e.connected()
	if err != nil {
		return err
	}
	e.known.Lock()
	defer e.known.Unlock()
	known, err := loadKnown(ctx, host, s.profileID)
	if err != nil {
		return err
	}
	list := knownList{at: s.at, models: s.models}
	if known.read {
		list = known.with(list)
		if len(list.gone) == len(known.gone) && slices.Equal(list.models, known.models) {
			return nil
		}
	} else {
		list = list.with(known)
	}
	return saveKnown(ctx, host, s.profileID, list)
}

// readModels asks Kandev which models the profile offers.
func readModels(ctx context.Context, host pluginsdk.Host, profileID string) (knownList, error) {
	reader, ok := pluginsdk.AgentProfileModelLists(host)
	if !ok {
		return knownList{}, status.Error(codes.Unimplemented, "agent profile model reads are not available")
	}
	list, err := reader.Get(ctx, profileID)
	if err != nil {
		return knownList{}, err
	}
	known := knownList{at: list.CheckedAt, read: true, models: make([]family.Model, len(list.Models))}
	for i, m := range list.Models {
		known.models[i] = family.Model{ID: m.ID, Name: m.Name}
	}
	return known, nil
}

// saveRead stores the profile's own list and returns it with the models that are gone.
func (e *Engine) saveRead(ctx context.Context, host pluginsdk.Host, profileID string, list knownList) (knownList, error) {
	e.known.Lock()
	defer e.known.Unlock()
	known, err := loadKnown(ctx, host, profileID)
	if err != nil {
		return list, err
	}
	list = list.with(known)
	return list, saveKnown(ctx, host, profileID, list)
}

// reported returns the list that a session reported, for a Kandev without the
// model read. A list from an earlier read is deleted: the profile's account can
// have changed since then. Reports are stored again after that.
func (e *Engine) reported(ctx context.Context, host pluginsdk.Host, profileID string) (knownList, error) {
	e.known.Lock()
	defer e.known.Unlock()
	known, err := loadKnown(ctx, host, profileID)
	if err != nil || !known.read {
		return known, err
	}
	return knownList{}, host.DeleteState(ctx, stateScope, "", modelsPrefix+profileID)
}

func loadKnown(ctx context.Context, host pluginsdk.Host, profileID string) (knownList, error) {
	value, _, err := host.GetState(ctx, stateScope, "", modelsPrefix+profileID)
	return decodeKnown(value), err
}

func saveKnown(ctx context.Context, host pluginsdk.Host, profileID string, known knownList) error {
	return host.SetState(ctx, stateScope, "", modelsPrefix+profileID, map[string]any{
		"at": known.at, "read": known.read, "models": encodeModels(known.models), "gone": encodeModels(known.gone),
	})
}

func encodeModels(models []family.Model) []any {
	out := make([]any, len(models))
	for i, m := range models {
		out[i] = map[string]any{"id": m.ID, "name": m.Name}
	}
	return out
}

func decodeKnown(value map[string]any) knownList {
	out := knownList{at: text(value, "at"), models: decodeModels(value["models"]), gone: decodeModels(value["gone"])}
	out.read, _ = value["read"].(bool)
	return out
}

func decodeModels(value any) (out []family.Model) {
	list, _ := value.([]any)
	for _, item := range list {
		if m, ok := item.(map[string]any); ok {
			out = append(out, family.Model{ID: text(m, "id"), Name: text(m, "name")})
		}
	}
	return out
}

func text(value map[string]any, key string) string {
	s, _ := value[key].(string)
	return s
}
