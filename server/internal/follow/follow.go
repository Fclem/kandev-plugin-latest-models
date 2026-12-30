// Package follow keeps switched-on agent profiles on the newest version of
// their Start model's family.
package follow

import (
	"context"
	"errors"
	"fmt"
	"log"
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

	// maxAttempts bounds how often one check follows a concurrent change.
	maxAttempts = 3

	// checkTimeout covers a model read, for which Kandev can start the agent.
	checkTimeout = 2 * time.Minute
	// replaceTimeout covers one change. Kandev can discover the models twice for it.
	replaceTimeout = 2 * time.Minute
	// stateTimeout covers a switch change or the record of a model change.
	stateTimeout = 10 * time.Second

	// firstCheck lets Kandev finish its own start.
	firstCheck    = time.Minute
	checkInterval = time.Hour
)

var (
	// ErrProfileNotFound means that the profile does not exist or cannot be followed.
	ErrProfileNotFound = errors.New("agent profile not found")
	// ErrMovingModel means that the Start model is empty or a moving alias.
	ErrMovingModel = errors.New("the start model has no versions to follow")
	// ErrExactUnconfirmed means that the profile requires an exact model and the
	// user did not confirm that it may change.
	ErrExactUnconfirmed = errors.New("following an exact model needs a confirmation")
)

// Cause tells why a check runs. The zero value is a switch turned on.
type Cause struct {
	// Reported has the models that sessions reported. Without a higher version in it the
	// check starts no agent.
	Reported []family.Model
	// Hourly checks change nothing on a Kandev without the model read.
	Hourly bool
}

// profileState is what the engine knows about one profile until it restarts.
type profileState struct {
	// change is held by the switch change that is under way.
	change chan struct{}
	// turningOff stops every check until the switch is deleted.
	turningOff bool
	// pending counts checks and switch changes that wait or run.
	pending int
	// reported has the models of the session reports whose check waits.
	reported []family.Model
	// begun counts all checks and switch changes so far.
	begun int
	// cancel stops the running check. It does not reach a change already sent.
	cancel  context.CancelFunc
	failure *Failure
}

// Engine holds no truth of its own: switches and known lists live in Host
// state, and the Start model is read from the profile for every decision.
type Engine struct {
	host func() pluginsdk.Host
	now  func() time.Time

	// checks is held by the one check that runs.
	checks chan struct{}
	// known is held between looking at a stored model list and writing it.
	known sync.Mutex

	mu       sync.Mutex
	sessions map[string]session
	profiles map[string]*profileState
}

// New returns an engine. host may return nil until Kandev has connected.
func New(host func() pluginsdk.Host, now func() time.Time) *Engine {
	return &Engine{
		host: host, now: now, checks: make(chan struct{}, 1),
		sessions: map[string]session{}, profiles: map[string]*profileState{},
	}
}

// profile returns the state of a profile. The caller holds e.mu.
func (e *Engine) profile(id string) *profileState {
	p := e.profiles[id]
	if p == nil {
		p = &profileState{change: make(chan struct{}, 1)}
		e.profiles[id] = p
	}
	return p
}

// expect marks a profile as being checked until the returned function is called.
func (e *Engine) expect(profileID string) (done func()) {
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.profile(profileID)
	p.pending++
	p.begun++
	return func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		p.pending--
	}
}

// SetSwitch saves a profile's switch. The change does not depend on ctx, so a
// browser that disconnects does not interrupt it. Turning the switch on starts a
// check, and the returned channel closes when that check ends. It can start with
// an error too, because Kandev may have saved the switch.
func (e *Engine) SetSwitch(ctx context.Context, profileID string, on, exactConfirmed bool) (<-chan struct{}, error) {
	host, err := e.connected()
	if err != nil {
		return nil, err
	}
	defer e.expect(profileID)()
	e.mu.Lock()
	change := e.profile(profileID).change
	e.mu.Unlock()
	change <- struct{}{}
	defer func() { <-change }()

	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stateTimeout)
	defer cancel()
	if on {
		return e.turnOn(ctx, host, profileID, exactConfirmed)
	}
	return nil, e.turnOff(ctx, host, profileID)
}

func (e *Engine) turnOn(ctx context.Context, host pluginsdk.Host, profileID string, exactConfirmed bool) (<-chan struct{}, error) {
	profile, err := findProfile(ctx, host, profileID)
	if err != nil {
		return nil, err
	}
	if !family.Followable(profile.Model) {
		return nil, ErrMovingModel
	}
	if profile.RequireExactModel && !exactConfirmed {
		return nil, ErrExactUnconfirmed
	}
	err = host.SetState(ctx, stateScope, "", switchPrefix+profileID, map[string]any{"on": true})
	return e.StartCheck(profileID, Cause{}), err
}

