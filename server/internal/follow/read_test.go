package follow

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kdlbs/kandev/pluginsdk"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"kandev-plugin-latest-models/server/internal/family"
)

var (
	flash    = family.Model{ID: "a/flash", Name: "Flash 4"}
	flash5   = family.Model{ID: "a/flash-5", Name: "Flash 5"}
	accountA = []family.Model{opus55, opus56}
	accountB = []family.Model{opus57}
)

func unavailable(context.Context) ([]family.Model, error) {
	return nil, status.Error(codes.Unavailable, "exec /home/person/agent")
}

func TestTurningOnMovesAProfileThatNeverRan(t *testing.T) {
	for _, tc := range []struct {
		name    string
		start   string
		known   []family.Model
		offered []family.Model
		want    family.Model
	}{
		{"the agent still offers the old version", opus55.ID, nil, []family.Model{opus55, opus57, sol61}, opus57},
		{"the agent dropped the old version", opus55.ID, nil, []family.Model{opus57}, opus57},
		{"version only in the display name", flash.ID, nil, []family.Model{flash, flash5}, flash5},
		{"another account's list lacks the model", flash.ID, []family.Model{sol6}, []family.Model{flash, flash5}, flash5},
		{"another account's list has no version", flash.ID, []family.Model{{ID: flash.ID, Name: "Flash"}}, []family.Model{flash, flash5}, flash5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, host := setup(t, tc.start)
			host.offer(tc.offered...)
			if tc.known != nil {
				reportModels(t, e, "p", tc.known...)
			}
			require.True(t, row(t, e, "p").CanFollow)
			turnOn(t, e, "p")
			got := row(t, e, "p")
			require.Equal(t, tc.want, got.Model)
			require.Equal(t, &tc.want, got.Latest)
			require.Equal(t, readTime, got.SeenAt)
			require.Equal(t, tc.start, got.Change.From)
			require.Nil(t, got.Failure)
			require.Equal(t, 1, host.readCount())
		})
	}
}

func TestAVersionInTheDisplayNameMakesANormalRow(t *testing.T) {
	e, host := setup(t, flash.ID)
	host.offer(flash)
	turnOn(t, e, "p")
	got := row(t, e, "p")
	require.Equal(t, "Flash", got.Family)
	require.Equal(t, &flash, got.Latest)
	require.Empty(t, host.writes)
}

func TestTurningOnRefusesWithoutAChange(t *testing.T) {
	for _, tc := range []struct {
		model     string
		confirmed bool
		want      error
	}{
		{"default", true, ErrMovingModel},
		{"opus", true, ErrMovingModel},
		{"opus[1m]", true, ErrMovingModel},
		{"", true, ErrMovingModel},
		{opus55.ID, false, ErrExactUnconfirmed},
	} {
		t.Run(tc.model, func(t *testing.T) {
			// The page still shows another Start model and no exact rule.
			e, host := setup(t, tc.model)
			host.offer(opus55, opus57, family.Model{ID: tc.model, Name: "Opus 5.5"})
			checked, err := e.SetSwitch(t.Context(), "p", true, tc.confirmed)
			require.ErrorIs(t, err, tc.want)
			require.Nil(t, checked)
			require.Empty(t, host.state)
			require.Zero(t, host.readCount())
			require.Equal(t, errors.Is(tc.want, ErrExactUnconfirmed), row(t, e, "p").CanFollow)
		})
	}
}

