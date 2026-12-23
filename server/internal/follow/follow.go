// Package follow keeps switched-on agent profiles on the newest version of
// their Start model's family.
package follow

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kdlbs/kandev/pluginsdk"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"kandev-plugin-latest-models/server/internal/family"
)

const (
	stateScope   = "instance"
	switchPrefix = "switch/"
	modelsPrefix = "models/"
	changePrefix = "change/"

	kindDynamic = "dynamic"
	pageSize    = 100
	// maxSessions bounds the session cache. Kandev repeats both events, so a
	// dropped entry fills again.
	maxSessions = 2000
	// maxAttempts bounds how often one check follows a concurrent change.
	maxAttempts = 3
)

// ErrProfileNotFound means that the profile does not exist or cannot be followed.
var ErrProfileNotFound = errors.New("agent profile not found")

// Failure tells the user why the last check changed nothing.
type Failure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Change is the last replacement the plugin made.
type Change struct {
	From string `json:"from"`
	To   string `json:"to"`
	At   string `json:"at"`
}

// Row is one agent profile on the settings page.
type Row struct {
	ID           string        `json:"id"`
	Agent        string        `json:"agent"`
	Name         string        `json:"name"`
	Model        family.Model  `json:"model"`
	Family       string        `json:"family,omitempty"`
	Latest       *family.Model `json:"latest,omitempty"`
	SeenAt       string        `json:"seen_at,omitempty"`
	On           bool          `json:"on"`
	Checking     bool          `json:"checking"`
	RequireExact bool          `json:"require_exact"`
	Change       *Change       `json:"change,omitempty"`
	Failure      *Failure      `json:"failure,omitempty"`
}

type session struct {
	profileID string
	models    []family.Model
}

type report struct {
	at     string
	models []family.Model
}

// Engine holds no truth of its own: switches and reported lists live in Host
// state, and the Start model is read from the profile for every decision.
type Engine struct {
	host func() pluginsdk.Host
	now  func() time.Time

	// checks runs one check at a time.
	checks sync.Mutex

	mu       sync.Mutex
	sessions map[string]session
	failures map[string]Failure
	pending  map[string]int
	running  string
	cancel   context.CancelFunc
}

// New returns an engine. host may return nil until Kandev has connected.
func New(host func() pluginsdk.Host, now func() time.Time) *Engine {
	return &Engine{
		host: host, now: now,
		sessions: map[string]session{}, failures: map[string]Failure{}, pending: map[string]int{},
	}
}

// SessionProfile records which profile a session uses. It returns the profile
// ID when the session's models were already known and are now stored.
func (e *Engine) SessionProfile(ctx context.Context, sessionID, profileID string) (string, error) {
	return e.join(ctx, sessionID, func(s *session) { s.profileID = profileID })
}

// SessionModels records the models a session reported. It returns the profile
// ID when the session's profile is known and the list is now stored.
func (e *Engine) SessionModels(ctx context.Context, sessionID string, models []family.Model) (string, error) {
	if len(models) == 0 {
		return "", nil // a session starts with an empty list before its agent answers
	}
	return e.join(ctx, sessionID, func(s *session) { s.models = models })
}

// join combines the two events of a session, which arrive in either order.
func (e *Engine) join(ctx context.Context, sessionID string, update func(*session)) (string, error) {
	e.mu.Lock()
	if _, known := e.sessions[sessionID]; !known && len(e.sessions) >= maxSessions {
		clear(e.sessions)
	}
	s := e.sessions[sessionID]
	update(&s)
	e.sessions[sessionID] = s
	e.mu.Unlock()
	if s.profileID == "" || len(s.models) == 0 {
		return "", nil
	}
	if err := e.saveModels(ctx, s.profileID, s.models); err != nil {
		return "", err // the host delivers the event again
	}
	e.mu.Lock()
	if current := e.sessions[sessionID]; slices.Equal(current.models, s.models) {
		current.models = nil
		e.sessions[sessionID] = current
	}
	e.mu.Unlock()
	return s.profileID, nil
}

func (e *Engine) saveModels(ctx context.Context, profileID string, models []family.Model) error {
	host, err := e.connected()
	if err != nil {
		return err
	}
	list := make([]any, len(models))
	for i, m := range models {
		list[i] = map[string]any{"id": m.ID, "name": m.Name}
	}
	return host.SetState(ctx, stateScope, "", modelsPrefix+profileID, map[string]any{
		"at": e.timestamp(), "models": list,
	})
}

