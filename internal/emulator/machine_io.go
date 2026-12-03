package emulator

import (
	"fmt"
	"io"

	"github.com/jenska/gost/internal/config"
	"github.com/jenska/gost/internal/devices"
	cpu "github.com/jenska/m68kemu"
)

const (
	// defaultROMHighAlias is the normal ST ROM mirror used for reset vectors.
	defaultROMHighAlias = 0xFC0000
	// secondaryROMAlias is the lower EmuTOS/TOS mirror used by real ST layouts.
	secondaryROMAlias = 0xE00000
	// cartridgeBase is the start of the cartridge port.
	cartridgeBase = 0xFA0000
	// ioBase is the start of the memory-mapped hardware registers.
	ioBase = 0xFF8000
	// addressSpaceEnd is the end of the 68000's 24-bit address space.
	addressSpaceEnd = 0x1000000
	// stepQuantumCycles bounds how far devices can drift between CPU dispatches.
	stepQuantumCycles = 512
	// guestMouseXAddr and guestMouseYAddr are EmuTOS desktop mouse variables used
	// only by debug/test helpers to observe IKBD mouse motion.
	guestMouseXAddr = 0x001E6C
	guestMouseYAddr = 0x001E6E
)

type (
	// AudioSource provides audio samples from the emulated machine.
	AudioSource interface {
		// DrainMonoF32 fills the provided buffer with mono audio samples at the
		// machine's configured sample rate, returning the number of samples written.
		DrainMonoF32([]float32) int
		// OutputSampleRate returns the sample rate in Hz for audio output.
		OutputSampleRate() int
	}

	// Machine owns the complete emulated ST instance: CPU, bus, RAM, display,
	// interrupt sources, and currently attached I/O devices. Most fields remain
	// package-private so tests can inspect hardware state without making those
	// internals part of the public API.
	Machine struct {
		cfg          *config.Config
		bus          *cpu.Bus
		cpu          *cpu.CPU
		ram          *devices.RAM
		rom          *devices.ROM
		overlayROM   *devices.OverlayROM
		memoryConfig *devices.MemoryConfig
		shifter      *devices.Shifter
		glue         *devices.GLUE
		mfp          *devices.MFP
		acia         *devices.ACIA
		fdc          *devices.FDC
		psg          *devices.PSG
		printer      *devices.PrinterPort
		rs232        *devices.RS232
		steSound     *devices.STESound
		megaRTC      *devices.MegaRTC // nil unless cfg.MegaRTC
		blitter      *devices.Blitter
		scratch      *devices.ScratchRegion
		// identity is what a save state must match to load into this machine.
		identity      machineIdentity
		clocked       []devices.Clocked
		frameCycles   uint64
		cpuCycleCarry uint64
		// cpuCycleDebt is how far the CPU ran past its last budget; see runCPU.
		cpuCycleDebt uint64
		// frameStartCPUCycles is the CPU cycle count at which the current
		// frame began; see shifterFrameClock.
		frameStartCPUCycles uint64
		traceWriter         io.Writer
		frameCounter        uint64
		// romMirrors map the ROM image at each of its aliases.
		romMirrors []*devices.ROMMirror
	}
)

func (m *Machine) FrameBuffer() []byte {
	return m.shifter.FrameBuffer()
}

// Dimensions returns the full shifter framebuffer dimensions.
func (m *Machine) Dimensions() (int, int) {
	return m.shifter.Dimensions()
}

func (m *Machine) DisplayFrameBuffer() []byte {
	return m.shifter.DisplayBuffer()
}

// DisplayDimensions returns the visible display-buffer dimensions after
// monitor-mode scaling and cropping have been applied.
func (m *Machine) DisplayDimensions() (int, int) {
	return m.shifter.DisplayDimensions()
}

// DisplayViewport reports the visible display rectangle within the raw
// framebuffer. It is useful for UIs that want to show exactly what the monitor
// would show while retaining access to the full shifter frame.
func (m *Machine) DisplayViewport() (x, y, width, height int) {
	return m.shifter.DisplayViewport()
}

// Registers returns a snapshot of the CPU register file.
func (m *Machine) Registers() cpu.Registers {
	return m.cpu.Registers()
}

// DebugState returns the CPU debugger state used by the frontend debugger.
func (m *Machine) DebugState() cpu.DebugState {
	return m.cpu.DebugState()
}

// ShifterDebugStats exposes the most recent shifter timing/render counters.
func (m *Machine) ShifterDebugStats() devices.ShifterDebugStats {
	return m.shifter.DebugStats()
}

// Cycles returns total CPU cycles executed since reset.
func (m *Machine) Cycles() uint64 {
	return m.cpu.Cycles()
}

// PushKey injects an IKBD keyboard make or break event.
func (m *Machine) PushKey(scancode byte, pressed bool) {
	m.acia.PushKey(scancode, pressed)
}

// PushMouse injects relative IKBD mouse motion and button state.
func (m *Machine) PushMouse(dx, dy int, buttons byte) {
	m.acia.PushMouse(dx, dy, buttons)
}