func TestAKandevWithoutTheReadUsesTheKnownList(t *testing.T) {
	t.Run("switch turned on", func(t *testing.T) {
		e, _ := setup(t, opus55.ID)
		reportModels(t, e, "p", opus55, opus57)
		turnOn(t, e, "p")
		require.Equal(t, opus57, row(t, e, "p").Model)
		require.Nil(t, row(t, e, "p").Failure)
	})
	t.Run("session report", func(t *testing.T) {
		e, _ := setup(t, opus55.ID)
		turnOn(t, e, "p")
		reportModels(t, e, "p", opus55, opus57)
		require.NoError(t, check(t, e, Cause{Reported: []family.Model{opus55, opus57}}))
		require.Equal(t, opus57, row(t, e, "p").Model)
		require.Nil(t, row(t, e, "p").Failure)
	})
	t.Run("a later report wins over the one that started the check", func(t *testing.T) {
		e, host := setup(t, opus55.ID)
		turnOn(t, e, "p")
		reportModels(t, e, "p", opus55, opus57)
		reportModels(t, e, "p", opus55)
		require.NoError(t, check(t, e, Cause{Reported: []family.Model{opus55, opus57}}))
		require.Equal(t, &opus55, row(t, e, "p").Latest)
		require.Empty(t, host.writes)
	})
	t.Run("list of an earlier read", func(t *testing.T) {
		e, host := setup(t, opus55.ID)
		host.offer(opus55)
		turnOn(t, e, "p")
		host.onRead = nil
		reportModels(t, e, "p", opus55, opus57)
		require.Equal(t, &opus55, row(t, e, "p").Latest)
		require.NoError(t, check(t, e, Cause{Reported: []family.Model{opus55, opus57}}))
		require.Empty(t, host.writes)
		reportModels(t, e, "p", opus55, opus57)
		require.NoError(t, check(t, e, Cause{Reported: []family.Model{opus55, opus57}}))
		require.Equal(t, opus57, row(t, e, "p").Model)
	})
	t.Run("list of an earlier read of another account", func(t *testing.T) {
		e, host := setup(t, "a/flash-4")
		host.offer(family.Model{ID: "a/flash", Name: "Flash 5"}, flash5)
		turnOn(t, e, "p")
		turnOff(t, e, "p")
		host.setModel("p", "a/flash-4")
		host.writes, host.onRead = nil, nil
		// The profile's new account uses the same ID for an older version.
		reportModels(t, e, "p", family.Model{ID: "a/flash", Name: "Flash 3"}, family.Model{ID: "a/flash-4"})
		turnOn(t, e, "p")
		require.Empty(t, host.writes)
		require.Nil(t, row(t, e, "p").Latest)
	})
}

func TestAFailedReadStopsTheCheck(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want Failure
	}{
		{status.Error(codes.FailedPrecondition, "This profile uses a custom provider."), Failure{"refused", "This profile uses a custom provider."}},
		{status.Error(codes.Unavailable, "probe path /secret"), Failure{"unavailable", ""}},
		{status.Error(codes.PermissionDenied, "x"), Failure{"denied", ""}},
		{errors.New("x"), Failure{"failed", ""}},
	} {
		e, host := setup(t, opus55.ID)
		reportModels(t, e, "p", opus55, opus57) // from an earlier account
		host.onRead = func(context.Context) ([]family.Model, error) { return nil, tc.err }
		turnOn(t, e, "p")
		got := row(t, e, "p")
		require.Equal(t, opus55, got.Model)
		require.Equal(t, &tc.want, got.Failure)
		require.True(t, got.On)
		require.Empty(t, host.writes)
	}
}

func TestADeletedProfileIsForgotten(t *testing.T) {
	e, host := setup(t, opus55.ID)
	host.offer(opus55, opus57)
	turnOn(t, e, "p")
	require.Len(t, host.state, 3)
	host.profiles = host.profiles[:1]
	host.onRead = func(context.Context) ([]family.Model, error) { return nil, status.Error(codes.NotFound, "gone") }

	failures := 0
	host.onState = func(_ context.Context, op, key string, apply func()) error {
		if op == "delete" && strings.HasPrefix(key, changePrefix) && failures == 0 {
			failures++
			return status.Error(codes.Unavailable, "database is locked")
		}
		apply()
		return nil
	}
	e.checkAll(t.Context())
	require.Contains(t, host.state, switchPrefix+"p", "the switch goes last, so an interrupted cleanup is repeated")
	e.checkAll(t.Context())
	require.Empty(t, host.state)
	reads := host.readCount()
	e.checkAll(t.Context())
	require.Equal(t, reads, host.readCount())
}

