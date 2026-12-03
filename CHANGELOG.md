# Changelog

## Unreleased

### Added

- Save states. `Machine.SaveState` / `Machine.LoadState` freeze the ST at the
  end of a frame and continue from there cycle for cycle: the CPU through
  m68kemu's `CPU.SaveState` (registers, prefetch queue, halted state), RAM,
  the memory configuration, shifter, GLUE, blitter, MFP, ACIA with IKBD and
  MIDI, DMA/WD1772 with the floppy disks, ACSI and ICD clock, YM2149, STE
  sound, Mega RTC and the ports. A state is refused with `ErrStateMismatch`
  by a machine built differently (model, RAM, ROM, cartridge, monitor,
  clocks, clock chips, blitter, hard disk size), and a failed load leaves
  the machine untouched. The hard disk's contents stay in its image file and
  are not part of a state. The YM2149 is saved whole through ym2149's own
  save states, counters, noise and envelope position included, so a note
  playing while the state was saved carries on where it was.
  In the desktop app `F11` quick-saves, `Shift+F11` quick-loads, and the F12
  panel has a "Save States" page for named states under
  `<user config dir>/gost/states`.

- User-mode protection as the ST's GLUE does it: the CPU's function code now
  reaches the bus (m68kemu `FunctionCodeDevice`), and a user-mode access to
  the vectors and system variables at `$000000-$0007FF` or anywhere in the
  I/O area from `$FF8000` takes a bus error. Supervisor code, blitter and DMA
  accesses and host tools pass as before. `devices.SupervisorOnly` guards a
  device; `devices.LowMemory` serves the guarded low memory from the boot ROM
  overlay or RAM.
- `Machine.Halted`. A double bus fault now halts the 68000 and the ST hangs
  with it, as on real hardware: video, timers and sound keep running and a
  reset (`F12` reboot) brings the machine back. Before, the fault ended the
  desktop session with an error. Headless runs report the halt in their
  summary line.

### Dependencies

- `github.com/jenska/m68kemu` v1.9.0 → v1.10.0. Besides function codes and the
  halted state used above, the 68000 core now runs trace mode (T1, vector 9)
  and models the prefetch queue, so code that writes the next instruction
  runs the old one, as on a real ST. `github.com/jenska/ym2149` v1.3.0 →
  v1.4.0, which adds the chip save states used above

## v0.4.1 - 2026-11-27

### Added

- `--fast-floppy` (config key `fast-floppy`, "Floppy" in the configuration
  panel) completes floppy commands instantly instead of at real WD1772 speed.
  It applies live from the `F12` panel without rebooting the ST.

- Mega ST / Mega STE built-in real-time clock: the Ricoh RP5C15 at
  `$FFFC21-$FFFC3F`, backed by the host clock and settable from TOS. The Mega
  presets enable it; `--mega-rtc` (config key `mega-rtc`) turns it on for any
  machine. The ICD ACSI clock (`--rtc`) is unchanged.

- Desktop configuration launcher: a bare `go run ./cmd/gost` (or `--launcher`)
  now opens a full configuration screen before boot. It offers Atari ST model
  presets (520 ST, 1040 STF, 1040 STE, Mega ST 1/2/4, Mega STE), colour/monochrome
  monitor, RAM size, CPU speed, TOS ROM, floppy A/B, and a hard-disk image with
  native file pickers (including a save dialog to create a new image), plus a
  fullscreen checkbox and a window-scale slider. The same panel is reachable
  in-session via `F12`; applying machine changes there cold-reboots the emulated
  ST while floppy mount/eject and the display settings apply live. `F12` renders
  as a HUD over the running screen rather than resizing it: the ST picture never
  rescales or repositions when the panel opens, and the panel scrolls (mouse
  wheel) if it is taller or wider than the current ST resolution.
- Named configuration profiles saved locally as JSON under
  `<user config dir>/gost/profiles`, with Save / Load / Delete in the panel. The
  last configuration used is remembered and pre-selected the next time the
  launcher opens (`GOST_CONFIG_DIR` overrides the storage location).
- `config.MachinePresets` catalogue and `emulator.BuildMachine` / `emulator.Session`,
  the single machine-assembly path now shared by `cmd/gost` and the UI reboot.
