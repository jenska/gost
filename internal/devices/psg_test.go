package devices

import (
	"bytes"
	"encoding/gob"
	"slices"
	"testing"
)

func TestPSGReadWriteTracksSelectedRegister(t *testing.T) {
	psg := NewPSG(8_000_000)

	if err := psg.Write(0, psgBase, 8); err != nil {
		t.Fatalf("select register: %v", err)
	}
	if err := psg.Write(0, psgBase+2, 0x0F); err != nil {
		t.Fatalf("write data: %v", err)
	}

	value, err := psg.Read(0, psgBase+2)
	if err != nil {
		t.Fatalf("read data: %v", err)
	}
	if value != 0x0F {
		t.Fatalf("unexpected register value: got %02x want 0f", value)
	}
}

func TestPSGAdvanceGeneratesSamples(t *testing.T) {
	psg := NewPSG(8_000_000)
	writePSGRegister(t, psg, 0, 0x10)
	writePSGRegister(t, psg, 1, 0x00)
	writePSGRegister(t, psg, 7, 0x3E)
	writePSGRegister(t, psg, 8, 0x0F)

	psg.Advance(40_000)

	if psg.OutputSampleRate() != psgSampleRate {
		t.Fatalf("unexpected sample rate: got %d want %d", psg.OutputSampleRate(), psgSampleRate)
	}

	samples := make([]float32, 1024)
	n := psg.DrainMonoF32(samples)
	if n == 0 {
		t.Fatalf("expected generated samples after advancing PSG")
	}

	var nonZero bool
	for i := range n {
		if samples[i] != 0 {
			nonZero = true
			break
		}
	}
	if !nonZero {
		t.Fatalf("expected audible non-zero samples")
	}
}

func TestPSGEmuTOSKeyclickSequenceGeneratesSamples(t *testing.T) {
	psg := NewPSG(8_000_000)
	writePSGRegister(t, psg, 0, 0x3B)
	writePSGRegister(t, psg, 1, 0x00)
	writePSGRegister(t, psg, 2, 0x00)
	writePSGRegister(t, psg, 3, 0x00)
	writePSGRegister(t, psg, 4, 0x00)
	writePSGRegister(t, psg, 5, 0x00)
	writePSGRegister(t, psg, 6, 0x00)
	writePSGRegister(t, psg, 7, 0xFE)
	writePSGRegister(t, psg, 8, 0x10)
	writePSGRegister(t, psg, 13, 0x03)
	writePSGRegister(t, psg, 11, 0x80)
	writePSGRegister(t, psg, 12, 0x01)

	psg.Advance(40_000)

	samples := make([]float32, 2048)
	n := psg.DrainMonoF32(samples)
	if n == 0 {
		t.Fatalf("expected generated samples after EmuTOS keyclick sequence")
	}

	var nonZero bool
	for i := range n {
		if samples[i] != 0 {
			nonZero = true
			break
		}
	}
	if !nonZero {
		t.Fatalf("expected EmuTOS keyclick sequence to generate audible samples")
	}
}

func TestPSGNotifiesPortAObservers(t *testing.T) {
	psg := NewPSG(8_000_000)
	var values []byte
	psg.SetPortAObserver(func(value byte) {
		values = append(values, value)
	})

	writePSGRegister(t, psg, 14, 0x05)

	if len(values) == 0 {
		t.Fatalf("expected at least one port A notification")
	}
	if values[len(values)-1] != 0x05 {
		t.Fatalf("unexpected final port A value: got %02x want 05", values[len(values)-1])
	}
}

func TestPSGNotifiesPortBObservers(t *testing.T) {
	psg := NewPSG(8_000_000)
	var values []byte
	psg.SetPortBObserver(func(value byte) {
		values = append(values, value)
	})

	writePSGRegister(t, psg, 7, 0x80)
	writePSGRegister(t, psg, 15, 0xA5)

	if len(values) == 0 {
		t.Fatalf("expected at least one port B notification")
	}
	if values[len(values)-1] != 0xA5 {
		t.Fatalf("unexpected final port B value: got %02x want a5", values[len(values)-1])
	}
}

func writePSGRegister(t *testing.T, psg *PSG, reg, value byte) {
	t.Helper()
	if err := psg.Write(0, psgBase, uint32(reg)); err != nil {
		t.Fatalf("select register %d: %v", reg, err)
	}
	if err := psg.Write(0, psgBase+2, uint32(value)); err != nil {
		t.Fatalf("write register %d: %v", reg, err)
	}
}

func drainPSG(p *PSG) []float32 {
	samples := make([]float32, 8192)
	return samples[:p.DrainMonoF32(samples)]
}

func TestPSGSaveStateContinuesTheWaveform(t *testing.T) {
	orig := NewPSG(8_000_000)
	for _, w := range [][2]byte{
		{0, 0x1d}, {1, 0x01}, {6, 0x05}, {7, 0x30}, {8, 0x0f}, {9, 0x10},
		{11, 0x0b}, {12, 0x00}, {13, 0x0e}, {2, 0x77}, {14, 0x05},
	} {
		writePSGRegister(t, orig, w[0], w[1])
	}
	orig.Advance(12_347) // leaves a fractional PSG cycle in the clock domain
	drainPSG(orig)

	var buf bytes.Buffer
	if err := orig.SaveState(gob.NewEncoder(&buf)); err != nil {
		t.Fatal(err)
	}
	restored := NewPSG(8_000_000)
	writePSGRegister(t, restored, 0, 0xff)
	if err := restored.LoadState(gob.NewDecoder(&buf)); err != nil {
		t.Fatal(err)
	}
	drainPSG(restored)

	if restored.address != orig.address || restored.portALatch != orig.portALatch {
		t.Fatalf("address/port latch %d/%#x, want %d/%#x", restored.address, restored.portALatch, orig.address, orig.portALatch)
	}
	for range 3 {
		orig.Advance(30_001)
		restored.Advance(30_001)
		want, got := drainPSG(orig), drainPSG(restored)
		if len(want) == 0 || !slices.Equal(got, want) {
			t.Fatalf("output differs after LoadState (%d vs %d samples)", len(got), len(want))
		}
	}
}

func TestPSGLoadStateFailureLeavesPSGAlone(t *testing.T) {
	p := NewPSG(8_000_000)
	p.Advance(5) // a remainder in the clock domain that a load must not touch
	domain, err := NewPSG(8_000_000).clockDomain.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(psgState{Address: 3, Chip: []byte("junk"), ClockDomain: domain}); err != nil {
		t.Fatal(err)
	}
	writePSGRegister(t, p, 8, 0x0f)
	if err := p.LoadState(gob.NewDecoder(&buf)); err == nil {
		t.Fatal("LoadState accepted a corrupt chip state")
	}
	if p.address != 8 || p.clockDomain.Remainder() == 0 {
		t.Fatalf("address %d, remainder %d: a failed load changed the PSG", p.address, p.clockDomain.Remainder())
	}
	if v, _ := p.Read(0, psgBase); v != 0x0f {
		t.Fatalf("register 8 = %#x, want 0x0f", v)
	}
}