func TestAProfileMissingFromThePagesKeepsItsSwitch(t *testing.T) {
	for name, cause := range map[string]Cause{
		"after a read":     {},
		"session's report": {Reported: []family.Model{opus55, opus57}},
	} {
		t.Run(name, func(t *testing.T) {
			e, host := setup(t, opus55.ID)
			host.offer(opus55)
			turnOn(t, e, "p")
			host.offer(opus55, opus57)
			all := host.profiles
			host.profiles = all[:1]
			require.Error(t, check(t, e, cause))
			host.profiles = all
			got := row(t, e, "p")
			require.True(t, got.On)
			require.Equal(t, &Failure{Code: "failed"}, got.Failure)
			require.Empty(t, host.writes)
		})
	}
}

func TestOnlyAReportWithAHigherVersionStartsARead(t *testing.T) {
	e, host := setup(t, opus55.ID)
	host.offer(opus55)
	turnOn(t, e, "p")
	require.NoError(t, check(t, e, Cause{Reported: []family.Model{opus55, sol61}}))
	require.Equal(t, 1, host.readCount())

	require.NoError(t, check(t, e, Cause{Reported: []family.Model{opus55, opus57}}))
	require.Equal(t, 2, host.readCount())
	require.Empty(t, host.writes, "the profile's own list decides")

	host.onRead = unavailable
	require.Error(t, check(t, e, Cause{Reported: []family.Model{opus55, opus57}}))
	require.NoError(t, check(t, e, Cause{Reported: []family.Model{opus55}}))
	require.Equal(t, 3, host.readCount())
	require.Equal(t, &Failure{Code: "unavailable"}, row(t, e, "p").Failure, "nothing was checked since")
	host.offer(opus55)
	require.NoError(t, check(t, e, Cause{}))
	require.Nil(t, row(t, e, "p").Failure)
}

func TestAReportOfTheSameModelStartsNoRead(t *testing.T) {
	// The name is more exact than the ID, so the ID alone looks like an older version.
	current := family.Model{ID: "opencode/hy4-flash-free", Name: "Hy4.1 flash Free"}
	e, host := setup(t, current.ID)
	host.offer(current)
	turnOn(t, e, "p")
	before := host.readCount()
	require.NoError(t, check(t, e, Cause{Reported: []family.Model{current}}))
	require.Equal(t, before, host.readCount())

	// Without the Start model in the report, its ID has to do.
	next := family.Model{ID: "opencode/hy5-flash-free", Name: "Hy5 flash Free"}
	require.NoError(t, check(t, e, Cause{Reported: []family.Model{next}}))
	require.Equal(t, before+1, host.readCount())
}

func TestAWithdrawnModelKeepsItsVersion(t *testing.T) {
	// The ID alone says 4, the name says 4.1.
	december := family.Model{ID: "p/deepseek-v4-flash", Name: "DeepSeek V4.1 Flash 1214"}
	september := family.Model{ID: "p/deepseek-v4.1-flash", Name: "DeepSeek V4.1 Flash"}
	next := family.Model{ID: "p/deepseek-v4.2-flash", Name: "DeepSeek V4.2 Flash"}
	e, host := setup(t, december.ID)
	host.offer(december, september)
	turnOn(t, e, "p")

	host.offer(september)
	for range 2 {
		e.checkAll(t.Context())
	}
	all := host.profiles
	host.profiles = all[:1] // the pages miss the profile, but the read by ID works
	require.Error(t, check(t, e, Cause{}))
	host.profiles = all
	reads := host.readCount()
	require.NoError(t, check(t, e, Cause{Reported: []family.Model{september}}))
	require.Equal(t, reads, host.readCount(), "a report of the same version starts no read")

	restarted := New(e.host, e.now)
	restarted.checkAll(t.Context())
	require.Empty(t, host.writes)

	host.offer(september, next)
	restarted.checkAll(t.Context())
	require.Equal(t, next, row(t, restarted, "p").Model)

	// The kept name belongs to one ID only.
	host.setModel("p", "p/deepseek-v4-flash:free")
	host.offer(family.Model{ID: "p/deepseek-v4.1-flash:free"})
	restarted.checkAll(t.Context())
	require.Equal(t, "p/deepseek-v4.1-flash:free", row(t, restarted, "p").Model.ID)
}

