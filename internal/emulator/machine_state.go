package emulator

import (
	"bytes"
	"crypto/sha256"
	"encoding/gob"
	"errors"
	"fmt"
	"io"

	"github.com/jenska/gost/internal/config"
	"github.com/jenska/gost/internal/devices"
)

// Save states. A save state holds everything that decides how the ST goes on
// from the end of a frame: the CPU (registers, cycle count, halted state,
// prefetch queue, through m68kemu's CPU.SaveState), RAM, every chip's
// registers and timing, the disks in the floppy drives and the last picture.
// It does not hold configuration, the ROM or cartridge, the hard disk's
// contents (the image is its own file and keeps them) or host-side audio and
// trace state.
//
// A state loads only into a machine built the same way: the same model, RAM,
// clocks, monitor, clock chips, ROM and cartridge image, and hard disk size.

// stateMagic opens every save state file.
const stateMagic = "GoST save state"

// stateVersion changes whenever the layout of a save state does.
const stateVersion = 1

// ErrStateMismatch reports a save state made by a differently built machine.
var ErrStateMismatch = errors.New("save state does not fit this machine")

// machineIdentity is the part of the configuration a save state depends on.
type machineIdentity struct {
	Model        config.MachineModel
	RAMSize      uint32
	ClockHz      uint64
	CPUClockHz   uint64
	FrameHz      uint64
	ColorMonitor bool
	MidResYScale int
	ICDRTC       bool
	MegaRTC      bool
	Blitter      bool
	ROM          [sha256.Size]byte
	Cartridge    [sha256.Size]byte
}

func newMachineIdentity(cfg *config.Config, romImage, cartridgeImage []byte, blitter bool) machineIdentity {
	id := machineIdentity{
		Model:        cfg.Model,
		RAMSize:      cfg.RAMSize,
		ClockHz:      cfg.ClockHz,
		CPUClockHz:   cfg.CPUClockHz,
		FrameHz:      cfg.FrameHz,
		ColorMonitor: cfg.ColorMonitor,
		MidResYScale: cfg.MidResYScale,
		ICDRTC:       cfg.ICDRTC,
		MegaRTC:      cfg.MegaRTC,
		Blitter:      blitter,
		ROM:          sha256.Sum256(romImage),
	}
	if len(cartridgeImage) > 0 {
		id.Cartridge = sha256.Sum256(cartridgeImage)
	}
	return id
}

// mismatch names the first difference between a saved identity and id.
func (id machineIdentity) mismatch(saved machineIdentity) string {
	switch {
	case saved.Model != id.Model:
		return fmt.Sprintf("it is from an %s, this is an %s", saved.Model, id.Model)
	case saved.RAMSize != id.RAMSize:
		return fmt.Sprintf("it has %d KB of RAM, this machine %d KB", saved.RAMSize/1024, id.RAMSize/1024)
	case saved.ROM != id.ROM:
		return "it was made with another TOS ROM"
	case saved.Cartridge != id.Cartridge:
		return "it was made with another cartridge"
	case saved.ColorMonitor != id.ColorMonitor:
		return "it was made with the other monitor"
	case saved.ClockHz != id.ClockHz || saved.CPUClockHz != id.CPUClockHz || saved.FrameHz != id.FrameHz:
		return "it was made with other clock speeds"
	case saved.ICDRTC != id.ICDRTC || saved.MegaRTC != id.MegaRTC:
		return "it was made with other clock chips"
	case saved.Blitter != id.Blitter:
		return "it was made with the blitter switched the other way"
	case saved.MidResYScale != id.MidResYScale:
		return "it was made with another medium resolution scale"
	}
	return ""
}

type stateHeader struct {
	Magic    string
	Version  int
	Identity machineIdentity
}

// machineTiming is the Machine's own share of the timing state.
type machineTiming struct {
	CPUCycleCarry       uint64
	CPUCycleDebt        uint64
	FrameStartCPUCycles uint64
	FrameCounter        uint64
}

