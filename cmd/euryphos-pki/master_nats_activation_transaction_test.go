//go:build linux

package main

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

type fakeMasterNATSActivationSystemdState struct {
	unit   string
	active string
	err    error
}

type fakeMasterNATSActivationTransaction struct {
	env                    []byte
	journalExists          bool
	events                 []string
	writeEnvironmentErrors []error
	ignoreEnvironmentWrite map[int]bool
	readEnvironmentResults [][]byte
	readEnvironmentErrors  []error
	restartErrors          []error
	healthErrors           map[string][]error
	systemdStates          []fakeMasterNATSActivationSystemdState
	removeJournalErrors    []error
	probeErr               error
	unitState              string
	activeState            string
}

func newFakeMasterNATSActivationTransaction(previousEnv []byte) *fakeMasterNATSActivationTransaction {
	return &fakeMasterNATSActivationTransaction{
		env:                    append([]byte(nil), previousEnv...),
		ignoreEnvironmentWrite: make(map[int]bool),
		healthErrors:           make(map[string][]error),
		unitState:              "enabled",
		activeState:            "active",
	}
}

func popActivationError(items *[]error) error {
	if len(*items) == 0 {
		return nil
	}
	err := (*items)[0]
	*items = (*items)[1:]
	return err
}

func (f *fakeMasterNATSActivationTransaction) ops() masterNATSActivationTransactionOps {
	return masterNATSActivationTransactionOps{
		writeJournal: func(journal masterNATSActivationJournal) error {
			f.events = append(f.events, "journal")
			f.journalExists = true
			return nil
		},
		writeEnvironment: func(data []byte) error {
			f.events = append(f.events, "write-environment")
			call := 0
			for _, event := range f.events {
				if event == "write-environment" {
					call++
				}
			}
			if err := popActivationError(&f.writeEnvironmentErrors); err != nil {
				return err
			}
			if !f.ignoreEnvironmentWrite[call] {
				f.env = append([]byte(nil), data...)
			}
			return nil
		},
		readEnvironment: func() ([]byte, error) {
			f.events = append(f.events, "read-environment")
			if err := popActivationError(&f.readEnvironmentErrors); err != nil {
				return nil, err
			}
			if len(f.readEnvironmentResults) != 0 {
				result := f.readEnvironmentResults[0]
				f.readEnvironmentResults = f.readEnvironmentResults[1:]
				return append([]byte(nil), result...), nil
			}
			return append([]byte(nil), f.env...), nil
		},
		restartService: func() error {
			f.events = append(f.events, "restart")
			return popActivationError(&f.restartErrors)
		},
		waitForHealth: func(messaging string, _ time.Duration) error {
			f.events = append(f.events, "health:"+messaging)
			pending := f.healthErrors[messaging]
			err := popActivationError(&pending)
			f.healthErrors[messaging] = pending
			return err
		},
		systemdState: func() (string, string, error) {
			f.events = append(f.events, "systemd-state")
			if len(f.systemdStates) != 0 {
				state := f.systemdStates[0]
				f.systemdStates = f.systemdStates[1:]
				return state.unit, state.active, state.err
			}
			return f.unitState, f.activeState, nil
		},
		removeJournal: func() error {
			f.events = append(f.events, "remove-journal")
			if err := popActivationError(&f.removeJournalErrors); err != nil {
				return err
			}
			f.journalExists = false
			return nil
		},
	}
}

func TestMasterNATSActivationTransactionSuccessOrdering(t *testing.T) {
	previous := []byte("EURYPHOS_DB_PATH=/var/lib/euryphos/euryphos.db\nEURYPHOS_NATS_ENABLED=false\n# keep\n")
	enabled, err := setMasterNATSSetting(previous, "true")
	if err != nil {
		t.Fatal(err)
	}
	fake := newFakeMasterNATSActivationTransaction(previous)
	probed := false
	err = runMasterNATSActivationTransaction(
		fake.ops(),
		masterNATSActivationJournal{
			Version: 1, DeploymentID: "deployment-01", NodeID: "master-01",
			ServerFingerprint: strings.Repeat("a", 64), ClientFingerprint: strings.Repeat("b", 64),
			PreviousEnvironment: previous, PreviousUnitFileState: "enabled",
			PreviousActiveState: "active", CreatedAt: time.Now().UTC(),
		},
		previous, enabled, "enabled", "active",
		func() error {
			fake.events = append(fake.events, "probe")
			probed = true
			return nil
		},
	)
	if err != nil {
		t.Fatalf("successful activation transaction: %v", err)
	}
	if !probed || !bytes.Equal(fake.env, enabled) || fake.journalExists {
		t.Fatalf("successful activation final state: probed=%t env=%q journal=%t", probed, fake.env, fake.journalExists)
	}
	want := []string{
		"journal", "write-environment", "read-environment", "restart",
		"health:nats-mtls", "probe", "systemd-state", "remove-journal",
	}
	if !reflect.DeepEqual(fake.events, want) {
		t.Fatalf("activation side-effect order=%v, want %v", fake.events, want)
	}
}