func TestAWithdrawnModelThatTheUserSavesDuringACheckKeepsItsVersion(t *testing.T) {
	december := family.Model{ID: "p/deepseek-v4-flash", Name: "DeepSeek V4.1 Flash 1214"}
	september := family.Model{ID: "p/deepseek-v4.1-flash", Name: "DeepSeek V4.1 Flash"}
	for _, moment := range []string{"before the read", "before the change"} {
		t.Run(moment, func(t *testing.T) {
			e, host := setup(t, opus55.ID)
			host.offer(opus55, december, september)
			turnOn(t, e, "p")
			save := func() { host.setModel("p", december.ID) }
			host.offer(opus55, opus57, september)
			if moment == "before the read" {
				host.onRead = func(context.Context) ([]family.Model, error) {
					save()
					return []family.Model{opus55, opus57, september}, nil
				}
			} else {
				host.onReplace = func(context.Context) error {
					host.onReplace = nil
					save()
					return nil
				}
			}
			e.checkAll(t.Context())
			require.Empty(t, host.writes)
			require.Equal(t, december, row(t, e, "p").Model)
		})
	}
}

func TestAKandevWithoutTheReadKeepsAWithdrawnModelsVersion(t *testing.T) {
	december := family.Model{ID: "p/deepseek-v4-flash", Name: "DeepSeek V4.1 Flash 1214"}
	september := family.Model{ID: "p/deepseek-v4.1-flash", Name: "DeepSeek V4.1 Flash"}
	e, host := setup(t, december.ID)
	turnOn(t, e, "p")
	for _, models := range [][]family.Model{{december, september}, {september}, {september}} {
		reportModels(t, e, "p", models...)
		require.NoError(t, check(t, e, Cause{Reported: models}))
	}
	require.Empty(t, host.writes)
}

func TestAReportNamesAModelThatNoReadHad(t *testing.T) {
	reported := family.Model{ID: "p/deepseek-flash", Name: "DeepSeek V4.1 Flash"}
	renamed := family.Model{ID: reported.ID, Name: "DeepSeek V4.3 Flash"}
	between := family.Model{ID: "p/deepseek-v4.2-flash", Name: "DeepSeek V4.2 Flash"}
	next := family.Model{ID: "p/deepseek-v4.4-flash", Name: "DeepSeek V4.4 Flash"}
	e, host := setup(t, opus55.ID)
	host.offer(opus55)
	turnOn(t, e, "p")
	_, err := e.SetSwitch(t.Context(), "p", false, true)
	require.NoError(t, err)

	host.setModel("p", reported.ID)
	reportModels(t, e, "p", opus57, reported)
	reportModels(t, e, "p", opus57, renamed)
	known, err := loadKnown(t.Context(), host, "p")
	require.NoError(t, err)
	require.True(t, known.read)
	require.Equal(t, []family.Model{opus55}, known.models, "a report adds no model to choose from")
	require.Equal(t, []family.Model{opus57, reported, renamed}, known.names)

	host.offer(between)
	turnOn(t, e, "p")
	require.Empty(t, host.writes, "a new version is higher than every known name")
	host.offer(between, next)
	New(e.host, e.now).checkAll(t.Context())
	require.Equal(t, next, row(t, e, "p").Model)
	require.Len(t, host.writes, 1)
}

