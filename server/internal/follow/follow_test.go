package follow

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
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
// replacement contract. The hooks delay or break one call.
type fakeHost struct {
	pluginsdk.UnimplementedHostData
	mu       sync.Mutex
	state    map[string]map[string]any
	profiles []pluginsdk.AgentProfile
	writes   []pluginsdk.ReplaceProfileModelInput
	reads    int

	// onRead answers a model read. Without it Kandev has no model read.
	onRead func(ctx context.Context) ([]family.Model, error)
	// onProfiles runs before the profiles are listed.
	onProfiles func()
	// onWriter runs before the writer for a change is returned.
	onWriter func()
	// onReplace runs before the saved model is compared, afterReplace once a new
	// one is saved.
	onReplace, afterReplace func(ctx context.Context) error
	// onState wraps each access to one state key. apply does the work.
	onState func(ctx context.Context, op, key string, apply func()) error
}

func (h *fakeHost) AgentProfiles() pluginsdk.AgentProfileReader { return profileAPI{h} }
func (h *fakeHost) AgentProfileModels() pluginsdk.AgentProfileModelWriter {
	if h.onWriter != nil {
		h.onWriter()
	}
	return profileAPI{h}
}
func (h *fakeHost) AgentProfileModelLists() pluginsdk.AgentProfileModelListReader {
	return profileAPI{h}
}

func (h *fakeHost) readCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.reads
}

// offer lets every read return the models.
func (h *fakeHost) offer(models ...family.Model) {
	h.onRead = func(context.Context) ([]family.Model, error) { return models, nil }
}

type profileAPI struct{ h *fakeHost }

// List returns one profile per page, so that callers must follow the cursor.
func (p profileAPI) List(_ context.Context, page pluginsdk.Page) ([]pluginsdk.AgentProfile, *pluginsdk.PageInfo, error) {
	if p.h.onProfiles != nil {
		p.h.onProfiles()
	}
	p.h.mu.Lock()
	defer p.h.mu.Unlock()
	i, _ := strconv.Atoi(page.Cursor)
	if i >= len(p.h.profiles) {
		return nil, &pluginsdk.PageInfo{}, nil
	}
	more := i+1 < len(p.h.profiles)
	return p.h.profiles[i : i+1], &pluginsdk.PageInfo{HasMore: more, NextCursor: strconv.Itoa(i + 1)}, nil
}

func (p profileAPI) Get(ctx context.Context, _ string) (*pluginsdk.AgentProfileModelList, error) {
	if p.h.onRead == nil {
		return nil, status.Error(codes.Unimplemented, "unknown method")
	}
	p.h.mu.Lock()
	p.h.reads++
	p.h.mu.Unlock()
	models, err := p.h.onRead(ctx)
	if err != nil {
		return nil, err
	}
	list := &pluginsdk.AgentProfileModelList{CheckedAt: readTime}
	for _, m := range models {
		list.Models = append(list.Models, pluginsdk.AgentProfileModel{ID: m.ID, Name: m.Name})
	}
	return list, nil
}

func (p profileAPI) Replace(ctx context.Context, in pluginsdk.ReplaceProfileModelInput) (*pluginsdk.ReplaceProfileModelResult, error) {
	if p.h.onReplace != nil {
		if err := p.h.onReplace(ctx); err != nil {
			return nil, err
		}
	}
	result, err := p.replace(in)
	if err == nil && result.Outcome == pluginsdk.ProfileModelReplaced && p.h.afterReplace != nil {
		if err := p.h.afterReplace(ctx); err != nil {
			return nil, err
		}
	}
	return result, err
}

func (p profileAPI) replace(in pluginsdk.ReplaceProfileModelInput) (*pluginsdk.ReplaceProfileModelResult, error) {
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

func (h *fakeHost) access(ctx context.Context, op, key string, work func()) error {
	apply := func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		work()
	}
	if h.onState != nil {
		return h.onState(ctx, op, key, apply)
	}
	apply()
	return nil
}

func (h *fakeHost) GetState(ctx context.Context, _, _, key string) (value map[string]any, ok bool, err error) {
	err = h.access(ctx, "get", key, func() { value, ok = h.state[key] })
	return value, ok, err
}

