package emulator

import (
	"fmt"
	"io"
	"os"

	"github.com/jenska/gost/internal/config"
	"github.com/jenska/gost/internal/devices"
	cpu "github.com/jenska/m68kemu"
)

func NewMachine(cfg *config.Config, romImage []byte) (*Machine, error) {
	return NewMachineWithCartridge(cfg, romImage, nil)
}

func NewMachineWithCartridge(cfg *config.Config, romImage []byte, cartridgeImage []byte) (*Machine, error) {
	return newMachine(cfg, romImage, cartridgeImage, machineOptions{})
}

// machineOptions holds construction switches that are not user configuration.
type machineOptions struct {
	// noBlitter leaves the blitter off the bus, so TOS falls back to its
	// software blit routines.
	noBlitter bool
	// noFastMemory sends every ROM access through the bus instead of letting
	// the CPU read the image directly. Used by benchmarks and by anyone
	// debugging a suspected direct-memory fault.
	noFastMemory bool
}

func newMachine(cfg *config.Config, romImage []byte, cartridgeImage []byte, opts machineOptions) (*Machine, error) {
	if len(romImage) == 0 {
		return nil, fmt.Errorf("ROM image is required")
	}
	frameCycles := cfg.FrameCycles()
	if frameCycles == 0 {
		return nil, fmt.Errorf("invalid frame timing: clock-hz %d / refresh %d Hz yields 0 frame cycles", cfg.ClockHz, cfg.RefreshHz())
	}

	// Core memory devices are created first because several later devices
	// perform DMA-style reads/writes directly against ST RAM.
	ram := devices.NewRAM(0x000000, cfg.RAMSize)
	rom := devices.NewROM(romImage, defaultROMHighAlias, secondaryROMAlias)
	cartridge, err := newCartridgeROM(cartridgeImage)
	if err != nil {
		return nil, err
	}
	overlayROM := devices.NewOverlayROM(rom, ram)
	memoryConfig := devices.NewMemoryConfig(overlayROM, cfg.RAMSize)
	memoryConfig.SetLinearBankTranslation(cfg.Model == config.MachineModelSTE)
	ram.SetMemoryConfig(memoryConfig)

	// Model-specific video hardware is the first real fork in machine setup.
	shifter, err := newModelShifter(cfg, ram)
	if err != nil {
		return nil, err
	}

	glue := devices.NewGLUE(cfg)
	blitter := devices.NewBlitter(ram)
	mfp := devices.NewMFP(cfg)
	acia := devices.NewACIA(mfp.SetACIAInterrupt)
	fdc := devices.NewFDC(ram, mfp.SetFDCInterrupt)
	fdc.SetFastFloppy(cfg.FastFloppy)
	psg := devices.NewPSG(cfg.ClockHz)
	printer := devices.NewPrinterPort()
	rs232 := devices.NewRS232()
	steSound, steSoundDevice := newModelSTESound(cfg, ram)

	mfp.AttachRS232(rs232)

	if cfg.ICDRTC {
		// The ICD RTC is reached through ACSI command bytes and reports its
		// detect/session line through MFP GPIP5.
		rtc := devices.NewICDRTC()
		mfp.AttachICDRTC(rtc)
		fdc.AttachICDRTC(rtc)
	}

	sizeBytes := cfg.HardDiskSizeMB * 1024 * 1024
	if err := fdc.CreateVirtualHardDisk(sizeBytes); err != nil {
		return nil, fmt.Errorf("create virtual hard disk: %w", err)
	}

	wirePSGPorts(psg, fdc, mfp, printer)

	scratch := devices.NewScratchRegion(0xFF8006, 0xFF8008)
	busDevices := []cpu.Device{
		// The GLUE reads the CPU's function code lines: user-mode accesses to
		// the vectors and system variables below $800 take a bus error. The
		// guard comes first, so RAM's direct-access span starts at $800 and
		// every low-memory access is checked. Behind it, the boot ROM overlay
		// answers for the reset vectors until TOS turns it off.
		devices.NewSupervisorOnly(0, devices.ProtectedLowMemoryEnd-1, devices.NewLowMemory(overlayROM, ram)),
		ram,
		ram.HighMirror(),
		memoryConfig,
		// $FF8006 is a system-control address EmuTOS pokes at startup; GoST does
		// not model it, so a scratch word answers the probe. GLUE itself (below)
		// is not memory-mapped.
		scratch,
		shifter,
		blitterDevice(blitter, opts),
		mfp,
		acia,
		fdc,
		psg,
		steSoundDevice,
		cartridge,
		newMonsterProbeRegion(),
	}

	var megaRTC *devices.MegaRTC
	if cfg.MegaRTC {
		// The Mega machines' built-in RP5C15 clock. Without it $FFFC20 reads as
		// open bus, which TOS takes as "no clock".
		megaRTC = devices.NewMegaRTC()
		busDevices = append(busDevices, megaRTC)
	}

	mirrors := romMirrors(rom, !opts.noFastMemory)
	busDevices = append(busDevices, openBusRegions(romImage)...)
	for _, mirror := range mirrors {
		busDevices = append(busDevices, mirror)
	}
	bus := cpu.NewBus(guardIODevices(busDevices)...)
	// RAM is read directly only while the MMU maps it one to one, and its range
	// follows the configured banks, so the bus remaps on every bank change.
	memoryConfig.OnLayoutChange(bus.Remap)
	blitter.SetBus(bus)
	// RAM and ROM accesses cost the plain 68000 bus cycle: the ST interleaves
	// CPU and video accesses, so there is no base wait state. Only I/O devices
	// add their own (see their WaitStates methods).

	// WithDeferredReset keeps construction from resetting the CPU against a bus
	// that is not fully described yet; machine.Reset below is the single reset
	// path.
	// WithCycleRounding(4) models the GLUE/MMU granting the CPU the bus only on
	// 4-cycle boundaries: an instruction listed at 10 cycles takes 12 on an ST.
	processor, err := cpu.NewCPU(bus, cpu.WithDeferredReset(), cpu.WithCycleRounding(4))
	if err != nil {
		return nil, err
	}
	processor.SetIRQSource(machineIRQ{glue: glue, mfp: mfp, fdc: fdc})

	machine := &Machine{
		cfg:          cfg,
		bus:          bus,
		cpu:          processor,
		ram:          ram,
		rom:          rom,
		romMirrors:   mirrors,
		overlayROM:   overlayROM,
		memoryConfig: memoryConfig,
		shifter:      shifter,
		glue:         glue,
		mfp:          mfp,
		acia:         acia,
		fdc:          fdc,
		psg:          psg,
		printer:      printer,
		rs232:        rs232,
		steSound:     steSound,
		megaRTC:      megaRTC,
		blitter:      blitter,
		scratch:      scratch,
		identity:     newMachineIdentity(cfg, romImage, cartridgeImage, !opts.noBlitter),
		clocked:      clockedDevices(glue, mfp, acia, fdc, psg, steSound),
		frameCycles:  frameCycles,
		traceWriter:  io.Discard,
	}

	shifter.SetFrameClock(machine.shifterFrameClock)

	if err := machine.Reset(); err != nil {
		return nil, err
	}

	if cfg.Trace == string(TraceModeSimple) {
		machine.EnableTrace(string(TraceModeSimple), os.Stdout)
	}

	return machine, nil
}