// OpenCode's own list, which Kandev falls back to, has the ID as the name.
func TestAListWithoutNamesKeepsTheKnownNames(t *testing.T) {
	december := family.Model{ID: "p/deepseek-v4-flash", Name: "DeepSeek V4.1 Flash 1214"}
	september := family.Model{ID: "p/deepseek-v4.1-flash", Name: "DeepSeek V4.1 Flash"}
	next := family.Model{ID: "p/deepseek-v4.2-flash", Name: "p/deepseek-v4.2-flash"}
	idOnly := func(m family.Model) family.Model { return family.Model{ID: m.ID, Name: m.ID} }
	for name, learn := range map[string]func(*testing.T, *Engine, *fakeHost){
		"from a read": func(t *testing.T, e *Engine, host *fakeHost) {
			host.offer(december, september)
			turnOn(t, e, "p")
		},
		"from a report before the first read": func(t *testing.T, e *Engine, _ *fakeHost) {
			reportModels(t, e, "p", december, september)
		},
		"from a report after a read without names": func(t *testing.T, e *Engine, host *fakeHost) {
			host.setModel("p", opus55.ID)
			host.offer(idOnly(december), idOnly(september))
			turnOn(t, e, "p")
			host.setModel("p", december.ID)
			reportModels(t, e, "p", december, september)
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, host := setup(t, december.ID)
			learn(t, e, host)
			host.offer(idOnly(december), idOnly(september))
			turnOn(t, e, "p")
			for range 2 {
				New(e.host, e.now).checkAll(t.Context())
			}
			require.Empty(t, host.writes)
			require.Equal(t, december, row(t, e, "p").Model)

			reads := host.readCount()
			require.NoError(t, check(t, e, Cause{Reported: []family.Model{idOnly(december), idOnly(september)}}))
			require.Equal(t, reads, host.readCount(), "a report without names shows no higher version")

			host.offer(idOnly(december), next)
			e.checkAll(t.Context())
			require.Equal(t, next.ID, row(t, e, "p").Model.ID)
		})
	}
}

func TestAKnownNameNeverArguesForAChange(t *testing.T) {
	flash := func(name string) family.Model { return family.Model{ID: "a/flash", Name: name} }
	flash4 := family.Model{ID: "a/flash-4", Name: "Flash 4"}
	idOnly := func(m family.Model) family.Model { return family.Model{ID: m.ID, Name: m.ID} }
	for name, tc := range map[string]struct {
		start        string
		before, then []family.Model
	}{
		"as the new version":         {flash4.ID, []family.Model{flash("Flash 5")}, []family.Model{idOnly(flash("")), idOnly(flash4)}},
		"as an old Start model":      {"a/flash", []family.Model{flash("Flash 3")}, []family.Model{idOnly(flash("")), idOnly(flash4)}},
		"as a withdrawn new version": {flash4.ID, []family.Model{flash("Flash 5")}, []family.Model{idOnly(flash4)}},
		"against a known tier": {
			"a/kimi-k3", []family.Model{{ID: "a/kimi-k3.1", Name: "Kimi K3.1 Pro"}},
			[]family.Model{{ID: "a/kimi-k3", Name: "a/kimi-k3"}, {ID: "a/kimi-k3.1", Name: "a/kimi-k3.1"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, host := setup(t, opus55.ID)
			host.offer(append(tc.before, opus55)...)
			turnOn(t, e, "p")
			turnOff(t, e, "p")
			host.setModel("p", tc.start) // perhaps with another account
			host.offer(tc.then...)
			turnOn(t, e, "p")
			New(e.host, e.now).checkAll(t.Context())
			require.Empty(t, host.writes)
		})
	}
}

func TestANameReportedDuringACheckPreventsTheChange(t *testing.T) {
	idOnly := func(m family.Model) family.Model { return family.Model{ID: m.ID, Name: m.ID} }
	for name, tc := range map[string]struct{ start, higher, next family.Model }{
		"older release": {
			family.Model{ID: "aimlapi/deepseek/deepseek-v4-flash", Name: "DeepSeek V4.1 Flash 1214"},
			family.Model{ID: "aimlapi/deepseek/deepseek-v4.1-flash", Name: "DeepSeek V4.1 Flash"},
			family.Model{ID: "aimlapi/deepseek/deepseek-v4.2-flash", Name: "DeepSeek V4.2 Flash"},
		},
		"other tier": {
			family.Model{ID: "amazon-bedrock/us.moonshotai.kimi-k3", Name: "Kimi K3 (US)"},
			family.Model{ID: "amazon-bedrock/us.moonshotai.kimi-k3.1", Name: "Kimi K3.1 Pro Highspeed (US)"},
			family.Model{ID: "amazon-bedrock/us.moonshotai.kimi-k3.2", Name: "Kimi K3.2 (US)"},
		},
	} {
		for _, read := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/read=%t", name, read), func(t *testing.T) {
				e, host := setup(t, tc.start.ID)
				reportModels(t, e, "p", idOnly(tc.start), idOnly(tc.higher))
				if read {
					host.offer(idOnly(tc.start), idOnly(tc.higher))
				}
				host.onWriter = func() {
					host.onWriter = nil
					reportModels(t, e, "p", tc.start, tc.higher)
				}
				turnOn(t, e, "p")
				require.Nil(t, host.onWriter, "the report arrives after the decision")
				require.Empty(t, host.writes)
				require.Nil(t, row(t, e, "p").Failure)

				reportModels(t, e, "p", tc.start, tc.higher, tc.next)
				if read {
					host.offer(tc.start, tc.higher, tc.next)
				}
				require.NoError(t, check(t, e, Cause{}))
				require.Len(t, host.writes, 1)
				require.Equal(t, tc.next.ID, host.writes[0].Model)
			})
		}
	}
}