func (h *fakeHost) SetState(ctx context.Context, _, _, key string, value map[string]any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	var stored map[string]any
	if err := json.Unmarshal(data, &stored); err != nil {
		return err
	}
	return h.access(ctx, "set", key, func() { h.state[key] = stored })
}

func (h *fakeHost) DeleteState(ctx context.Context, _, _, key string) error {
	return h.access(ctx, "delete", key, func() { delete(h.state, key) })
}

func (h *fakeHost) ListState(ctx context.Context, _, _ string) (out []pluginsdk.StateEntry, err error) {
	err = h.access(ctx, "list", "", func() {
		for key, value := range h.state {
			out = append(out, pluginsdk.StateEntry{Key: key, Value: value})
		}
	})
	return out, err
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

// readTime is when Kandev discovered the models of every read.
const readTime = "2026-12-27T10:00:00Z"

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
	got, err := e.SessionModels(t.Context(), "s-"+profileID, "", models)
	require.NoError(t, err)
	require.Equal(t, &Report{ProfileID: profileID, Models: models}, got)
}

// turnOn waits for the check that turning on the switch starts.
func turnOn(t *testing.T, e *Engine, profileID string) {
	t.Helper()
	checked, err := e.SetSwitch(t.Context(), profileID, true, true)
	require.NoError(t, err)
	<-checked
}

func turnOff(t *testing.T, e *Engine, profileID string) {
	t.Helper()
	checked, err := e.SetSwitch(t.Context(), profileID, false, false)
	require.NoError(t, err)
	require.Nil(t, checked)
}

// check runs one check as after a session's report without a list of its own.
func check(t *testing.T, e *Engine, cause Cause) error {
	t.Helper()
	_, err := e.check(t.Context(), "p", cause)
	return err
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

	require.NoError(t, check(t, e, Cause{}))
	require.Empty(t, host.writes, "the switch is off by default")

	turnOn(t, e, "p")
	require.NoError(t, check(t, e, Cause{}))
	require.NoError(t, check(t, e, Cause{}))
	require.Equal(t, []pluginsdk.ReplaceProfileModelInput{
		{ProfileID: "p", Field: pluginsdk.ProfileModelStart, Expected: opus55.ID, Model: opus57.ID},
	}, host.writes)

	require.Equal(t, Row{
		ID: "p", Agent: "OMP", Name: "Main", Model: opus57, Family: "Opus", Latest: &opus57,
		SeenAt: "1970-01-01T00:00:00Z", On: true, CanFollow: true, RequireExact: true,
		Change: &Change{From: opus55.ID, To: opus57.ID, At: "1970-01-01T00:00:00Z"},
	}, row(t, e, "p"))
	require.Equal(t, opus55, row(t, e, "other").Model)
}

func TestCheckFollowsTheUsersChoice(t *testing.T) {
	e, host := setup(t, opus57.ID)
	turnOn(t, e, "p")
	reportModels(t, e, "p", opus55, opus56, opus57, sol6, sol61)

	host.setModel("p", sol6.ID)
	require.NoError(t, check(t, e, Cause{}))
	require.Equal(t, sol61.ID, row(t, e, "p").Model.ID, "another family is followed")

	host.setModel("p", opus55.ID)
	require.NoError(t, check(t, e, Cause{}))
	require.Equal(t, opus57.ID, row(t, e, "p").Model.ID, "an older version is moved up")

	host.setModel("p", opus55.ID)
	turnOff(t, e, "p")
	require.NoError(t, check(t, e, Cause{}))
	require.Equal(t, opus55.ID, row(t, e, "p").Model.ID, "off keeps an older version")
}

func TestCheckNeverLowersOrGuesses(t *testing.T) {
	for _, model := range []string{"a/opus-5-9", "a/haiku-3", "b/opus-5-5", "a/opus"} {
		e, host := setup(t, model)
		turnOn(t, e, "p")
		reportModels(t, e, "p", opus55, opus57, sol61)
		require.NoError(t, check(t, e, Cause{}))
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
			turnOn(t, e, "p")
			reportModels(t, e, "p", tc.older, tc.newer)
			require.NoError(t, check(t, e, Cause{}))
			require.Empty(t, host.writes)
			require.Equal(t, &tc.newer, row(t, e, "p").Latest)

			host.setModel("p", tc.older.ID)
			require.NoError(t, check(t, e, Cause{}))
			require.Equal(t, tc.newer, row(t, e, "p").Model)
		})
	}
}

