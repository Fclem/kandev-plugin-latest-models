package follow

import (
	"context"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"kandev-plugin-latest-models/server/internal/family"
)

var errState = status.Error(codes.Unavailable, "database is locked")

// onSwitch applies hook to one operation on the switch of profile p.
func onSwitch(host *fakeHost, op string, hook func(ctx context.Context, apply func()) error) {
	host.onState = func(ctx context.Context, gotOp, key string, apply func()) error {
		if gotOp == op && key == switchPrefix+"p" {
			return hook(ctx, apply)
		}
		apply()
		return nil
	}
}

// set changes the switch in the background and returns once the change waits.
func set(ctx context.Context, e *Engine, on bool) <-chan error {
	answer := make(chan error, 1)
	go func() {
		_, err := e.SetSwitch(ctx, "p", on, true)
		answer <- err
	}()
	synctest.Wait()
	return answer
}

func TestTurningOffBeforeAChangeIsSent(t *testing.T) {
	for _, waitsFor := range []string{"switch", "profile before the read", "read", "profile after the read", "writer"} {
		for name, answer := range map[string]error{"deleted": nil, "deleted with an error": errState} {
			t.Run(waitsFor+"/"+name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					e, host := liveSetup(t)
					host.offer(opus55)
					turnOn(t, e, "p")
					reads := host.readCount()
					host.offer(opus55, opus57)
					release := make(chan struct{})
					cause := Cause{Reported: []family.Model{opus55, opus57}}
					// Each call answers normally, although its check was cancelled.
					block := func() {
						host.onProfiles, host.onRead = nil, func(context.Context) ([]family.Model, error) {
							return []family.Model{opus55, opus57}, nil
						}
						<-release
					}
					deleteSwitch := func(_ context.Context, apply func()) error { apply(); return answer }
					onSwitch(host, "delete", deleteSwitch)
					switch waitsFor {
					case "switch":
						host.onState = func(ctx context.Context, op, key string, apply func()) error {
							apply()
							if key != switchPrefix+"p" {
								return nil
							}
							if op == "delete" {
								return answer
							}
							<-release
							return nil
						}
					case "profile before the read":
						host.onProfiles = block
					case "read":
						host.onRead = func(context.Context) ([]family.Model, error) {
							reads++
							block()
							return []family.Model{opus55, opus57}, nil
						}
					case "profile after the read":
						cause = Cause{}
						reads++
						host.onProfiles = block
					case "writer":
						cause = Cause{}
						reads++
						host.onWriter = block
					}
					checked := e.StartCheck("p", cause)
					synctest.Wait()
					_, err := e.SetSwitch(t.Context(), "p", false, false)
					require.Equal(t, answer, err)
					close(release)
					<-checked
					require.Equal(t, reads, host.readCount())
					require.Empty(t, host.writes)
					got := row(t, e, "p")
					require.False(t, got.On)
					require.Nil(t, got.Failure)
				})
			})
		}
	}
}

func TestTurningOffKeepsTheRecordOfASentChange(t *testing.T) {
	for name, stays := range map[string]bool{"deleted": false, "switch stays": true} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e, host := liveSetup(t)
				host.offer(opus55, opus57)
				release := make(chan struct{})
				host.afterReplace = func(ctx context.Context) error {
					select {
					case <-release:
						return nil
					case <-ctx.Done():
						return ctx.Err()
					}
				}
				checked, err := e.SetSwitch(t.Context(), "p", true, true)
				require.NoError(t, err)
				synctest.Wait()
				onSwitch(host, "delete", func(_ context.Context, apply func()) error {
					if stays {
						return errState
					}
					apply()
					return nil
				})
				_, err = e.SetSwitch(t.Context(), "p", false, false)
				require.Equal(t, stays, err != nil)
				close(release)
				<-checked
				got := row(t, e, "p")
				require.Equal(t, stays, got.On)
				require.Equal(t, opus57, got.Model)
				require.Equal(t, &Change{From: opus55.ID, To: opus57.ID, At: time.Now().UTC().Format(time.RFC3339)}, got.Change)
				require.Nil(t, got.Failure)
				require.Len(t, host.writes, 1)
			})
		})
	}
}

