package devices

import (
	"errors"
	"testing"

	"github.com/jenska/gost/internal/config"
	cpu "github.com/jenska/m68kemu"
)

func TestSupervisorOnlyFaultsUserAccesses(t *testing.T) {
	mfp := NewMFP(&config.Config{ClockHz: 8_000_000})
	guard := GuardSupervisorOnly(mfp)

	if start, end := guard.AddressRange(); start != 0xFFFA00 || end != 0xFFFA3F {
		t.Fatalf("range = $%06x-$%06x, want the MFP's", start, end)
	}
	if got, want := guard.WaitStates(cpu.Byte, 0xFFFA01), mfp.WaitStates(cpu.Byte, 0xFFFA01); got != want {
		t.Fatalf("wait states = %d, want the MFP's %d", got, want)
	}

	var busErr cpu.BusError
	for _, fc := range []cpu.FunctionCode{cpu.FCUserData, cpu.FCUserProgram} {
		if _, err := guard.ReadFC(fc, cpu.Byte, 0xFFFA01); !errors.As(err, &busErr) {
			t.Fatalf("%v read: err = %v, want a bus error", fc, err)
		}
		if err := guard.WriteFC(fc, cpu.Byte, 0xFFFA01, 0); !errors.As(err, &busErr) {
			t.Fatalf("%v write: err = %v, want a bus error", fc, err)
		}
	}
	for _, fc := range []cpu.FunctionCode{cpu.FCSupervisorData, cpu.FCSupervisorProgram} {
		if _, err := guard.ReadFC(fc, cpu.Byte, 0xFFFA01); err != nil {
			t.Fatalf("%v read: %v", fc, err)
		}
		if err := guard.WriteFC(fc, cpu.Byte, 0xFFFA03, 0xFF); err != nil {
			t.Fatalf("%v write: %v", fc, err)
		}
	}
	// Accesses without a function code (DMA, host tools) pass.
	if _, err := guard.Read(cpu.Byte, 0xFFFA01); err != nil {
		t.Fatalf("plain read: %v", err)
	}
}

func TestSupervisorOnlyKeepsSparseDecoding(t *testing.T) {
	overlay := NewOverlayROM(nil, nil)
	guard := NewSupervisorOnly(0, 7, overlay)
	if !guard.Contains(0) {
		t.Fatal("guard drops an address the overlay decodes")
	}
	overlay.Disable()
	if guard.Contains(0) {
		t.Fatal("guard claims an address the disabled overlay leaves to RAM")
	}
}

func TestLowMemoryRoutesOverlayThenRAM(t *testing.T) {
	ram := NewRAM(0, 0x1000)
	rom := NewROM([]byte{0, 0, 0x10, 0, 0, 0xFC, 0, 8}, 0xFC0000, 0)
	overlay := NewOverlayROM(rom, ram)
	low := NewLowMemory(overlay, ram)

	if err := low.Write(cpu.Word, 0x400, 0xBEEF); err != nil {
		t.Fatalf("write: %v", err)
	}
	if v, _ := ram.Read(cpu.Word, 0x400); v != 0xBEEF {
		t.Fatalf("RAM = %04x, want BEEF", v)
	}
	if v, _ := low.Read(cpu.Long, 4); v != 0xFC0008 {
		t.Fatalf("reset PC with overlay = %08x, want FC0008", v)
	}
	overlay.Disable()
	if v, _ := low.Read(cpu.Long, 4); v != 0 {
		t.Fatalf("reset PC without overlay = %08x, want RAM's 0", v)
	}
}