func TestCheckKeepsTheTierThatOnlyTheNameShows(t *testing.T) {
	k3 := family.Model{ID: "amazon-bedrock/us.moonshotai.kimi-k3", Name: "Kimi K3 (US)"}
	pro := family.Model{ID: "amazon-bedrock/us.moonshotai.kimi-k3.1", Name: "Kimi K3.1 Pro Highspeed (US)"}
	k32 := family.Model{ID: "amazon-bedrock/us.moonshotai.kimi-k3.2", Name: "Kimi K3.2 (US)"}
	e, host := setup(t, k3.ID)
	turnOn(t, e, "p")
	reportModels(t, e, "p", k3, pro)
	require.NoError(t, check(t, e, Cause{}))
	require.Empty(t, host.writes)
	require.Equal(t, &k3, row(t, e, "p").Latest)

	reportModels(t, e, "p", k3, pro, k32)
	require.NoError(t, check(t, e, Cause{}))
	require.Equal(t, k32, row(t, e, "p").Model)
}

func TestCheckKeepsAModelWhoseNameIsMoreExactThanItsID(t *testing.T) {
	december := family.Model{ID: "aimlapi/deepseek/deepseek-v4-flash", Name: "DeepSeek V4.1 Flash 1214"}
	september := family.Model{ID: "aimlapi/deepseek/deepseek-v4.1-flash", Name: "DeepSeek V4.1 Flash"}
	e, host := setup(t, december.ID)
	turnOn(t, e, "p")
	reportModels(t, e, "p", december, september)
	require.NoError(t, check(t, e, Cause{}))
	require.Empty(t, host.writes)
}

func TestCheckDecidesAgainAfterAConcurrentChange(t *testing.T) {
	e, host := setup(t, opus55.ID)
	turnOn(t, e, "p")
	reportModels(t, e, "p", opus55, opus57, sol6, sol61)
	host.onReplace = func(context.Context) error {
		host.onReplace = nil
		host.setModel("p", sol6.ID)
		return nil
	}
	require.NoError(t, check(t, e, Cause{}))
	require.Equal(t, sol61.ID, row(t, e, "p").Model.ID)
	require.Len(t, host.writes, 1)
	require.Equal(t, sol6.ID, host.writes[0].Expected)
}

func TestAModelSavedDuringACheckIsJudgedByItsOwnAccount(t *testing.T) {
	// The new account uses the same ID for an older version. Its list can lack names.
	named := []family.Model{{ID: "a/flash", Name: "Flash 3"}, {ID: "a/flash-4"}}
	idOnly := []family.Model{{ID: "a/flash", Name: "a/flash"}, {ID: "a/flash-4", Name: "a/flash-4"}}
	for during, offered := range map[string][]family.Model{
		"read": named, "change": named, "read without names": idOnly, "change without names": idOnly,
	} {
		t.Run(during, func(t *testing.T) {
			e, host := setup(t, opus55.ID)
			save := func() {
				host.setModel("p", "a/flash-4")
				host.offer(offered...)
			}
			earlier := []family.Model{opus57, {ID: "a/flash", Name: "Flash 5"}}
			host.offer(earlier...)
			if strings.HasPrefix(during, "read") {
				host.onRead = func(context.Context) ([]family.Model, error) { save(); return earlier, nil }
			} else {
				host.onReplace = func(context.Context) error { host.onReplace = nil; save(); return nil }
			}
			turnOn(t, e, "p")
			require.Empty(t, host.writes)
			require.Equal(t, "a/flash-4", row(t, e, "p").Model.ID)
			require.Nil(t, row(t, e, "p").Failure)
			require.Equal(t, 2, host.readCount())
		})
	}
}

func TestCheckGivesUpWhenTheModelKeepsChanging(t *testing.T) {
	e, host := setup(t, opus55.ID)
	turnOn(t, e, "p")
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
	require.Error(t, check(t, e, Cause{}))
	require.Empty(t, host.writes)
}