- Generic `host.OpenFile` / `host.SaveFile` native file dialogs (macOS), replacing
  the floppy-only selector. They are driven through AppleScript (`osascript`)
  rather than a CGo `NSOpenPanel`, so the picker can be opened safely from the
  Ebiten game loop without a main-thread AppKit call.

### Changed

- The shifter now follows the video counter the way real hardware does. A write
  to the screen base (`$FF8201/03`, and `$FF820D` on the STE) shows from the
  next frame instead of the following scanline, because the counter is only
  reloaded from the base between frames. On the STE the video counter
  (`$FF8205/07/09`) is writable mid-frame, so writing it in an HBL or Timer B
  handler splits the screen from the next line on. Reading the counter returns
  the live raster position, and `$FF8209` is now readable on the ST as well.
  The displayed lines sit on the same raster as HBL and Timer B, and a line
  takes the palette and registers written before its fetch starts, so Timer B
  raster effects land on the line they target instead of one line late.
- Shifter register accesses take effect at the CPU cycle they happen on rather
  than at the end of the up-to-512-cycle step the machine runs the CPU in. A
  palette write made while a line is shown changes the colour from that pixel
  on, so pictures that rewrite the palette along each line (Spectrum 512 style)
  display. An STE line offset (`$FF820F`) written during a line's fetch applies
  at that line's end.
- MFP Timer B in event-count mode now counts at the end of each displayed
  line's display period, as on real hardware, instead of at the line boundary.
- With STE horizontal scrolling on (`$FF8265` non-zero), the shifter fetches
  one extra word per bitplane each line (8, 4 or 2 bytes in low, medium and
  high resolution), as the hardware does, so scrolled lines advance the video
  counter correctly. High-resolution scrolling is now drawn too.

- `--preset` and the `preset` config key now take the launcher's machine IDs
  (`520st`, `1040stf`, `1040ste`, `megast1`, `megast2`, `megast4`, `megaste`);
  there is a single preset catalogue instead of two. The default machine is a
  1040 STF on a monochrome monitor. The old names keep working: `stf` and
  `mega-st` load the same settings as before (Mega ST 2 now also gets its
  built-in clock), while `st` now loads the 520 ST with a colour monitor
  instead of a monochrome one. Saved profiles no longer store a preset name.

- Fetches and TOS-vector reads from the boot ROM now bypass the bus: each ROM
  alias is a `devices.ROMMirror`, an `m68kemu` `MemoryDevice`, cutting an
  EmuTOS boot benchmark by ~8%. Wait-state accounting is unchanged, so cycle
  counts, register state, and the debug-trace suite are byte-for-byte identical
  to the bus path; the `noFastMemory` machine option forces ROM accesses back
  through the bus.
- ST RAM is read and written directly by the CPU too, whenever the MMU maps it
  one to one (after cold reset and once TOS has sized memory). A bank change
  remaps the bus; during TOS's memory probe every access still goes through the
  MMU translation. The `$700000` high RAM mirror is its own bus device.
- Every bus device now has an address range, so the order on the bus decides
  which device answers an address. `OpenBus`, `BusErrorRegion` and
  `FixedValueRegion` take a single range; the open-bus holes are two devices.
- `EnableTrace` installs CPU observation callbacks through the single
  `m68kemu` `SetHooks` call instead of separate setters.
- `Machine.RequestInterrupt` and `devices.Interrupt.Vector` now take a plain
  `uint8` vector; pass `cpu.AutoVector` / `devices.AutoVector` (zero) to
  auto-vector, replacing the previous `*uint8`.
- The single-range peripherals (ACIA, GLUE, MFP, PSG, FDC, Blitter, STE sound,
  cartridge ROM) expose `AddressRange()` and drop their `Contains` boilerplate;
  the bus page-maps them instead of scanning.
- Machine construction now builds the CPU with `m68kemu` `WithDeferredReset` and
  runs `Machine.Reset` once before returning, making it the single reset path.
- `EnableTrace` disassembly comes from `m68kemu`'s `TraceInfo.Mnemonic` instead
  of a direct `m68kdasm` decode; output is unchanged.
- Device interrupts now reach the CPU as a single level-sensitive `m68kemu`
  `IRQSource` (`machineIRQ` over GLUE/MFP/FDC) that the core samples each
  instruction, replacing the machine's hand-rolled `dispatchInterrupts` drain
  loop and `maskedAutovectorPulse` SR inspection. GLUE now drives a held HBL/VBL
  autovector line instead of queuing pulses, so a blank interrupt the CPU is
  masking is taken shortly after the mask clears rather than dropped outright.