func TestAWithdrawnModelIsReadByEveryNameItHad(t *testing.T) {
	named := func(id string, names ...string) (out []family.Model) {
		for _, name := range names {
			out = append(out, family.Model{ID: id, Name: name})
		}
		return out
	}
	kimi := "b/us.moonshotai.kimi-k3"
	kimiPro := family.Model{ID: "b/us.moonshotai.kimi-k3.1", Name: "Kimi K3.1 Pro Highspeed (US)"}
	flash4 := family.Model{ID: "a/flash-4", Name: "Flash 4"}
	flash4ID := family.Model{ID: flash4.ID, Name: flash4.ID}
	for name, tc := range map[string]struct {
		reads   []family.Model // one read for each name of the Start model
		session []family.Model // an old session's report after the reads
		left    family.Model
		moves   bool
	}{
		"another tier from an old session":  {named(kimi, "Kimi K3 (US)"), named(kimi, "Kimi K3 Pro Highspeed (US)"), kimiPro, false},
		"the tier of the new version":       {named(kimi, "Kimi K3 Pro Highspeed (US)"), nil, kimiPro, true},
		"an older name of another account":  {named("a/flash", "Flash 5", "Flash 3", "a/flash"), nil, flash4, false},
		"a new version without a name":      {named("a/flash", "Flash 3", "a/flash"), nil, flash4ID, false},
		"a new version with a name":         {named("a/flash", "Flash 3", "a/flash"), nil, flash4, true},
		"a name that was the latest before": {named(opus55.ID, "Opus 5.5 (latest)", opus55.Name), nil, opus57, true},
		"only a moving name":                {named(opus55.ID, "Opus 5.5 (latest)"), nil, opus57, false},
	} {
		t.Run(name, func(t *testing.T) {
			start := tc.reads[0].ID
			e, host := setup(t, start)
			turnOn(t, e, "p")
			for _, m := range tc.reads {
				host.offer(m)
				e.checkAll(t.Context())
			}
			if tc.session != nil {
				reportModels(t, e, "p", tc.session...)
			}
			require.Empty(t, host.writes)
			host.offer(tc.left)
			New(e.host, e.now).checkAll(t.Context())
			want := start
			if tc.moves {
				want = tc.left.ID
			}
			require.Equal(t, want, row(t, e, "p").Model.ID)
		})
	}
}

func TestTheNameInTheCurrentListWins(t *testing.T) {
	flash := func(name string) family.Model { return family.Model{ID: "a/flash", Name: name} }
	flash4 := family.Model{ID: "a/flash-4", Name: "Flash 4"}
	e, host := setup(t, flash4.ID)
	host.offer(flash4, flash("Flash 3"))
	turnOn(t, e, "p")
	require.Empty(t, host.writes)
	// The provider uses the ID for a newer version.
	host.offer(flash4, flash("Flash 5"))
	e.checkAll(t.Context())
	require.Equal(t, flash("Flash 5"), row(t, e, "p").Model)
}

