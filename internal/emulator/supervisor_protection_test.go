package emulator

import (
	"testing"

	"github.com/jenska/gost/internal/config"
)

// userModeReadROM builds a ROM that installs a bus error handler, drops to
// user mode and reads a word from address. It returns the ROM, the address of
// the loop after the read and the address of the handler.
func userModeReadROM(address uint32) (rom []byte, after, handler uint32) {
	base := uint32(defaultROMHighAlias + 8)
	handler = base + 32
	code := []byte{
		0x46, 0xFC, 0x27, 0x00, // move.w #$2700,sr
		0x21, 0xFC, byte(handler >> 24), byte(handler >> 16), byte(handler >> 8), byte(handler), 0x00, 0x08, // move.l #handler,$8.w
		0x41, 0xF9, 0x00, 0x00, 0x60, 0x00, // lea $6000,a0
		0x4E, 0x60, // move.l a0,usp
		0x46, 0xFC, 0x07, 0x00, // move.w #$0700,sr: user mode
		0x30, 0x39, byte(address >> 24), byte(address >> 16), byte(address >> 8), byte(address), // move.w <address>.l,d0
		0x60, 0xFE, // after: bra.s *
		0x60, 0xFE, // handler: bra.s *
	}
	return loopROM(code), base + 30, handler
}

// runToLoop steps until the CPU reaches either a or b and returns where it
// ended.
func runToLoop(t *testing.T, m *Machine, a, b uint32) uint32 {
	t.Helper()
	for range 100 {
		if pc := m.Registers().PC; pc == a || pc == b {
			return pc
		}
		if err := m.cpu.Step(); err != nil {
			t.Fatalf("step at $%06x: %v", m.Registers().PC, err)
		}
	}
	t.Fatalf("CPU never reached $%06x or $%06x; PC=$%06x", a, b, m.Registers().PC)
	return 0
}

// The ST's GLUE decodes the 68000's function code lines: in user mode, the
// vectors and system variables below $800 and the whole I/O area from
// $FF8000 take a bus error. RAM above $800 and the ROM stay readable.
func TestUserModeAccessesFaultLikeTheGLUE(t *testing.T) {
	for _, tc := range []struct {
		name    string
		address uint32
		fault   bool
	}{
		{"system variables", 0x000400, true},
		{"last protected byte pair", 0x0007FE, true},
		{"shifter palette", 0xFF8240, true},
		{"MFP", 0xFFFA00, true},
		{"unclaimed I/O hole", 0xFFF000, true},
		{"RAM above the system area", 0x000800, false},
		{"ROM", defaultROMHighAlias, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rom, after, handler := userModeReadROM(tc.address)
			m, err := NewMachine(config.DefaultConfig(), rom)
			if err != nil {
				t.Fatalf("create machine: %v", err)
			}
			got := runToLoop(t, m, after, handler)
			if faulted := got == handler; faulted != tc.fault {
				t.Fatalf("user read of $%06x: bus error = %v, want %v", tc.address, faulted, tc.fault)
			}
			if tc.fault && m.Registers().SR&0x2000 == 0 {
				t.Fatalf("bus error handler runs in user mode: SR=%04x", m.Registers().SR)
			}
		})
	}
}

// Supervisor code and devices without a CPU (DMA, the host) still reach the
// guarded areas.
func TestSupervisorAndHostAccessesPassTheGuard(t *testing.T) {
	m, err := NewMachine(config.DefaultConfig(), loopROM(nil))
	if err != nil {
		t.Fatalf("create machine: %v", err)
	}
	if err := m.bus.Write(2, 0x000400, 0x1234); err != nil {
		t.Fatalf("host write to $400: %v", err)
	}
	if v, err := m.bus.Read(2, 0x000400); err != nil || v != 0x1234 {
		t.Fatalf("host read of $400 = %04x, %v; want 1234", v, err)
	}
	// The overlay still serves the reset vectors through the guard.
	if v, err := m.bus.Read(4, 0x000004); err != nil || v != defaultROMHighAlias+8 {
		t.Fatalf("reset PC through overlay = %08x, %v", v, err)
	}
}

// A double bus fault halts the 68000 and the ST hangs with it: frames keep
// coming, the CPU stays put, and a reset brings it back.
func TestDoubleBusFaultHaltsTheMachineWithoutEndingIt(t *testing.T) {
	code := []byte{
		0x46, 0xFC, 0x27, 0x00, // move.w #$2700,sr
		0x4F, 0xF9, 0x00, 0x00, 0x00, 0x01, // lea $1,a7: odd stack pointer
		0x30, 0x39, 0x00, 0xFF, 0xFE, 0x00, // move.w $FFFE00,d0: bus error, whose frame cannot be stacked
		0x60, 0xFE, // bra.s *
	}
	m, err := NewMachine(config.DefaultConfig(), loopROM(code))
	if err != nil {
		t.Fatalf("create machine: %v", err)
	}
	for i := range 3 {
		before := m.Cycles()
		if _, err := m.StepFrame(); err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
		if m.Cycles() <= before {
			t.Fatalf("frame %d: machine clock stood still while halted", i)
		}
	}
	if !m.Halted() {
		t.Fatal("CPU not halted after a double bus fault")
	}
	if err := m.Reset(); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if m.Halted() {
		t.Fatal("reset did not end the halt")
	}
}