// stateDevices lists the devices in the order a save state holds them.
func (m *Machine) stateDevices() []devices.Stateful {
	parts := []devices.Stateful{
		m.ram, m.overlayROM, m.memoryConfig, m.scratch,
		m.shifter, m.glue, m.blitter, m.mfp, m.acia, m.fdc, m.psg,
		m.printer, m.rs232,
	}
	if m.steSound != nil {
		parts = append(parts, m.steSound)
	}
	if m.megaRTC != nil {
		parts = append(parts, m.megaRTC)
	}
	return parts
}

// SaveState writes the machine's save state to w. Call it between frames,
// not from inside StepFrame or RunUntil.
func (m *Machine) SaveState(w io.Writer) error {
	var cpuState bytes.Buffer
	if err := m.cpu.SaveState(&cpuState); err != nil {
		return fmt.Errorf("CPU state: %w", err)
	}

	var buf bytes.Buffer
	e := gob.NewEncoder(&buf)
	if err := e.Encode(stateHeader{Magic: stateMagic, Version: stateVersion, Identity: m.identity}); err != nil {
		return err
	}
	if err := e.Encode(cpuState.Bytes()); err != nil {
		return err
	}
	if err := e.Encode(machineTiming{
		CPUCycleCarry:       m.cpuCycleCarry,
		CPUCycleDebt:        m.cpuCycleDebt,
		FrameStartCPUCycles: m.frameStartCPUCycles,
		FrameCounter:        m.frameCounter,
	}); err != nil {
		return err
	}
	for _, part := range m.stateDevices() {
		if err := part.SaveState(e); err != nil {
			return err
		}
	}
	_, err := w.Write(buf.Bytes())
	return err
}

// LoadState continues the machine from a save state SaveState wrote. A state
// from a differently built machine fails with ErrStateMismatch. On any error
// the machine is left as it was.
func (m *Machine) LoadState(r io.Reader) error {
	d := gob.NewDecoder(r)
	var header stateHeader
	if err := d.Decode(&header); err != nil || header.Magic != stateMagic {
		return fmt.Errorf("not a GoST save state")
	}
	if header.Version != stateVersion {
		return fmt.Errorf("%w: save state version %d, this GoST reads version %d", ErrStateMismatch, header.Version, stateVersion)
	}
	if why := m.identity.mismatch(header.Identity); why != "" {
		return fmt.Errorf("%w: %s", ErrStateMismatch, why)
	}

	var backup bytes.Buffer
	if err := m.SaveState(&backup); err != nil {
		return fmt.Errorf("back up the running machine: %w", err)
	}
	if err := m.loadParts(d); err != nil {
		if restoreErr := m.restore(&backup); restoreErr != nil {
			return errors.Join(err, fmt.Errorf("restore the running machine: %w", restoreErr))
		}
		return err
	}
	return nil
}

// restore loads a backup SaveState made of this very machine.
func (m *Machine) restore(backup io.Reader) error {
	d := gob.NewDecoder(backup)
	var header stateHeader
	if err := d.Decode(&header); err != nil {
		return err
	}
	return m.loadParts(d)
}

// loadParts reads everything after the header.
func (m *Machine) loadParts(d *gob.Decoder) error {
	var cpuState []byte
	if err := d.Decode(&cpuState); err != nil {
		return fmt.Errorf("CPU state: %w", err)
	}
	var timing machineTiming
	if err := d.Decode(&timing); err != nil {
		return fmt.Errorf("machine timing: %w", err)
	}
	if err := m.cpu.LoadState(bytes.NewReader(cpuState)); err != nil {
		return fmt.Errorf("CPU state: %w", err)
	}
	for _, part := range m.stateDevices() {
		if err := part.LoadState(d); err != nil {
			return err
		}
	}
	m.cpuCycleCarry = timing.CPUCycleCarry
	m.cpuCycleDebt = timing.CPUCycleDebt
	m.frameStartCPUCycles = timing.FrameStartCPUCycles
	m.frameCounter = timing.FrameCounter
	return nil
}