func TestAnUnconfirmedChangeIsNotCalledUnchanged(t *testing.T) {
	for _, off := range []bool{false, true} {
		for _, tc := range []struct {
			name     string
			after    func(ctx context.Context) error
			record   func(apply func()) error
			recorded bool
		}{
			{name: "answer after the time limit", after: func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }},
			{name: "answer lost", after: func(context.Context) error { return errState }},
			{name: "not recorded", record: func(func()) error { return errState }},
			{name: "recorded with an error", record: func(apply func()) error { apply(); return errState }, recorded: true},
		} {
			t.Run(fmt.Sprintf("%s/off %t", tc.name, off), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					e, host := liveSetup(t)
					host.offer(opus55, opus57)
					release := make(chan struct{})
					host.afterReplace = func(ctx context.Context) error {
						<-release
						if tc.after != nil {
							return tc.after(ctx)
						}
						return nil
					}
					host.onState = func(_ context.Context, op, key string, apply func()) error {
						if op == "set" && key == changePrefix+"p" && tc.record != nil {
							return tc.record(apply)
						}
						apply()
						return nil
					}
					checked, err := e.SetSwitch(t.Context(), "p", true, true)
					require.NoError(t, err)
					synctest.Wait()
					if off {
						turnOff(t, e, "p")
					}
					close(release)
					<-checked
					// Later causes of a check start nothing while the switch is off.
					if off {
						require.NoError(t, check(t, e, Cause{Reported: []family.Model{opus55, opus57}}))
					}
					got := row(t, e, "p")
					require.Equal(t, opus57, got.Model)
					require.Equal(t, &Failure{Code: "unconfirmed"}, got.Failure)
					require.Equal(t, tc.recorded, got.Change != nil)
					require.Len(t, host.writes, 1)
				})
			})
		}
	}
}

func TestACheckDoesNotStartWhileItsSwitchIsTurnedOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, host := liveSetup(t)
		host.offer(opus55)
		turnOn(t, e, "p")
		release := make(chan struct{})
		onSwitch(host, "delete", func(_ context.Context, apply func()) error { <-release; apply(); return nil })
		answer := set(t.Context(), e, false)
		host.offer(opus55, opus57)
		require.NoError(t, check(t, e, Cause{}))
		require.Equal(t, 1, host.readCount())
		close(release)
		require.NoError(t, <-answer)
	})
}

func TestASwitchChangeOutlivesItsRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, host := liveSetup(t)
		host.offer(opus55, opus57)
		honorContext := func(ctx context.Context, apply func()) error {
			time.Sleep(time.Second)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			apply()
			return nil
		}
		for _, on := range []bool{true, false} {
			ctx, cancel := context.WithCancel(t.Context())
			onSwitch(host, map[bool]string{true: "set", false: "delete"}[on], honorContext)
			answer := set(ctx, e, on)
			cancel() // the browser disconnects
			synctest.Wait()
			require.True(t, row(t, e, "p").Checking, "a change counts as a running check until it is done")
			require.NoError(t, <-answer)
			synctest.Wait()
			got := row(t, e, "p")
			require.Equal(t, on, got.On)
			require.False(t, got.Checking)
			require.Equal(t, opus57, got.Model, "turning on moved the profile")
		}
	})
}

func TestTurningOnWithAnErrorChecksWhatWasSaved(t *testing.T) {
	for _, saved := range []bool{true, false} {
		e, host := setup(t, opus55.ID)
		host.offer(opus55, opus57)
		onSwitch(host, "set", func(_ context.Context, apply func()) error {
			if saved {
				apply()
			}
			return errState
		})
		checked, err := e.SetSwitch(t.Context(), "p", true, true)
		require.Equal(t, errState, err)
		<-checked
		got := row(t, e, "p")
		require.Equal(t, saved, got.On)
		if saved {
			require.Equal(t, opus57, got.Model)
		} else {
			require.Zero(t, host.readCount())
		}
	}
}

func TestACheckWorksAfterTurningOffFailed(t *testing.T) {
	e, host := setup(t, opus55.ID)
	host.offer(opus55)
	turnOn(t, e, "p")
	onSwitch(host, "delete", func(context.Context, func()) error { return errState })
	_, err := e.SetSwitch(t.Context(), "p", false, false)
	require.Equal(t, errState, err)
	require.True(t, row(t, e, "p").On)
	host.offer(opus55, opus57)
	require.NoError(t, check(t, e, Cause{}))
	require.Equal(t, opus57, row(t, e, "p").Model)
}

func TestSwitchChangesOfOneProfileKeepTheirOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, host := liveSetup(t)
		host.offer(opus55)
		turnOn(t, e, "p")
		host.offer(opus55, opus57)
		release := make(chan struct{})
		onSwitch(host, "delete", func(_ context.Context, apply func()) error { apply(); <-release; return nil })
		off := set(t.Context(), e, false)
		on := set(t.Context(), e, true)
		checked, err := e.SetSwitch(t.Context(), "other", true, true)
		require.NoError(t, err, "another profile does not wait")
		<-checked
		close(release)
		require.NoError(t, <-off)
		require.NoError(t, <-on)
		synctest.Wait()
		got := row(t, e, "p")
		require.True(t, got.On)
		require.Equal(t, opus57, got.Model)
	})
}