// MousePosition reads the current EmuTOS desktop mouse position from guest RAM.
// It returns ok=false until the desktop has initialized those variables.
func (m *Machine) MousePosition() (x, y int, ok bool) {
	width, height := m.Dimensions()
	if width <= 0 || height <= 0 {
		return 0, 0, false
	}

	xValue, err := m.ram.Read(cpu.Word, guestMouseXAddr)
	if err != nil {
		return 0, 0, false
	}
	yValue, err := m.ram.Read(cpu.Word, guestMouseYAddr)
	if err != nil {
		return 0, 0, false
	}

	x = int(uint16(xValue))
	y = int(uint16(yValue))
	if x < 0 || x >= width || y < 0 || y >= height {
		return 0, 0, false
	}

	return x, y, true
}

func (m *Machine) AudioSource() AudioSource {
	if m.steSound != nil {
		return newMixedAudioSource(m.psg, m.steSound)
	}
	return m.psg
}

// InsertFloppy inserts a decoded disk image into floppy drive 0 (A:) or 1 (B:).
func (m *Machine) InsertFloppy(drive int, image *DiskImage) error {
	if drive < 0 || drive > 1 {
		return fmt.Errorf("unsupported floppy drive %d", drive)
	}
	if image == nil {
		return fmt.Errorf("disk image is required")
	}
	return m.fdc.InsertDiskIntoDriveWithGeometry(
		drive,
		image.Data,
		image.Geometry.SectorsPerTrack,
		image.Geometry.Sides,
		image.Geometry.Tracks,
	)
}

// EjectFloppy removes the disk image from floppy drive 0 (A:) or 1 (B:).
// SetFastFloppy switches floppy commands between instant completion and real
// WD1772 timing. It takes effect with the next command.
func (m *Machine) SetFastFloppy(fast bool) {
	m.fdc.SetFastFloppy(fast)
}

func (m *Machine) EjectFloppy(drive int) error {
	if drive < 0 || drive > 1 {
		return fmt.Errorf("unsupported floppy drive %d", drive)
	}
	return m.fdc.EjectDiskFromDrive(drive)
}

// RequestInterrupt queues a CPU interrupt at the given level (1-7). Pass
// cpu.AutoVector for vector to auto-vector it.
func (m *Machine) RequestInterrupt(level, vector uint8) error {
	return m.cpu.RequestInterrupt(level, vector)
}

// HardDiskSizeBytes reports the active ACSI hard disk image size.
func (m *Machine) HardDiskSizeBytes() int {
	return m.fdc.HardDiskSizeBytes()
}

// HardDiskImage returns a copy of the current ACSI hard disk image.
func (m *Machine) HardDiskImage() []byte {
	return m.fdc.HardDiskImage()
}

// SetHardDiskImage replaces the active ACSI hard disk image.
func (m *Machine) SetHardDiskImage(image []byte) error {
	return m.fdc.SetHardDiskImage(image)
}

// PrinterOutput returns bytes captured from the emulated Centronics printer
// port. Data is latched from PSG Port B on the active-low strobe.
func (m *Machine) PrinterOutput() []byte {
	return m.printer.Output()
}

// ClearPrinterOutput discards captured printer bytes.
func (m *Machine) ClearPrinterOutput() {
	m.printer.ClearOutput()
}

// SetPrinterBusy drives the printer BUSY input exposed through MFP GPIP0.
func (m *Machine) SetPrinterBusy(busy bool) {
	m.printer.SetBusy(busy)
	m.mfp.SetPrinterBusy(busy)
}

// PushRS232Input injects bytes into the ST modem port receive path. The MFP
// exposes them through UDR/RSR and raises the USART receive interrupt when
// guest software has enabled and unmasked that channel.
func (m *Machine) PushRS232Input(data []byte) {
	m.mfp.PushRS232Input(data)
}

// RS232Output returns bytes written by guest software to the ST modem port.
func (m *Machine) RS232Output() []byte {
	return m.rs232.Output()
}

// ClearRS232Output discards captured modem-port transmit bytes.
func (m *Machine) ClearRS232Output() {
	m.rs232.ClearOutput()
}

// PushMIDIInput injects raw MIDI bytes into ACIA channel 1.
func (m *Machine) PushMIDIInput(data []byte) {
	m.acia.PushMIDIInput(data)
}

// MIDIOutput returns bytes written by guest software to ACIA channel 1.
func (m *Machine) MIDIOutput() []byte {
	return m.acia.MIDIOutput()
}

// ClearMIDIOutput discards captured MIDI transmit bytes.
func (m *Machine) ClearMIDIOutput() {
	m.acia.ClearMIDIOutput()
}

// LoadIntoRAM copies payload into guest RAM at address. It is intentionally
// small and test-oriented; normal software should reach RAM through the bus.
func (m *Machine) LoadIntoRAM(address uint32, payload []byte) error {
	return m.ram.LoadAt(address, payload)
}