// SetSwitch saves a profile's switch. Turning it off also stops a check of that
// profile that is waiting for Kandev.
func (e *Engine) SetSwitch(ctx context.Context, profileID string, on bool) error {
	host, err := e.connected()
	if err != nil {
		return err
	}
	if !on {
		if err := host.DeleteState(ctx, stateScope, "", switchPrefix+profileID); err != nil {
			return err
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		delete(e.failures, profileID)
		if e.running == profileID {
			e.cancel()
		}
		return nil
	}
	if _, err := findProfile(ctx, host, profileID); err != nil {
		return err
	}
	return host.SetState(ctx, stateScope, "", switchPrefix+profileID, map[string]any{"on": true})
}

// Expect marks a profile as being checked until the returned function is called.
func (e *Engine) Expect(profileID string) (done func()) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.pending[profileID]++
	return func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.pending[profileID]--; e.pending[profileID] <= 0 {
			delete(e.pending, profileID)
		}
	}
}

// Check moves one switched-on profile to the newest version of its family. It
// can run at any time: without a higher version it changes nothing.
func (e *Engine) Check(ctx context.Context, profileID string) error {
	e.checks.Lock()
	defer e.checks.Unlock()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Registering before the switch is read lets SetSwitch stop this check.
	e.mu.Lock()
	e.running, e.cancel = profileID, cancel
	e.mu.Unlock()
	err := e.check(ctx, profileID)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.running, e.cancel = "", nil
	switch {
	case err == nil:
		delete(e.failures, profileID)
	case ctx.Err() == nil || errors.Is(ctx.Err(), context.DeadlineExceeded):
		e.failures[profileID] = failure(err)
	}
	return err
}

func (e *Engine) check(ctx context.Context, profileID string) error {
	host, err := e.connected()
	if err != nil {
		return err
	}
	if _, on, err := host.GetState(ctx, stateScope, "", switchPrefix+profileID); err != nil || !on {
		return err
	}
	value, found, err := host.GetState(ctx, stateScope, "", modelsPrefix+profileID)
	if err != nil || !found {
		return err
	}
	models := decodeReport(value).models
	profile, err := findProfile(ctx, host, profileID)
	if errors.Is(err, ErrProfileNotFound) {
		return e.forget(ctx, host, profileID)
	}
	if err != nil {
		return err
	}
	writer, ok := pluginsdk.AgentProfileModels(host)
	if !ok {
		return status.Error(codes.Unimplemented, "agent profile model writes are not available")
	}
	current := profile.Model
	for range maxAttempts {
		target, ok := newer(models, current)
		if !ok {
			return nil
		}
		result, err := writer.Replace(ctx, pluginsdk.ReplaceProfileModelInput{
			ProfileID: profileID, Field: pluginsdk.ProfileModelStart, Expected: current, Model: target,
		})
		if err != nil {
			return err
		}
		switch result.Outcome {
		case pluginsdk.ProfileModelReplaced:
			return host.SetState(ctx, stateScope, "", changePrefix+profileID, map[string]any{
				"from": current, "to": target, "at": e.timestamp(),
			})
		case pluginsdk.ProfileModelUnchanged:
			return nil
		case pluginsdk.ProfileModelConflict:
			current = result.CurrentModel // someone chose another model: decide again from it
		default:
			return fmt.Errorf("unknown replacement outcome %q", result.Outcome)
		}
	}
	return errors.New("the profile's model keeps changing")
}

// newer returns the newest version of current's family if it is higher.
func newer(models []family.Model, current string) (string, bool) {
	parsed, ok := family.Parse(describe(models, current))
	if !ok {
		return "", false
	}
	best, bestParsed, ok := family.Newest(models, parsed.Key)
	if !ok || !bestParsed.Newer(parsed) {
		return "", false
	}
	return best.ID, true
}

// forget removes what is stored about a deleted profile.
func (e *Engine) forget(ctx context.Context, host pluginsdk.Host, profileID string) error {
	for _, prefix := range []string{switchPrefix, modelsPrefix, changePrefix} {
		if err := host.DeleteState(ctx, stateScope, "", prefix+profileID); err != nil {
			return err
		}
	}
	return nil
}