func TestMasterNATSActivationTransactionRollsBackRestartHealthAndProbeFailures(t *testing.T) {
	previous := []byte("EURYPHOS_NATS_ENABLED=false\n# original state\n")
	enabled, err := setMasterNATSSetting(previous, "true")
	if err != nil {
		t.Fatal(err)
	}
	activationFailure := errors.New("injected activation failure")
	cases := []struct {
		name          string
		restartErrors []error
		healthErrors  map[string][]error
		probeErr      error
		wantProbe     bool
	}{
		{
			name:          "restart failure",
			restartErrors: []error{activationFailure, nil},
			healthErrors:  map[string][]error{"disabled": {nil}},
			wantProbe:     false,
		},
		{
			name:          "Master health failure",
			healthErrors:  map[string][]error{"nats-mtls": {activationFailure}, "disabled": {nil}},
			restartErrors: []error{nil, nil},
			wantProbe:     false,
		},
		{
			name:          "fresh authorized probe failure",
			healthErrors:  map[string][]error{"nats-mtls": {nil}, "disabled": {nil}},
			restartErrors: []error{nil, nil},
			probeErr:      activationFailure,
			wantProbe:     true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeMasterNATSActivationTransaction(previous)
			fake.restartErrors = append([]error(nil), tc.restartErrors...)
			for key, values := range tc.healthErrors {
				fake.healthErrors[key] = append([]error(nil), values...)
			}
			fake.probeErr = tc.probeErr
			probed := false
			err := runMasterNATSActivationTransaction(
				fake.ops(),
				masterNATSActivationJournal{
					Version: 1, DeploymentID: "deployment-01", NodeID: "master-01",
					ServerFingerprint: strings.Repeat("a", 64), ClientFingerprint: strings.Repeat("b", 64),
					PreviousEnvironment: previous, PreviousUnitFileState: "enabled",
					PreviousActiveState: "active", CreatedAt: time.Now().UTC(),
				},
				previous, enabled, "enabled", "active",
				func() error {
					probed = true
					fake.events = append(fake.events, "probe")
					return tc.probeErr
				},
			)
			if err == nil || !strings.Contains(err.Error(), activationFailure.Error()) {
				t.Fatalf("activation failure was not reported: %v", err)
			}
			if probed != tc.wantProbe {
				t.Fatalf("probe invoked=%t, want %t", probed, tc.wantProbe)
			}
			if !bytes.Equal(fake.env, previous) || fake.journalExists {
				t.Fatalf("successful rollback failed to restore exact environment/remove journal: env=%q journal=%t",
					fake.env, fake.journalExists)
			}
			if got := fake.events[len(fake.events)-3:]; !reflect.DeepEqual(got, []string{"health:disabled", "systemd-state", "remove-journal"}) {
				t.Fatalf("rollback tail=%v; expected disabled health, prior service-state verification and journal removal", got)
			}
		})
	}
}

func TestMasterNATSActivationTransactionRollsBackEnvironmentMismatch(t *testing.T) {
	previous := []byte("EURYPHOS_NATS_ENABLED=false\n")
	enabled, err := setMasterNATSSetting(previous, "true")
	if err != nil {
		t.Fatal(err)
	}
	fake := newFakeMasterNATSActivationTransaction(previous)
	fake.readEnvironmentResults = [][]byte{[]byte("EURYPHOS_NATS_ENABLED=false\n")}
	err = runMasterNATSActivationTransaction(
		fake.ops(),
		masterNATSActivationJournal{Version: 1, PreviousEnvironment: previous},
		previous, enabled, "enabled", "active", func() error { return nil },
	)
	if err == nil || !strings.Contains(err.Error(), "verify enabled Euryphos environment") {
		t.Fatalf("environment mismatch did not abort activation: %v", err)
	}
	if !bytes.Equal(fake.env, previous) || fake.journalExists {
		t.Fatalf("environment mismatch rollback did not restore exact prior state: env=%q journal=%t", fake.env, fake.journalExists)
	}
	for _, event := range fake.events {
		if event == "probe" {
			t.Fatal("fresh NATS probe ran after environment verification failed")
		}
	}
}

func TestMasterNATSActivationTransactionRetainsJournalWhenRollbackIsIncomplete(t *testing.T) {
	previous := []byte("EURYPHOS_NATS_ENABLED=false\n")
	enabled, err := setMasterNATSSetting(previous, "true")
	if err != nil {
		t.Fatal(err)
	}
	fake := newFakeMasterNATSActivationTransaction(previous)
	activationFailure := errors.New("service restart failed")
	restoreFailure := errors.New("restore write failed")
	fake.restartErrors = []error{activationFailure}
	fake.writeEnvironmentErrors = []error{nil, restoreFailure}
	err = runMasterNATSActivationTransaction(
		fake.ops(),
		masterNATSActivationJournal{Version: 1, PreviousEnvironment: previous},
		previous, enabled, "enabled", "active", func() error { return nil },
	)
	if err == nil || !strings.Contains(err.Error(), "rollback incomplete") ||
		!strings.Contains(err.Error(), "journal retained") {
		t.Fatalf("incomplete rollback was not surfaced as fail-closed: %v", err)
	}
	if !fake.journalExists || !bytes.Equal(fake.env, enabled) {
		t.Fatalf("unsafe rollback state was not preserved for pre-start recovery: journal=%t env=%q", fake.journalExists, fake.env)
	}
	if got := fake.events[len(fake.events)-1]; got != "write-environment" {
		t.Fatalf("rollback continued after environment restore failed: last effect=%q", got)
	}
}