func TestFailedCheckChangesNothingAndRecovers(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want Failure
	}{
		{status.Error(codes.FailedPrecondition, "The profile does not offer this model."), Failure{"refused", "The profile does not offer this model."}},
		{status.Error(codes.Unavailable, "probe path /secret"), Failure{"unconfirmed", ""}},
		{status.Error(codes.PermissionDenied, "x"), Failure{"denied", ""}},
		{status.Error(codes.Unimplemented, "x"), Failure{"unsupported", ""}},
		{status.Error(codes.NotFound, "x"), Failure{"failed", ""}},
		{errors.New("x"), Failure{"unconfirmed", ""}},
	} {
		e, host := setup(t, opus55.ID)
		turnOn(t, e, "p")
		reportModels(t, e, "p", opus55, opus57)
		host.onReplace = func(context.Context) error { return tc.err }
		require.Error(t, check(t, e, Cause{}))
		got := row(t, e, "p")
		require.Equal(t, opus55, got.Model)
		require.Equal(t, &tc.want, got.Failure)
		require.Nil(t, got.Change)

		host.onReplace = nil
		require.NoError(t, check(t, e, Cause{}))
		require.Nil(t, row(t, e, "p").Failure)
		require.Equal(t, opus57, row(t, e, "p").Model)
	}
}

func TestSwitchingOffStopsARunningCheck(t *testing.T) {
	e, host := setup(t, opus55.ID)
	waiting := make(chan struct{})
	host.onRead = func(ctx context.Context) ([]family.Model, error) {
		close(waiting)
		<-ctx.Done()
		return nil, status.FromContextError(ctx.Err()).Err()
	}
	checked, err := e.SetSwitch(t.Context(), "p", true, true)
	require.NoError(t, err)
	<-waiting
	turnOff(t, e, "p")
	<-checked
	got := row(t, e, "p")
	require.False(t, got.On)
	require.Equal(t, opus55.ID, got.Model.ID)
	require.Nil(t, got.Failure)
	require.Empty(t, host.writes)
}

func TestSessionEventsJoinInEitherOrder(t *testing.T) {
	e, _ := setup(t, opus55.ID)
	got, err := e.SessionModels(t.Context(), "s", "2026-12-27T09:00:00Z", []family.Model{opus55, opus57})
	require.NoError(t, err)
	require.Nil(t, got)
	got, err = e.SessionModels(t.Context(), "s", "2026-12-27T09:05:00Z", nil)
	require.NoError(t, err)
	require.Nil(t, got, "an empty list does not replace the pending one")
	got, err = e.SessionProfile(t.Context(), "s", "p")
	require.NoError(t, err)
	require.Equal(t, &Report{ProfileID: "p", Models: []family.Model{opus55, opus57}}, got)
	require.Equal(t, &opus57, row(t, e, "p").Latest)
	require.Equal(t, "2026-12-27T09:00:00Z", row(t, e, "p").SeenAt, "the time of the report, not of its profile")

	got, err = e.SessionProfile(t.Context(), "s", "p")
	require.NoError(t, err)
	require.Nil(t, got, "a repeated state event starts no check")
}

func TestARestartNeedsNoRecovery(t *testing.T) {
	e, host := setup(t, opus55.ID)
	turnOn(t, e, "p")
	reportModels(t, e, "p", opus55, opus57)

	restarted := New(func() pluginsdk.Host { return host }, time.Now)
	require.NoError(t, check(t, restarted, Cause{}))
	require.Equal(t, opus57, row(t, restarted, "p").Model)
}

func TestUnknownProfilesCannotBeTurnedOn(t *testing.T) {
	e, host := setup(t, opus55.ID)
	for _, id := range []string{"missing", "d"} {
		_, err := e.SetSwitch(t.Context(), id, true, true)
		require.ErrorIs(t, err, ErrProfileNotFound)
	}
	require.Empty(t, host.state)
}

func TestListWithoutHost(t *testing.T) {
	e := New(func() pluginsdk.Host { return nil }, time.Now)
	_, err := e.List(t.Context())
	require.Equal(t, codes.Unavailable, status.Code(err))
}