// List returns every profile that runs one concrete agent, sorted for display.
func (e *Engine) List(ctx context.Context) ([]Row, error) {
	host, err := e.connected()
	if err != nil {
		return nil, err
	}
	profiles, err := listProfiles(ctx, host)
	if err != nil {
		return nil, err
	}
	entries, err := host.ListState(ctx, stateScope, "")
	if err != nil {
		return nil, err
	}
	state := make(map[string]map[string]any, len(entries))
	for _, entry := range entries {
		state[entry.Key] = entry.Value
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	rows := make([]Row, 0, len(profiles))
	for _, p := range profiles {
		reported := decodeReport(state[modelsPrefix+p.ID])
		row := Row{
			ID: p.ID, Agent: p.DisplayName, Name: p.Name, Model: describe(reported.models, p.Model),
			SeenAt: reported.at, Checking: e.pending[p.ID] > 0, RequireExact: p.RequireExactModel,
		}
		_, row.On = state[switchPrefix+p.ID]
		if parsed, ok := family.Parse(row.Model); ok {
			row.Family = parsed.Label
			if latest, _, ok := family.Newest(reported.models, parsed.Key); ok {
				row.Latest = &latest
			}
		}
		if change, ok := state[changePrefix+p.ID]; ok {
			row.Change = &Change{From: text(change, "from"), To: text(change, "to"), At: text(change, "at")}
		}
		if failed, ok := e.failures[p.ID]; ok {
			row.Failure = &failed
		}
		rows = append(rows, row)
	}
	slices.SortStableFunc(rows, func(a, b Row) int {
		if c := strings.Compare(a.Agent, b.Agent); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	return rows, nil
}

func (e *Engine) connected() (pluginsdk.Host, error) {
	if host := e.host(); host != nil {
		return host, nil
	}
	return nil, status.Error(codes.Unavailable, "Kandev is not connected yet")
}

func (e *Engine) timestamp() string { return e.now().UTC().Format(time.RFC3339) }

func listProfiles(ctx context.Context, host pluginsdk.Host) ([]pluginsdk.AgentProfile, error) {
	var out []pluginsdk.AgentProfile
	page := pluginsdk.Page{Limit: pageSize}
	for {
		profiles, info, err := host.AgentProfiles().List(ctx, page)
		if err != nil {
			return nil, err
		}
		for _, p := range profiles {
			if p.Kind != kindDynamic {
				out = append(out, p)
			}
		}
		if info == nil || !info.HasMore || info.NextCursor == "" {
			return out, nil
		}
		page.Cursor = info.NextCursor
	}
}

func findProfile(ctx context.Context, host pluginsdk.Host, profileID string) (pluginsdk.AgentProfile, error) {
	profiles, err := listProfiles(ctx, host)
	if err != nil {
		return pluginsdk.AgentProfile{}, err
	}
	for _, p := range profiles {
		if p.ID == profileID {
			return p, nil
		}
	}
	return pluginsdk.AgentProfile{}, ErrProfileNotFound
}

// describe adds the reported name to a model ID.
func describe(models []family.Model, id string) family.Model {
	for _, m := range models {
		if m.ID == id {
			return m
		}
	}
	return family.Model{ID: id}
}

func decodeReport(value map[string]any) report {
	out := report{at: text(value, "at")}
	list, _ := value["models"].([]any)
	for _, item := range list {
		if m, ok := item.(map[string]any); ok {
			out.models = append(out.models, family.Model{ID: text(m, "id"), Name: text(m, "name")})
		}
	}
	return out
}

func text(value map[string]any, key string) string {
	s, _ := value[key].(string)
	return s
}

// failure keeps Kandev's own explanation for refusals, which it writes for
// users, and names every other cause by its code only.
func failure(err error) Failure {
	code := status.Code(err)
	if errors.Is(err, context.DeadlineExceeded) {
		code = codes.DeadlineExceeded
	}
	switch code {
	case codes.FailedPrecondition:
		return Failure{Code: "refused", Message: status.Convert(err).Message()}
	case codes.Unavailable, codes.DeadlineExceeded:
		return Failure{Code: "unavailable"}
	case codes.PermissionDenied:
		return Failure{Code: "denied"}
	case codes.Unimplemented:
		return Failure{Code: "unsupported"}
	default:
		return Failure{Code: "failed"}
	}
}