func clockedDevices(glue *devices.GLUE, mfp *devices.MFP, acia *devices.ACIA, fdc *devices.FDC, psg *devices.PSG, steSound *devices.STESound) []devices.Clocked {
	clocked := []devices.Clocked{glue, mfp, acia, fdc, psg}
	if steSound != nil {
		clocked = append(clocked, steSound)
	}
	return clocked
}

func newCartridgeROM(image []byte) (cpu.Device, error) {
	if len(image) == 0 {
		return devices.NewFixedValueRegion(
			0xFFFFFFFF,
			devices.AddressRange{Start: cartridgeBase, End: cartridgeBase + 0x10},
		), nil
	}

	cartridge, err := devices.NewCartridgeROM(image)
	if err != nil {
		return nil, fmt.Errorf("create cartridge ROM: %w", err)
	}

	return cartridge, nil
}

func newModelShifter(cfg *config.Config, ram *devices.RAM) (*devices.Shifter, error) {
	switch cfg.Model {
	case config.MachineModelST:
		return devices.NewSTShifter(cfg, ram), nil
	case config.MachineModelSTE:
		return devices.NewSTEShifter(cfg, ram), nil
	default:
		return nil, fmt.Errorf("unsupported machine model %q", cfg.Model)
	}
}

func newModelSTESound(cfg *config.Config, ram *devices.RAM) (*devices.STESound, cpu.Device) {
	if cfg.Model == config.MachineModelSTE {
		sound := devices.NewSTESound(ram, cfg.ClockHz)
		return sound, sound
	}
	return nil, devices.NewAbsentSTESound()
}

func wirePSGPorts(psg *devices.PSG, fdc *devices.FDC, mfp *devices.MFP, printer *devices.PrinterPort) {
	mfp.SetPrinterBusy(printer.Busy())
	psg.SetPortAObserver(func(value byte) {
		// PSG Port A is a shared ST latch: drive select/side for floppy logic
		// plus Centronics strobe on bit 5.
		fdc.SetDriveControl(value)
		printer.SetStrobe(value&0x20 != 0)
	})
	// PSG Port B is the Centronics printer data byte.
	psg.SetPortBObserver(printer.SetData)
}

func newMonsterProbeRegion() *devices.BusErrorRegion {
	return devices.NewBusErrorRegion(
		devices.AddressRange{Start: 0xFFFE00, End: 0xFFFE10},
	)
}

func openBusRegions(romImage []byte) []cpu.Device {
	return []cpu.Device{
		devices.NewOpenBus(devices.AddressRange{Start: secondaryROMAlias + uint32(len(romImage)), End: defaultROMHighAlias}),
		devices.NewOpenBus(devices.AddressRange{Start: ioBase, End: addressSpaceEnd}),
	}
}

// blitterDevice is the blitter, or a bus-error window at its registers when
// opts.noBlitter is set; the bus error is how TOS detects a missing blitter.
func blitterDevice(blitter *devices.Blitter, opts machineOptions) cpu.Device {
	if opts.noBlitter {
		return devices.NewBusErrorRegion(devices.AddressRange{Start: 0xFF8A00, End: 0xFF8A40})
	}
	return blitter
}

// guardIODevices puts every device in the I/O area from $FF8000 behind a
// supervisor guard. Like the GLUE, it answers user-mode accesses there with a
// bus error, the open-bus holes between the registers included.
func guardIODevices(busDevices []cpu.Device) []cpu.Device {
	guarded := make([]cpu.Device, len(busDevices))
	for i, device := range busDevices {
		guarded[i] = device
		if ranged, ok := device.(cpu.AddressRangeDevice); ok {
			if start, _ := ranged.AddressRange(); start >= ioBase {
				guarded[i] = devices.GuardSupervisorOnly(device)
			}
		}
	}
	return guarded
}
