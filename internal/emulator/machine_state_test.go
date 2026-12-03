package emulator

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"testing"

	"github.com/jenska/gost/internal/assets"
	"github.com/jenska/gost/internal/config"
)

// frameTrace is what a run of frames shows: one picture hash per frame and
// where the CPU ends up.
type frameTrace struct {
	frames []([sha256.Size]byte)
	cycles uint64
	pc     uint32
	sr     uint16
}

// runTraced steps frames frames, feeding the same mouse and keyboard input
// at the same frames on every run, and records what the machine shows.
func runTraced(t *testing.T, m *Machine, frames int) frameTrace {
	t.Helper()
	var tr frameTrace
	for i := range frames {
		switch i % 25 {
		case 3:
			m.PushMouse(4, -3, 0)
		case 11:
			m.PushKey(0x39, true) // space
		case 12:
			m.PushKey(0x39, false)
		}
		if _, err := m.StepFrame(); err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
		tr.frames = append(tr.frames, sha256.Sum256(m.DisplayFrameBuffer()))
	}
	regs := m.Registers()
	tr.cycles, tr.pc, tr.sr = m.Cycles(), regs.PC, regs.SR
	return tr
}

func compareTraces(t *testing.T, label string, want, got frameTrace) {
	t.Helper()
	for i := range want.frames {
		if got.frames[i] != want.frames[i] {
			t.Fatalf("%s: frame %d differs from the original run", label, i)
		}
	}
	if got.cycles != want.cycles || got.pc != want.pc || got.sr != want.sr {
		t.Fatalf("%s: ends at cycles=%d pc=%06x sr=%04x, original at cycles=%d pc=%06x sr=%04x",
			label, got.cycles, got.pc, got.sr, want.cycles, want.pc, want.sr)
	}
}

// A machine loaded from a save state continues frame for frame, picture for
// picture, like the machine that saved it: in a fresh machine and in one
// that has run on in the meantime.
func TestSaveStateContinuesIdentically(t *testing.T) {
	for _, model := range []config.MachineModel{config.MachineModelST, config.MachineModelSTE} {
		t.Run(string(model), func(t *testing.T) {
			cfg := config.DefaultConfig()
			cfg.Model = model
			m, err := NewMachine(cfg, assets.DefaultROM())
			if err != nil {
				t.Fatalf("create machine: %v", err)
			}
			m.acia.SetIKBDEmulatedClock(tosBootClockStart, cfg.ClockHz)
			if err := m.InsertFloppy(0, blankFloppy()); err != nil {
				t.Fatalf("insert floppy: %v", err)
			}
			runTraced(t, m, 200)

			var state bytes.Buffer
			if err := m.SaveState(&state); err != nil {
				t.Fatalf("save state: %v", err)
			}
			const frames = 150
			original := runTraced(t, m, frames)

			fresh, err := NewMachine(cfg, assets.DefaultROM())
			if err != nil {
				t.Fatalf("create machine: %v", err)
			}
			if err := fresh.LoadState(bytes.NewReader(state.Bytes())); err != nil {
				t.Fatalf("load state into a fresh machine: %v", err)
			}
			compareTraces(t, "fresh machine", original, runTraced(t, fresh, frames))

			// The original machine has moved on; loading takes it back.
			if err := m.LoadState(bytes.NewReader(state.Bytes())); err != nil {
				t.Fatalf("load state into the running machine: %v", err)
			}
			compareTraces(t, "running machine", original, runTraced(t, m, frames))
		})
	}
}

// A save state from a differently built machine is refused, and the machine
// it was offered to carries on untouched.
func TestLoadStateRejectsAnotherMachine(t *testing.T) {
	m := mustMachine(t, assets.DefaultROM())
	for range 20 {
		if _, err := m.StepFrame(); err != nil {
			t.Fatal(err)
		}
	}
	var state bytes.Buffer
	if err := m.SaveState(&state); err != nil {
		t.Fatalf("save state: %v", err)
	}

	cfg := config.DefaultConfig()
	cfg.RAMSize = 4 * 1024 * 1024
	other, err := NewMachine(cfg, assets.DefaultROM())
	if err != nil {
		t.Fatalf("create machine: %v", err)
	}
	var before, after bytes.Buffer
	if err := other.SaveState(&before); err != nil {
		t.Fatal(err)
	}
	if err := other.LoadState(bytes.NewReader(state.Bytes())); !errors.Is(err, ErrStateMismatch) {
		t.Fatalf("load into a 4 MB machine: err = %v, want ErrStateMismatch", err)
	}
	if err := other.SaveState(&after); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before.Bytes(), after.Bytes()) {
		t.Fatal("a refused save state changed the machine")
	}

	if err := m.LoadState(bytes.NewReader([]byte("not a state"))); err == nil {
		t.Fatal("garbage loaded as a save state")
	}
	// A state cut short fails part way through and rolls back.
	before.Reset()
	if err := m.SaveState(&before); err != nil {
		t.Fatal(err)
	}
	cut := state.Bytes()[:state.Len()-100]
	if err := m.LoadState(bytes.NewReader(cut)); err == nil {
		t.Fatal("a truncated save state loaded")
	}
	after.Reset()
	if err := m.SaveState(&after); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before.Bytes(), after.Bytes()) {
		t.Fatal("a truncated save state left the machine changed")
	}
}
