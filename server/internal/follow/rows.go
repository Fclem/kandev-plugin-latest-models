package follow

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/kdlbs/kandev/pluginsdk"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"kandev-plugin-latest-models/server/internal/family"
)

const (
	kindDynamic = "dynamic"
	pageSize    = 100
)

// Failure tells the user why the last check changed nothing, or that a change is
// not confirmed.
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
	ID     string        `json:"id"`
	Agent  string        `json:"agent"`
	Name   string        `json:"name"`
	Model  family.Model  `json:"model"`
	Family string        `json:"family,omitempty"`
	Latest *family.Model `json:"latest,omitempty"`
	SeenAt string        `json:"seen_at,omitempty"`
	On     bool          `json:"on"`
	// CanFollow is false for a moving alias or an empty Start model.
	CanFollow    bool     `json:"can_follow"`
	Checking     bool     `json:"checking"`
	RequireExact bool     `json:"require_exact"`
	Change       *Change  `json:"change,omitempty"`
	Failure      *Failure `json:"failure,omitempty"`
}

// unconfirmedError is the end of a change that Kandev may have saved.
type unconfirmedError struct{ err error }

func (e *unconfirmedError) Error() string { return "change not confirmed: " + e.err.Error() }
func (e *unconfirmedError) Unwrap() error { return e.err }

// List returns every profile that runs one concrete agent, sorted for display.
func (e *Engine) List(ctx context.Context) ([]Row, error) {
	host, err := e.connected()
	if err != nil {
		return nil, err
	}
	// A check that runs at any time while the rows are read shows as running,
	// because the rows can be older than its result.
	idle := e.idle()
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
		known := decodeKnown(state[modelsPrefix+p.ID])
		row := Row{
			ID: p.ID, Agent: p.DisplayName, Name: p.Name, Model: describe(known.models, p.Model),
			SeenAt: known.at, RequireExact: p.RequireExactModel,
			CanFollow: family.Followable(p.Model),
		}
		_, row.On = state[switchPrefix+p.ID]
		if parsed, ok := family.Parse(row.Model); ok {
			row.Family = parsed.Label
			if latest, _, ok := family.Newest(known.models, parsed.Key); ok {
				row.Latest = &latest
			}
		}
		if change, ok := state[changePrefix+p.ID]; ok {
			row.Change = &Change{From: text(change, "from"), To: text(change, "to"), At: text(change, "at")}
		}
		if s := e.profiles[p.ID]; s != nil {
			row.Failure = s.failure
			row.Checking = s.begun != idle[p.ID]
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

// idle returns how many checks have begun for each profile that has none now.
func (e *Engine) idle() map[string]int {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make(map[string]int)
	for id, p := range e.profiles {
		if p.pending == 0 {
			out[id] = p.begun
		}
	}
	return out
}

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

// describe adds the known name to a model ID.
func describe(models []family.Model, id string) family.Model {
	for _, m := range models {
		if m.ID == id {
			return m
		}
	}
	return family.Model{ID: id}
}

// failure keeps Kandev's own explanation for refusals, which it writes for
// users, and names every other cause by its code only.
func failure(err error) Failure {
	var unconfirmed *unconfirmedError
	if errors.As(err, &unconfirmed) {
		return Failure{Code: "unconfirmed"}
	}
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
