package follow

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/kdlbs/kandev/pluginsdk"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"kandev-plugin-latest-models/server/internal/family"
)

// fakeHost stores state and profiles as Kandev does and applies the documented
// replacement contract. onReplace runs before the saved model is compared.
type fakeHost struct {
	pluginsdk.UnimplementedHostData
	mu        sync.Mutex
	state     map[string]map[string]any
	profiles  []pluginsdk.AgentProfile
	writes    []pluginsdk.ReplaceProfileModelInput
	onReplace func(ctx context.Context) error
}

func (h *fakeHost) AgentProfiles() pluginsdk.AgentProfileReader           { return profileAPI{h} }
func (h *fakeHost) AgentProfileModels() pluginsdk.AgentProfileModelWriter { return profileAPI{h} }

type profileAPI struct{ h *fakeHost }

// List returns one profile per page, so that callers must follow the cursor.
func (p profileAPI) List(_ context.Context, page pluginsdk.Page) ([]pluginsdk.AgentProfile, *pluginsdk.PageInfo, error) {
	p.h.mu.Lock()
	defer p.h.mu.Unlock()
	i, _ := strconv.Atoi(page.Cursor)
	if i >= len(p.h.profiles) {
		return nil, &pluginsdk.PageInfo{}, nil
	}
	more := i+1 < len(p.h.profiles)
	return p.h.profiles[i : i+1], &pluginsdk.PageInfo{HasMore: more, NextCursor: strconv.Itoa(i + 1)}, nil
}

func (p profileAPI) Replace(ctx context.Context, in pluginsdk.ReplaceProfileModelInput) (*pluginsdk.ReplaceProfileModelResult, error) {
	if p.h.onReplace != nil {
		if err := p.h.onReplace(ctx); err != nil {
			return nil, err
		}
	}
	p.h.mu.Lock()
	defer p.h.mu.Unlock()
	for i := range p.h.profiles {
		profile := &p.h.profiles[i]
		if profile.ID != in.ProfileID {
			continue
		}
		if profile.Model != in.Expected {
			return &pluginsdk.ReplaceProfileModelResult{Outcome: pluginsdk.ProfileModelConflict, CurrentModel: profile.Model}, nil
		}
		profile.Model = in.Model
		p.h.writes = append(p.h.writes, in)
		return &pluginsdk.ReplaceProfileModelResult{Outcome: pluginsdk.ProfileModelReplaced, CurrentModel: in.Model}, nil
	}
	return nil, status.Error(codes.NotFound, "agent profile not found")
}

func (h *fakeHost) GetState(_ context.Context, _, _, key string) (map[string]any, bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	value, ok := h.state[key]
	return value, ok, nil
}

func (h *fakeHost) SetState(_ context.Context, _, _, key string, value map[string]any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	var stored map[string]any
	if err := json.Unmarshal(data, &stored); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.state[key] = stored
	return nil
}

func (h *fakeHost) DeleteState(_ context.Context, _, _, key string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.state, key)
	return nil
}

func (h *fakeHost) ListState(context.Context, string, string) ([]pluginsdk.StateEntry, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []pluginsdk.StateEntry
	for key, value := range h.state {
		out = append(out, pluginsdk.StateEntry{Key: key, Value: value})
	}
	return out, nil
}

func (h *fakeHost) GetConfig(context.Context) (map[string]any, error)       { return nil, nil }
func (h *fakeHost) RevealSecret(context.Context, string) (string, error)    { return "", nil }
func (h *fakeHost) GetSecret(context.Context, string) (string, bool, error) { return "", false, nil }
func (h *fakeHost) SetSecret(context.Context, string, string) error         { return nil }
func (h *fakeHost) DeleteSecret(context.Context, string) error              { return nil }
func (h *fakeHost) EmitEvent(context.Context, string, map[string]any) error { return nil }

func (h *fakeHost) setModel(id, model string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.profiles {
		if h.profiles[i].ID == id {
			h.profiles[i].Model = model
		}
	}
}

var (
	opus55 = family.Model{ID: "a/opus-5-5", Name: "Opus 5.5"}
	opus56 = family.Model{ID: "a/opus-5-6", Name: "Opus 5.6"}
	opus57 = family.Model{ID: "a/opus-5-7", Name: "Opus 5.7"}
	sol6   = family.Model{ID: "a/sol-6", Name: "Sol 6"}
	sol61  = family.Model{ID: "a/sol-6.1", Name: "Sol 6.1"}
)