func TestAWithdrawnModelKeepsItsTier(t *testing.T) {
	highspeed := family.Model{ID: "p/kimi-k3.1", Name: "Kimi K3.1 Pro Highspeed (US)"}
	plain := family.Model{ID: "p/kimi-k3.2", Name: "Kimi K3.2 (US)"}
	e, host := setup(t, highspeed.ID)
	host.offer(highspeed)
	turnOn(t, e, "p")
	host.offer(plain)
	e.checkAll(t.Context())
	require.Empty(t, host.writes)
}

func TestWaitingReportsShareOneCheck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, host := liveSetup(t)
		host.offer(opus55)
		turnOn(t, e, "p")
		release := make(chan struct{})
		host.onRead = func(context.Context) ([]family.Model, error) { <-release; return []family.Model{opus55}, nil }
		_, err := e.SetSwitch(t.Context(), "other", true, true)
		require.NoError(t, err)
		synctest.Wait()
		require.Equal(t, 2, host.readCount())
		for range 5 {
			e.CheckReport(&Report{ProfileID: "p", Models: []family.Model{opus55, opus57}})
		}
		// An older session does not hide the version that the others reported.
		e.CheckReport(&Report{ProfileID: "p", Models: []family.Model{opus55}})
		close(release)
		synctest.Wait()
		require.Equal(t, 3, host.readCount())

		host.offer(opus55, opus57)
		e.CheckReport(&Report{ProfileID: "p", Models: []family.Model{opus55, opus57}})
		synctest.Wait()
		require.Equal(t, opus57, row(t, e, "p").Model)
		require.False(t, row(t, e, "p").Checking)
	})
}

func TestAWaitingCheckKeepsEveryReportedName(t *testing.T) {
	// Sessions of different age name the same ID differently.
	reports := [][]family.Model{{{ID: flash.ID, Name: "Flash"}}, {{ID: flash.ID, Name: "Flash 5"}}, {flash, flash5}}
	for _, order := range [][]int{{0, 1, 2}, {1, 0, 2}, {2, 1, 0}} {
		synctest.Test(t, func(t *testing.T) {
			e, host := liveSetup(t)
			host.setModel("p", flash.ID)
			turnOn(t, e, "p")
			reportModels(t, e, "other", opus55, opus57)
			release := make(chan struct{})
			host.onReplace = func(context.Context) error { <-release; return nil }
			_, err := e.SetSwitch(t.Context(), "other", true, true)
			require.NoError(t, err)
			synctest.Wait()
			for _, i := range order {
				e.CheckReport(&Report{ProfileID: "p", Models: reports[i]})
			}
			reportModels(t, e, "p", reports[2]...)
			close(release)
			synctest.Wait()
			require.Equal(t, flash5.ID, row(t, e, "p").Model.ID)
		})
	}
}

func TestAnOffProfileIsNotRead(t *testing.T) {
	e, host := setup(t, opus55.ID)
	host.offer(opus55, opus57)
	require.NoError(t, check(t, e, Cause{Reported: []family.Model{opus55, opus57}}))
	e.checkAll(t.Context())
	require.Zero(t, host.readCount())
}

func TestAReportNeverReplacesTheProfilesOwnList(t *testing.T) {
	for _, during := range []bool{true, false} {
		e, host := setup(t, opus55.ID)
		reportModels(t, e, "p", accountA...)
		host.onRead = func(context.Context) ([]family.Model, error) {
			if during {
				reportModels(t, e, "p", accountA...)
			}
			return accountB, nil
		}
		turnOn(t, e, "p")
		reportModels(t, e, "p", accountA...)
		got := row(t, e, "p")
		require.Equal(t, opus57, got.Model)
		require.Equal(t, &opus57, got.Latest)
		require.Equal(t, readTime, got.SeenAt)
	}
}