- Internal cleanup, no behaviour change: PAL/NTSC raster constants moved to
  `config.Config.Video()`; GLUE dropped its unused system-control register (now
  a shared `devices.ScratchRegion` at `$FF8006`) and is no longer bus-mapped;
  `DrainInterrupts` removed in favour of `PendingIRQ`/`AckIRQ`; the JSON config
  loader is table-driven; the unused `Machine.cartridge` field is gone.

### Fixed

- The real-TOS regression suite no longer depends on the host clock. TOS 2.05
  in colour hung on a white screen when the suite started in the last ~8
  seconds of a minute: the time of day TOS reads from the IKBD at boot shifts
  the cycle phase of the rest of the boot, and at those phases TOS 2.05's IKBD
  byte writer lost a race in its Timer C delay loop (the timer reloads between
  its guard read and its sample of `$FFFA23`, so it waits for a value above
  `$C0` forever). The IKBD and MFP behave as the hardware does; the suite now
  pins the IKBD clock to a fixed start that advances with emulated cycles
  (`IKBD.SetEmulatedClock`, `ACIA.SetIKBDEmulatedClock`).
- The CPU ran 16-34% faster than a real 8 MHz ST: `RunCycles` finishes the
  current instruction past its budget, and that overshoot was never charged
  back, so the CPU gained part of an instruction on every device quantum. The
  overshoot is now owed and deducted from the next budget, locking the CPU to
  the machine clock.
- A monochrome monitor now runs at the SM124's fixed ~71 Hz with 501 scanlines
  (400 visible) instead of the 50 Hz colour raster. VBL, HBL, Timer B event
  counting and the host frame rate follow it; `frame-hz` applies to colour only.
- IKBD and MIDI bytes now take their wire time (1.28 ms at 7812.5 baud, 320 µs
  at 31250 baud) instead of arriving on the next device tick.
- Floppy commands now take WD1772 time on a drive with media: motor spin-up
  (6 index pulses) and motor-off after 10 idle revolutions, step rate and head
  settle, rotational latency to the sector at 300 rpm and 32 µs per byte, and
  5 revolutions before Record Not Found. Status stays busy and the interrupt
  is held until the command completes.
- CPU bus timing now matches a real STF. Every bus access used to pay 4 extra
  wait cycles on top of the 68000's own bus cycle (ROM 8, MFP 8, DMA/FDC 12),
  so code ran at roughly half speed: TOS 1.02's floppy timeout took 3.7 s
  instead of about 1.7 s, and booting without a disk took 61 s instead of 30 s.
  RAM and ROM are now zero-wait, and I/O registers add the delays measured on
  an STF (MFP, YM2149 and DMA/FDC 4 cycles, ACIA 6). The shifter RAM
  contention model is gone: the ST interleaves CPU and video accesses, so video
  DMA does not stall the CPU. The shifter trace no longer reports `waits=`.
- CPU instruction timing follows the MC68000 tables (m68kemu v1.6.0): long
  memory operands, read-modify-write instructions, `LEA`/`JMP`/`JSR`, `MOVEM`,
  taken and untaken branches, `DBcc` and `MULU`/`MULS`/`DIVU`/`DIVS` used to be
  off by 2-12 cycles or fixed at their maxima. Each instruction is now also
  rounded up to the ST's 4-cycle bus slots.

- The boot-ROM fast-memory window is now installed on the normal construction
  path. It was only wired into `Machine.Reset`, which the desktop and headless
  runners never call, so the shipped binary never actually used it.

### Dependencies

- `github.com/jenska/m68kemu` v1.7.0 → v1.9.0 (MC68030/MC68040 MMUs, the
  MC68040 and its FPU, CALLM/RTM). Its breaking changes (the memory-mapped FPU
  interface moved to `fpu/cir`, `FPU.Coprocessor` returns `*fpu.Coprocessor`,
  the `Version` constant is gone) do not touch the 68000 core GoST uses, so no
  code changed. `github.com/jenska/m68kdasm` v1.4.1 → v1.4.2,
  `github.com/hajimehoshi/ebiten/v2` v2.10.4 → v2.10.6,
  `github.com/ebitengine/purego` v0.11.1 → v0.11.3, `golang.org/x/image`
  v0.46.0 → v0.48.0 and the indirect `golang.org/x` modules