func (e *Engine) turnOff(ctx context.Context, host pluginsdk.Host, profileID string) error {
	e.mu.Lock()
	p := e.profile(profileID)
	p.turningOff, p.failure = true, nil
	if p.cancel != nil {
		p.cancel()
	}
	e.mu.Unlock()
	err := host.DeleteState(ctx, stateScope, "", switchPrefix+profileID)
	e.mu.Lock()
	defer e.mu.Unlock()
	p.turningOff = false
	return err
}

// StartCheck runs a check that outlives the call that caused it. The returned
// channel closes when the check ends.
func (e *Engine) StartCheck(profileID string, cause Cause) <-chan struct{} {
	finished := make(chan struct{})
	done := e.expect(profileID)
	go func() {
		defer close(finished)
		defer done()
		_, _ = e.check(context.Background(), profileID, cause)
	}()
	return finished
}

// CheckReport starts a check for a session's report. While one waits for its turn,
// it takes further reports too, so that they never pile up.
func (e *Engine) CheckReport(report *Report) {
	e.mu.Lock()
	p := e.profile(report.ProfileID)
	waiting := len(p.reported) > 0
	for _, m := range report.Models {
		if !slices.Contains(p.reported, m) {
			p.reported = append(p.reported, m)
		}
	}
	e.mu.Unlock()
	if !waiting {
		e.StartCheck(report.ProfileID, Cause{Reported: report.Models})
	}
}

// Watch checks the switched-on profiles shortly after the start and then every
// hour. It ends with ctx, or when Kandev has no model read.
func (e *Engine) Watch(ctx context.Context) {
	for wait := firstCheck; ; wait = checkInterval {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if e.checkAll(ctx) == noModelRead {
			return
		}
	}
}

func (e *Engine) checkAll(ctx context.Context) result {
	profileIDs, err := e.switchedOn(ctx)
	if err != nil {
		log.Printf("switches could not be read: %v", status.Code(err))
	}
	for _, id := range profileIDs {
		done := e.expect(id)
		got, _ := e.check(ctx, id, Cause{Hourly: true})
		done()
		if got == noModelRead {
			return got
		}
	}
	return checked
}

