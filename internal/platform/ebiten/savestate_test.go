package ebiten

import (
	"testing"

	"github.com/jenska/gost/internal/config"
)

func TestAppSavesAndLoadsStateFiles(t *testing.T) {
	t.Setenv(config.ConfigDirEnv, t.TempDir())
	app := newTestApp(t)
	for range 10 {
		if _, err := app.machine.StepFrame(); err != nil {
			t.Fatal(err)
		}
	}
	saved := app.machine.Cycles()
	if err := app.saveState(quickStateName); err != nil {
		t.Fatalf("save: %v", err)
	}
	names, err := config.ListStates()
	if err != nil || len(names) != 1 || names[0] != quickStateName {
		t.Fatalf("saved states = %v, %v; want [%s]", names, err, quickStateName)
	}
	if _, err := app.machine.StepFrame(); err != nil {
		t.Fatal(err)
	}
	if err := app.loadState(quickStateName); err != nil {
		t.Fatalf("load: %v", err)
	}
	if got := app.machine.Cycles(); got != saved {
		t.Fatalf("cycles after load = %d, want the saved %d", got, saved)
	}
	if err := app.loadState("missing"); err == nil {
		t.Fatal("loading a state that was never saved succeeded")
	}
	if err := app.saveState("../escape"); err == nil {
		t.Fatal("a state name with a path was accepted")
	}
}
