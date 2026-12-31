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
	// names has every other name that any list gave a model. It stays, because the user
	// can select any model at any time, also one that is no longer offered.
	names []family.Model
}

// keep adds the names that others have and this list lacks.
func (k knownList) keep(others []family.Model) knownList {
	seen := make(map[family.Model]bool, len(k.models)+len(k.names))
	for _, m := range slices.Concat(k.models, k.names) {
		seen[m] = true
	}
	for _, m := range others {
		if !seen[m] && family.Named(m) {
			seen[m] = true
			k.names = append(k.names, m)
		}
	}
	return k
}

// after returns the list that replaces an earlier one, with the names known so far.
func (k knownList) after(earlier knownList) knownList {
	return k.keep(slices.Concat(earlier.models, earlier.names))
}

// readings returns every way to read a model of the list. Its own name is enough.
func (k knownList) readings(m family.Model) []family.Model {
	if family.Named(m) {
		return []family.Model{m}
	}
	return append([]family.Model{m}, k.kept(m.ID)...)
}

// kept returns the kept names of a model. Names without a version count only if there
// is no other, because a provider can call a model "latest" for some time.
func (k knownList) kept(id string) []family.Model {
	var versioned, others []family.Model
	for _, m := range k.names {
		if m.ID != id {
			continue
		}
		if _, ok := family.Parse(m); ok {
			versioned = append(versioned, m)
		} else {
			others = append(others, m)
		}
	}
	if len(versioned) > 0 {
		return versioned
	}
	return others
}

// start returns every way to read the Start model, which the list can lack.
func (k knownList) start(id string) []family.Model {
	for _, m := range k.models {
		if m.ID == id {
			return k.readings(m)
		}
	}
	if kept := k.kept(id); len(kept) > 0 {
		return kept
	}
	return []family.Model{{ID: id}}
}

// newer returns the newest model of the list that is a higher version of the same
// family in every reading. A kept name can be from an account that the profile no
// longer uses, so it can prevent a change but never cause one. A Start model whose
// version only names can tell therefore needs a new version that has a name.
func (k knownList) newer(start []family.Model) (string, bool) {
	current := make([]family.Parsed, len(start))
	for i, m := range start {
		parsed, ok := family.Parse(m)
		if !ok {
			return "", false
		}
		current[i] = parsed
	}
	_, versioned := family.Parse(family.Model{ID: start[0].ID})
	higher := slices.DeleteFunc(slices.Clone(k.models), func(m family.Model) bool {
		if !versioned && !family.Named(m) {
			return true
		}
		for _, reading := range k.readings(m) {
			parsed, ok := family.Parse(reading)
			for _, c := range current {
				if !ok || parsed.Key != c.Key || !parsed.Newer(c) {
					return true
				}
			}
		}
		return false
	})
	best, _, ok := family.Newest(higher, current[0].Key)
	return best.ID, ok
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
// session only adds names.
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
	if known.read {
		list := known.keep(s.models)
		if len(list.names) == len(known.names) {
			return nil
		}
		return saveKnown(ctx, host, s.profileID, list)
	}
	list := knownList{at: s.at, models: s.models}.after(known)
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

// saveRead stores the profile's own list and returns it with the names it needs.
func (e *Engine) saveRead(ctx context.Context, host pluginsdk.Host, profileID string, list knownList) (knownList, error) {
	e.known.Lock()
	defer e.known.Unlock()
	known, err := loadKnown(ctx, host, profileID)
	if err != nil {
		return list, err
	}
	list = list.after(known)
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

// newest returns the newest version of the Start model in the stored list. The lock
// lets a report that is being stored finish first.
func (e *Engine) newest(ctx context.Context, host pluginsdk.Host, profileID, start string) (string, bool, error) {
	e.known.Lock()
	defer e.known.Unlock()
	known, err := loadKnown(ctx, host, profileID)
	if err != nil {
		return "", false, err
	}
	to, higher := known.newer(known.start(start))
	return to, higher, nil
}

func loadKnown(ctx context.Context, host pluginsdk.Host, profileID string) (knownList, error) {
	value, _, err := host.GetState(ctx, stateScope, "", modelsPrefix+profileID)
	return decodeKnown(value), err
}

func saveKnown(ctx context.Context, host pluginsdk.Host, profileID string, known knownList) error {
	return host.SetState(ctx, stateScope, "", modelsPrefix+profileID, map[string]any{
		"at": known.at, "read": known.read, "models": encodeModels(known.models), "names": encodeModels(known.names),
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
	out := knownList{at: text(value, "at"), models: decodeModels(value["models"]), names: decodeModels(value["names"])}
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