func (e *Engine) switchedOn(ctx context.Context) ([]string, error) {
	host, err := e.connected()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, stateTimeout)
	defer cancel()
	entries, err := host.ListState(ctx, stateScope, "")
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, entry := range entries {
		if id, ok := strings.CutPrefix(entry.Key, switchPrefix); ok {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// result tells how far a check came.
type result int

const (
	// skipped means that nothing was checked, so an earlier failure still stands.
	skipped result = iota
	checked
	// noModelRead ends the hourly check.
	noModelRead
)

// check moves one switched-on profile to the newest version of its family. It
// can run at any time: without a higher version it changes nothing.
func (e *Engine) check(ctx context.Context, profileID string, cause Cause) (result, error) {
	select {
	case e.checks <- struct{}{}:
	case <-ctx.Done():
		return skipped, ctx.Err()
	}
	defer func() { <-e.checks }()
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()

	e.mu.Lock()
	p := e.profile(profileID)
	if cause.Reported != nil && p.reported != nil {
		cause.Reported, p.reported = p.reported, nil
	}
	if p.turningOff {
		e.mu.Unlock()
		return skipped, nil
	}
	p.cancel = cancel
	e.mu.Unlock()
	got, err := e.decide(ctx, profileID, cause)
	e.mu.Lock()
	defer e.mu.Unlock()
	p.cancel = nil
	var unconfirmed *unconfirmedError
	switch {
	case err == nil:
		if got == checked {
			p.failure = nil
		}
	case errors.As(err, &unconfirmed), !errors.Is(ctx.Err(), context.Canceled):
		f := failure(err)
		p.failure = &f
		log.Printf("check of agent profile %s: %v", profileID, status.Code(err))
	}
	return got, err
}

func (e *Engine) decide(ctx context.Context, profileID string, cause Cause) (result, error) {
	host, err := e.connected()
	if err != nil {
		return skipped, err
	}
	if _, on, err := host.GetState(ctx, stateScope, "", switchPrefix+profileID); err != nil || !on {
		return skipped, err
	}
	for range maxAttempts {
		got, conflict, err := e.attempt(ctx, host, profileID, cause)
		if !conflict {
			return got, err
		}
		cause.Reported = nil // the user's new model needs its own decision
	}
	return checked, errors.New("the profile's model keeps changing")
}

// attempt makes one decision. It looks at the profile before it reads the models:
// a model that the user saves after that causes a conflict, so it is never judged
// by a list from earlier settings.
func (e *Engine) attempt(ctx context.Context, host pluginsdk.Host, profileID string, cause Cause) (got result, conflict bool, err error) {
	// A missing profile can be deleted, which only the read can tell.
	profile, missing := findProfile(ctx, host, profileID)
	if missing != nil && (cause.Reported != nil || !errors.Is(missing, ErrProfileNotFound)) {
		return skipped, false, missing
	}
	if cause.Reported != nil {
		known, err := loadKnown(ctx, host, profileID)
		if err != nil || !reportsNewer(cause.Reported, known.describe(profile.Model)) {
			return skipped, false, err
		}
	}
	if err := ctx.Err(); err != nil {
		return skipped, false, err // the switch was turned off, or the time is over
	}
	list, err := readModels(ctx, host, profileID)
	if err := ctx.Err(); err != nil {
		return skipped, false, err
	}
	switch status.Code(err) {
	case codes.OK:
		if missing != nil {
			return checked, false, missing // saving needs to know the Start model
		}
		list, err = e.saveRead(ctx, host, profileID, profile.Model, list)
	case codes.Unimplemented:
		list, err = e.reported(ctx, host, profileID)
		if err == nil && cause.Hourly {
			return noModelRead, false, nil
		}
	case codes.NotFound:
		return checked, false, e.forget(ctx, host, profileID)
	}
	if err == nil {
		err = missing
	}
	if err != nil {
		return checked, false, err
	}
	target, higher := newer(list.models, list.describe(profile.Model))
	if !higher {
		return checked, false, nil
	}
	conflict, err = e.replace(ctx, host, profileID, profile.Model, target)
	return checked, conflict, err
}

// replace sends one change and records its success. A conflict means that the
// profile has another model than from. Kandev may save the model
// before its answer gets lost, so nothing cancels a change that is being sent.
func (e *Engine) replace(ctx context.Context, host pluginsdk.Host, profileID, from, to string) (conflict bool, err error) {
	writer, ok := pluginsdk.AgentProfileModels(host)
	if !ok {
		return false, status.Error(codes.Unimplemented, "agent profile model writes are not available")
	}
	if err := ctx.Err(); err != nil {
		return false, err // the last moment at which turning off stops the change
	}
	ctx = context.WithoutCancel(ctx)
	replaceCtx, cancel := context.WithTimeout(ctx, replaceTimeout)
	defer cancel()
	got, err := writer.Replace(replaceCtx, pluginsdk.ReplaceProfileModelInput{
		ProfileID: profileID, Field: pluginsdk.ProfileModelStart, Expected: from, Model: to,
	})
	switch status.Code(err) {
	case codes.OK:
	case codes.InvalidArgument, codes.NotFound, codes.FailedPrecondition, codes.PermissionDenied, codes.Unimplemented:
		return false, err // a clear refusal
	default:
		return false, &unconfirmedError{err}
	}
	switch got.Outcome {
	case pluginsdk.ProfileModelReplaced:
		stateCtx, cancel := context.WithTimeout(ctx, stateTimeout)
		defer cancel()
		if err := host.SetState(stateCtx, stateScope, "", changePrefix+profileID, map[string]any{
			"from": from, "to": to, "at": e.timestamp(),
		}); err != nil {
			return false, &unconfirmedError{err}
		}
	case pluginsdk.ProfileModelUnchanged, pluginsdk.ProfileModelConflict:
	default:
		return false, &unconfirmedError{fmt.Errorf("unknown replacement outcome %q", got.Outcome)}
	}
	return got.Outcome == pluginsdk.ProfileModelConflict, nil
}

// reportsNewer tells whether any report can have a higher version than current.
// Sessions can name the same model differently, so every name counts. The known
// name counts only if no report has the model.
func reportsNewer(reported []family.Model, current family.Model) bool {
	found := false
	for _, m := range reported {
		if m.ID != current.ID {
			continue
		}
		found = true
		if _, higher := newer(reported, m); higher {
			return true
		}
	}
	if found {
		return false
	}
	_, higher := newer(reported, current)
	return higher
}

// newer returns the newest version of current's family if it is higher.
func newer(models []family.Model, current family.Model) (string, bool) {
	parsed, ok := family.Parse(current)
	if !ok {
		return "", false
	}
	best, bestParsed, ok := family.Newest(models, parsed.Key)
	if !ok || !bestParsed.Newer(parsed) {
		return "", false
	}
	return best.ID, true
}

// forget removes what is stored about a deleted profile. The switch goes last,
// so that the next hourly check repeats an interrupted cleanup.
func (e *Engine) forget(ctx context.Context, host pluginsdk.Host, profileID string) error {
	for _, prefix := range []string{modelsPrefix, changePrefix, switchPrefix} {
		if err := host.DeleteState(ctx, stateScope, "", prefix+profileID); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) connected() (pluginsdk.Host, error) {
	if host := e.host(); host != nil {
		return host, nil
	}
	return nil, status.Error(codes.Unavailable, "Kandev is not connected yet")
}

func (e *Engine) timestamp() string { return e.now().UTC().Format(time.RFC3339) }