func setup(t *testing.T, model string) (*Engine, *fakeHost) {
	t.Helper()
	host := &fakeHost{state: map[string]map[string]any{}, profiles: []pluginsdk.AgentProfile{
		{ID: "other", DisplayName: "OMP", Name: "Other", Model: opus55.ID},
		{ID: "p", DisplayName: "OMP", Name: "Main", Model: model, RequireExactModel: true},
		{ID: "d", DisplayName: "Dynamic", Name: "Route", Kind: "dynamic"},
	}}
	return New(func() pluginsdk.Host { return host }, func() time.Time { return time.Unix(0, 0) }), host
}

func reportModels(t *testing.T, e *Engine, profileID string, models ...family.Model) {
	t.Helper()
	_, err := e.SessionProfile(t.Context(), "s-"+profileID, profileID)
	require.NoError(t, err)
	got, err := e.SessionModels(t.Context(), "s-"+profileID, models)
	require.NoError(t, err)
	require.Equal(t, profileID, got)
}

func row(t *testing.T, e *Engine, id string) Row {
	t.Helper()
	rows, err := e.List(t.Context())
	require.NoError(t, err)
	for _, r := range rows {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("no row for %s", id)
	return Row{}
}

func TestCheckMovesASwitchedOnProfileOnce(t *testing.T) {
	e, host := setup(t, opus55.ID)
	reportModels(t, e, "p", opus55, opus56, opus57, sol61)
	reportModels(t, e, "other", opus55, opus57)

	require.NoError(t, e.Check(t.Context(), "p"))
	require.Empty(t, host.writes, "the switch is off by default")

	require.NoError(t, e.SetSwitch(t.Context(), "p", true))
	require.NoError(t, e.Check(t.Context(), "p"))
	require.NoError(t, e.Check(t.Context(), "p"))
	require.Equal(t, []pluginsdk.ReplaceProfileModelInput{
		{ProfileID: "p", Field: pluginsdk.ProfileModelStart, Expected: opus55.ID, Model: opus57.ID},
	}, host.writes)

	require.Equal(t, Row{
		ID: "p", Agent: "OMP", Name: "Main", Model: opus57, Family: "Opus", Latest: &opus57,
		SeenAt: "1970-01-01T00:00:00Z", On: true, RequireExact: true,
		Change: &Change{From: opus55.ID, To: opus57.ID, At: "1970-01-01T00:00:00Z"},
	}, row(t, e, "p"))
	require.Equal(t, opus55, row(t, e, "other").Model)
}

func TestCheckFollowsTheUsersChoice(t *testing.T) {
	e, host := setup(t, opus57.ID)
	require.NoError(t, e.SetSwitch(t.Context(), "p", true))
	reportModels(t, e, "p", opus55, opus56, opus57, sol6, sol61)

	host.setModel("p", sol6.ID)
	require.NoError(t, e.Check(t.Context(), "p"))
	require.Equal(t, sol61.ID, row(t, e, "p").Model.ID, "another family is followed")

	host.setModel("p", opus55.ID)
	require.NoError(t, e.Check(t.Context(), "p"))
	require.Equal(t, opus57.ID, row(t, e, "p").Model.ID, "an older version is moved up")

	host.setModel("p", opus55.ID)
	require.NoError(t, e.SetSwitch(t.Context(), "p", false))
	require.NoError(t, e.Check(t.Context(), "p"))
	require.Equal(t, opus55.ID, row(t, e, "p").Model.ID, "off keeps an older version")
}

func TestCheckNeverLowersOrGuesses(t *testing.T) {
	for _, model := range []string{"a/opus-5-9", "default", "", "a/haiku-3", "b/opus-5-5"} {
		e, host := setup(t, model)
		require.NoError(t, e.SetSwitch(t.Context(), "p", true))
		reportModels(t, e, "p", opus55, opus57, sol61)
		require.NoError(t, e.Check(t.Context(), "p"))
		require.Empty(t, host.writes, model)
	}
}

// The models and names are from provider catalogs. Version 0.1.0 moved the newer
// model of each pair to the older one.
func TestCheckKeepsTheNewerReleaseAndLeavesTheOlderOne(t *testing.T) {
	for name, tc := range map[string]struct{ older, newer family.Model }{
		"Grok": {
			family.Model{ID: "openrouter/x-ai/grok-4.20", Name: "Grok 4.20"},
			family.Model{ID: "openrouter/x-ai/grok-4.7", Name: "Grok 4.7"},
		},
		"Venice GPT Luna": {
			family.Model{ID: "venice/openai-gpt-56-luna", Name: "GPT-5.6 Luna"},
			family.Model{ID: "venice/openai-gpt-6-luna", Name: "GPT-6 Luna"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, host := setup(t, tc.newer.ID)
			require.NoError(t, e.SetSwitch(t.Context(), "p", true))
			reportModels(t, e, "p", tc.older, tc.newer)
			require.NoError(t, e.Check(t.Context(), "p"))
			require.Empty(t, host.writes)
			require.Equal(t, &tc.newer, row(t, e, "p").Latest)

			host.setModel("p", tc.older.ID)
			require.NoError(t, e.Check(t.Context(), "p"))
			require.Equal(t, tc.newer, row(t, e, "p").Model)
		})
	}
}

func TestCheckKeepsTheTierThatOnlyTheNameShows(t *testing.T) {
	k3 := family.Model{ID: "amazon-bedrock/us.moonshotai.kimi-k3", Name: "Kimi K3 (US)"}
	pro := family.Model{ID: "amazon-bedrock/us.moonshotai.kimi-k3.1", Name: "Kimi K3.1 Pro Highspeed (US)"}
	k32 := family.Model{ID: "amazon-bedrock/us.moonshotai.kimi-k3.2", Name: "Kimi K3.2 (US)"}
	e, host := setup(t, k3.ID)
	require.NoError(t, e.SetSwitch(t.Context(), "p", true))
	reportModels(t, e, "p", k3, pro)
	require.NoError(t, e.Check(t.Context(), "p"))
	require.Empty(t, host.writes)
	require.Equal(t, &k3, row(t, e, "p").Latest)

	reportModels(t, e, "p", k3, pro, k32)
	require.NoError(t, e.Check(t.Context(), "p"))
	require.Equal(t, k32, row(t, e, "p").Model)
}

func TestCheckKeepsAModelWhoseNameIsMoreExactThanItsID(t *testing.T) {
	december := family.Model{ID: "aimlapi/deepseek/deepseek-v4-flash", Name: "DeepSeek V4.1 Flash 1214"}
	september := family.Model{ID: "aimlapi/deepseek/deepseek-v4.1-flash", Name: "DeepSeek V4.1 Flash"}
	e, host := setup(t, december.ID)
	require.NoError(t, e.SetSwitch(t.Context(), "p", true))
	reportModels(t, e, "p", december, september)
	require.NoError(t, e.Check(t.Context(), "p"))
	require.Empty(t, host.writes)
}

func TestCheckDecidesAgainAfterAConcurrentChange(t *testing.T) {
	e, host := setup(t, opus55.ID)
	require.NoError(t, e.SetSwitch(t.Context(), "p", true))
	reportModels(t, e, "p", opus55, opus57, sol6, sol61)
	host.onReplace = func(context.Context) error {
		host.onReplace = nil
		host.setModel("p", sol6.ID)
		return nil
	}
	require.NoError(t, e.Check(t.Context(), "p"))
	require.Equal(t, sol61.ID, row(t, e, "p").Model.ID)
	require.Len(t, host.writes, 1)
	require.Equal(t, sol6.ID, host.writes[0].Expected)
}

func TestCheckGivesUpWhenTheModelKeepsChanging(t *testing.T) {
	e, host := setup(t, opus55.ID)
	require.NoError(t, e.SetSwitch(t.Context(), "p", true))
	reportModels(t, e, "p", opus55, opus56, opus57)
	other := opus56.ID
	host.onReplace = func(context.Context) error {
		host.setModel("p", other)
		if other == opus56.ID {
			other = opus55.ID
		} else {
			other = opus56.ID
		}
		return nil
	}
	require.Error(t, e.Check(t.Context(), "p"))
	require.Empty(t, host.writes)
}

func TestFailedCheckChangesNothingAndRecovers(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want Failure
	}{
		{status.Error(codes.FailedPrecondition, "The profile does not offer this model."), Failure{"refused", "The profile does not offer this model."}},
		{status.Error(codes.Unavailable, "probe path /secret"), Failure{"unavailable", ""}},
		{status.Error(codes.PermissionDenied, "x"), Failure{"denied", ""}},
		{status.Error(codes.Unimplemented, "x"), Failure{"unsupported", ""}},
		{errors.New("x"), Failure{"failed", ""}},
	} {
		e, host := setup(t, opus55.ID)
		require.NoError(t, e.SetSwitch(t.Context(), "p", true))
		reportModels(t, e, "p", opus55, opus57)
		host.onReplace = func(context.Context) error { return tc.err }
		require.Error(t, e.Check(t.Context(), "p"))
		got := row(t, e, "p")
		require.Equal(t, opus55, got.Model)
		require.Equal(t, &tc.want, got.Failure)
		require.Nil(t, got.Change)

		host.onReplace = nil
		require.NoError(t, e.Check(t.Context(), "p"))
		require.Nil(t, row(t, e, "p").Failure)
		require.Equal(t, opus57, row(t, e, "p").Model)
	}
}