- `github.com/jenska/m68kemu` v1.6.2 → v1.7.0: `NewCPU` returns `*CPU`;
  `SetFastMemory`/`FastRegion` gave way to `MemoryDevice` plus `Bus.Remap`, and
  the separate tracer setters to `SetHooks`. `github.com/jenska/ym2149`
  v1.1.0 → v1.3.0, `github.com/jenska/m68kdasm` v1.4.0 → v1.4.1

- `github.com/jenska/m68kemu` v1.6.0 → v1.6.1: `MOVEP` had its size and
  direction swapped (TOS and games use it for the MFP and video registers),
  and opcode words the 68000 does not have now raise the illegal-instruction
  exception instead of executing

- `github.com/jenska/m68kemu` v1.5.2 → v1.6.0 (MC68000 instruction timing,
  `WithCycleRounding`, scheduler kept in step with exception cycles)

- `github.com/jenska/m68kemu` updated to v1.5.0 for the `WithDeferredReset`,
  `SetHooks`/`Hooks`, and `SetFastMemory` APIs, a polished public surface
  (plain-value `RequestInterrupt`, `*Bus` on `NewCPU`, fewer exported
  internals), and optional `Device.Contains`.
- `github.com/jenska/m68kdasm` is no longer a direct dependency; `m68kemu`
  still pulls it in for disassembly.

## v0.4.0 - 2026-09-04

### Added

- Added the first GUI support for runtime floppy mounting: press `F12` during desktop execution to open an overlay with drive A/B path fields plus `Browse`, `Mount`, and `Eject` controls. `Browse` opens the native file selector on macOS and falls back to manual path entry on every other build; mounting accepts the same disk image formats as `--floppy-a` / `--floppy-b`.
- Added `FDC` / `Machine` disk-eject APIs (`EjectDiskFromDrive`, `EjectFloppy`) and an Ebiten host-command queue that applies mount/eject/browse requests on the game-loop thread, reporting failures on a status line instead of aborting.
- Documented 1st Word Plus 2.02 as working from local Atarimania `.stx` floppy images on the 1040STE monochrome profile.
- Added an optional local smoke test for booting with the 1st Word Plus 2.02 `.stx` disk pair mounted.

### Changed

- Raised the minimum Go version to 1.27.
- Updated the CPU dependency to `github.com/jenska/m68kemu v1.4.0` (tagged release) and refreshed `m68kdasm`, `ym2149`, Ebitengine, and `golang.org/x/*` to their current versions.
- Simplified the new floppy-mount code: removed dead code and redundant guards, collapsed the panel colour indirection into `color.NRGBA`, and merged the duplicated path-refresh paths.

### Notes

- This remains a development release. Real TOS compatibility, exact MMU behavior, copy-protected disk formats, and full IKBD/MIDI coverage are still incomplete.

## v0.3.0 - 2026-06-13

### Added

- Added basic STE DMA sound support for STE model mode.
- Added basic printer port support.
- Added optional ICD-compatible ACSI real-time clock support.
- Added persistent ACSI hard-disk image support with raw-sector and Anex86-compatible `.hdi` handling.
- Added asynchronous PNG frame dumping from immutable framebuffer snapshots.
- Added browser demo layout and input handling updates after moving browser assets to `wasm/`.

### Changed

- Parallelized Shifter scanline rendering while keeping emulation state ownership single-threaded.
- Optimized Blitter hot paths and audio mixing/host audio queue behavior.
- Improved MFP UART timing, GLUE/VBL/HBL interrupt timing, and Shifter contention behavior.
- Updated the CPU dependency to `github.com/jenska/m68kemu v1.3.0`.
- Modernized the codebase for Go 1.26 language features, including range-over-int and built-in `min`/`max`.
- Condensed and updated README documentation for CLI usage, device coverage, and concurrency boundaries.

### Fixed

- Fixed real-time clock behavior and TOS boot/runtime issues exposed during desktop bring-up.
- Improved mouse handling in the Ebitengine and WebAssembly frontends.
- Cleaned up loop and bounds-check patterns across emulator and device code.

### Notes

- This remains a development release focused on the usable GEM desktop baseline, host-side performance, and broader device coverage.
- Real TOS compatibility, exact MMU behavior, copy-protected disk formats, and full IKBD/MIDI coverage are still incomplete.