func TestTheLatestReadWinsWithoutComparingTimes(t *testing.T) {
	e, host := setup(t, opus55.ID)
	host.offer(accountA...)
	turnOn(t, e, "p")
	host.offer(accountB...)
	turnOff(t, e, "p")
	turnOn(t, e, "p")
	host.setModel("p", opus55.ID)
	host.offer(accountA...) // Kandev reuses its first list, with its first time
	turnOff(t, e, "p")
	turnOn(t, e, "p")
	require.Equal(t, opus56, row(t, e, "p").Model)
	require.Equal(t, &opus56, row(t, e, "p").Latest)
}

func liveSetup(t *testing.T) (*Engine, *fakeHost) {
	_, host := setup(t, opus55.ID)
	return New(func() pluginsdk.Host { return host }, time.Now), host
}

func TestEachCheckGetsItsFullTimeLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, host := liveSetup(t)
		host.profiles = append(host.profiles, pluginsdk.AgentProfile{ID: "third", Model: opus55.ID})
		host.onRead = func(ctx context.Context) ([]family.Model, error) {
			select {
			case <-time.After(checkTimeout - time.Second):
				return []family.Model{opus57}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		var checks []<-chan struct{}
		for _, id := range []string{"p", "other", "third"} {
			checked, err := e.SetSwitch(t.Context(), id, true, true)
			require.NoError(t, err)
			checks = append(checks, checked)
		}
		for _, checked := range checks {
			<-checked
		}
		for _, id := range []string{"p", "other", "third"} {
			require.Equal(t, opus57, row(t, e, id).Model)
		}
	})
}

func TestTheHourlyCheckMovesAProfileWithoutASession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, host := liveSetup(t)
		host.offer(opus55)
		turnOn(t, e, "p")
		go e.Watch(t.Context())
		time.Sleep(time.Minute + time.Second)
		require.Equal(t, 2, host.readCount())
		host.offer(opus55, opus57)
		time.Sleep(time.Hour - time.Minute)
		require.Equal(t, opus55.ID, row(t, e, "p").Model.ID)
		time.Sleep(time.Minute)
		require.Equal(t, opus57, row(t, e, "p").Model)
		require.Equal(t, 3, host.readCount())
	})
}

func TestTheHourlyCheckEndsWithoutTheRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, host := liveSetup(t)
		turnOn(t, e, "p")
		reportModels(t, e, "p", opus55, opus57)
		restarted := New(func() pluginsdk.Host { return host }, time.Now)
		restarted.Watch(t.Context()) // returns by itself
		require.Empty(t, host.writes)
		require.Nil(t, row(t, restarted, "p").Failure)
		require.Equal(t, &opus57, row(t, restarted, "p").Latest)
	})
}

func TestARowStillChecksWhenItsCheckEndsWhileTheRowsAreRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, host := liveSetup(t)
		release := make(chan struct{})
		host.onRead = func(context.Context) ([]family.Model, error) {
			<-release
			return []family.Model{opus57}, nil
		}
		checked, err := e.SetSwitch(t.Context(), "p", true, true)
		require.NoError(t, err)
		synctest.Wait()
		host.onProfiles = func() {
			host.onProfiles = nil
			close(release)
			<-checked
		}
		require.True(t, row(t, e, "p").Checking)
		require.False(t, row(t, e, "p").Checking)
	})
}

func TestARowStillChecksWhenAWholeCheckRunsWhileTheRowsAreRead(t *testing.T) {
	e, host := setup(t, opus55.ID)
	host.offer(opus55)
	turnOn(t, e, "p")
	require.False(t, row(t, e, "p").Checking)
	host.offer(opus55, opus57)
	host.onState = func(_ context.Context, op, _ string, apply func()) error {
		if op == "list" {
			host.onState = nil
			<-e.StartCheck("p", Cause{})
		}
		apply()
		return nil
	}
	got := row(t, e, "p")
	require.Equal(t, opus55.ID, got.Model.ID, "the profile was read before the check")
	require.True(t, got.Checking, "so the card asks again")
	got = row(t, e, "p")
	require.Equal(t, opus57, got.Model)
	require.False(t, got.Checking)
}