func TestSwitchingOffStopsARunningCheck(t *testing.T) {
	e, host := setup(t, opus55.ID)
	require.NoError(t, e.SetSwitch(t.Context(), "p", true))
	reportModels(t, e, "p", opus55, opus57)
	waiting := make(chan struct{})
	host.onReplace = func(ctx context.Context) error {
		close(waiting)
		<-ctx.Done()
		return status.FromContextError(ctx.Err()).Err()
	}
	result := make(chan error)
	go func() { result <- e.Check(context.Background(), "p") }()
	<-waiting
	require.NoError(t, e.SetSwitch(t.Context(), "p", false))
	require.Error(t, <-result)
	got := row(t, e, "p")
	require.False(t, got.On)
	require.Equal(t, opus55, got.Model)
	require.Nil(t, got.Failure)
}

func TestSessionEventsJoinInEitherOrder(t *testing.T) {
	e, _ := setup(t, opus55.ID)
	got, err := e.SessionModels(t.Context(), "s", []family.Model{opus55, opus57})
	require.NoError(t, err)
	require.Empty(t, got)
	got, err = e.SessionModels(t.Context(), "s", nil)
	require.NoError(t, err)
	require.Empty(t, got, "an empty list does not replace the pending one")
	got, err = e.SessionProfile(t.Context(), "s", "p")
	require.NoError(t, err)
	require.Equal(t, "p", got)
	require.Equal(t, &opus57, row(t, e, "p").Latest)

	got, err = e.SessionProfile(t.Context(), "s", "p")
	require.NoError(t, err)
	require.Empty(t, got, "a repeated state event starts no check")
}

func TestARestartNeedsNoRecovery(t *testing.T) {
	e, host := setup(t, opus55.ID)
	require.NoError(t, e.SetSwitch(t.Context(), "p", true))
	reportModels(t, e, "p", opus55, opus57)

	restarted := New(func() pluginsdk.Host { return host }, time.Now)
	require.NoError(t, restarted.Check(t.Context(), "p"))
	require.Equal(t, opus57, row(t, restarted, "p").Model)
}

func TestDeletedAndUnknownProfiles(t *testing.T) {
	e, host := setup(t, opus55.ID)
	require.ErrorIs(t, e.SetSwitch(t.Context(), "missing", true), ErrProfileNotFound)
	require.ErrorIs(t, e.SetSwitch(t.Context(), "d", true), ErrProfileNotFound)

	require.NoError(t, e.SetSwitch(t.Context(), "p", true))
	reportModels(t, e, "p", opus55, opus57)
	host.profiles = host.profiles[:1]
	require.NoError(t, e.Check(t.Context(), "p"))
	require.Empty(t, host.state)
}

func TestListWithoutHost(t *testing.T) {
	e := New(func() pluginsdk.Host { return nil }, time.Now)
	_, err := e.List(t.Context())
	require.Equal(t, codes.Unavailable, status.Code(err))
}
