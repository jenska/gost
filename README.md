# GoST - Atari ST Emulator in Go

![GoST logo](assets/media/gost.png)

GoST is an Atari ST emulator in Go built around [`github.com/jenska/m68kemu`](https://github.com/jenska/m68kemu) for Motorola 68000 CPU emulation.

Browser build target: [GoST WebAssembly demo](https://jenska.github.io/gost/)

Latest release notes: [v0.4.1](CHANGELOG.md#v041---2026-11-27)

## Status

Major milestone:

GoST has moved beyond early bring-up and now provides a usable Atari ST desktop baseline:

- The bundled EmuTOS image boots to the GEM desktop in both monochrome and color-monitor modes.
- Real Atari TOS 1.00, 1.02, 1.04, 1.06, 1.62, 2.05, and 2.06 ROMs boot to a fully rendered, interactive desktop (ST and STE models, 512K-4MB).
- The desktop frontend runs in an Ebitengine window with working keyboard, mouse, and audio paths.
- Headless execution, asynchronous PNG frame dumping, CPU/boot tracing, and browser builds are available for development and debugging.
- The machine model now includes RAM, ROM, Shifter, Blitter, MFP, IKBD/ACIA, MIDI/RS232 byte I/O, floppy DMA/FDC, YM2149-backed PSG audio, and basic STE DMA sound.

This is still not a complete Atari ST emulator for broad real-software compatibility yet. The current focus is cleanup, stabilization, and expanding compatibility from the working desktop baseline.

Latest 1000-frame desktop boot:

![Current emulation status](assets/media/gost-status.png)

Current focus:

- Stabilize longer interactive GEM desktop sessions.
- Improve compatibility with more real Atari ST applications and disk images.
- Continue filling hardware behavior gaps where real software exposes them.

Known working software includes 1st Word Plus 2.02 from Atarimania `.stx` floppy images on the 1040STE monochrome profile.

## Features

- Motorola 68000 emulation via [`github.com/jenska/m68kemu`](https://github.com/jenska/m68kemu)
- Atari ST machine model with a 24-bit bus, ROM overlay boot, and 1 MiB RAM default profile
- GEM desktop boot with the bundled EmuTOS ROM, or with real TOS 1.00, 1.02, 1.04, 1.06, 1.62, 2.05, and 2.06 images
- Monochrome and color-monitor boot modes
- MMU memory configuration with ST and STE bank translation, so TOS RAM detection sees the configured 512K-4MB
- Low, medium, and high resolution Shifter framebuffer rendering
- Working desktop input path for keyboard and mouse through IKBD/ACIA
- YM2149-backed PSG sound with live audio playback in the desktop frontend
- Basic STE DMA sound playback in STE model mode
- Atari ST Blitter model that reads sources across the whole bus, so TOS 1.02+ can blit its fonts and icons from ROM
- MFP timer delivery plus GLUE-backed VBL/HBL autovector timing
- Basic MIDI and RS232 byte I/O paths for ACIA/MFP register-level testing
- Optional read-only cartridge ROM mapping at `$FA0000-$FBFFFF`
- Floppy DMA/FDC path with `.st`, `.msa`, `.stx`, `.dim`, and compatible headered `.adi` image support
- Virtual ACSI hard disk (30 MiB default) that enumerates as C: under bundled EmuTOS
- Optional ICD-compatible ACSI real-time clock
- Desktop frontend via Ebitengine
- Headless execution with PNG framebuffer dumping
- Host-side PNG frame/screenshot encoding can run on worker goroutines from immutable framebuffer snapshots
- CPU, boot, and verbose tracing for bring-up and debugging
- WebAssembly build target for browser-based experiments
- Automated Go test coverage for devices, emulator behavior, and frontend integration

## Project Layout

```text
cmd/gost                CLI entrypoint
internal/config         Presets, JSON config loading, and CLI flag parsing
internal/emulator       Machine orchestration and ST bus wiring
internal/devices        Atari ST hardware device models
internal/platform       Host frontend integrations
```

## Requirements

- Go 1.27+

The repository includes a bundled default ROM:

- EmuTOS 1.4 US 256K image
- Source: [official EmuTOS 1.4 release](https://sourceforge.net/projects/emutos/files/emutos/1.4/)
- Upstream license and release readme are mirrored in `internal/assets/EMUTOS-LICENSE.txt` and `internal/assets/EMUTOS-README.txt`

## Running

Start the emulator with the bundled EmuTOS image:

```bash
make run
```

```bash
go run ./cmd/gost
```

The repository ignores `TOS/`, so personal ROM images can be kept there for local testing without adding them to Git. The Makefile also provides convenience targets such as `make headless`, `make run-rom`, `make headless-rom`, `make test`, `make build`, and `make help`.

Boot a real TOS image with `--rom`. STE TOS versions (1.06, 1.62, 2.05, 2.06) need the STE model. On a cold boot TOS 2.05 and 2.06 wait 80-90 seconds for hard disks to spin up (2.05 on a blank screen, 2.06 on its memory-test screen); press any key to skip it. TOS 2.05 also needs a disk in drive A: (`--floppy-a`), otherwise its desktop shows a misleading "output device" alert when it looks for `A:\DESKICON.RSC`.

```bash
go run ./cmd/gost --rom TOS/TOS104GE.IMG --color-monitor
go run ./cmd/gost --model ste --rom TOS/TOS162DE.IMG --color-monitor
go run ./cmd/gost --preset mega-st --model ste --ram-size 4194304 --color-monitor --scale 2 --rom TOS/TOS162DE.IMG
```

| TOS | Model | Status |
| --- | ----- | ------ |
| EmuTOS 1.4 (bundled) | ST, STE | Boots to desktop |
| 1.00 | ST | Boots to desktop |
| 1.02 | ST | Boots to desktop |
| 1.04 | ST | Boots to desktop (color and mono) |
| 1.06 | STE | Boots to desktop |
| 1.62 | STE | Boots to desktop |
| 2.06 | STE | Boots to desktop |
| 2.05 | STE | Boots to desktop (with a disk in drive A:) |

CLI flags can be passed through `ARGS` when using Make targets, or directly after `go run ./cmd/gost`.

JSON config files are also supported. Config keys use the same names as CLI flags without the leading `--`:

```json
{
  "preset": "mega-st",
  "floppy-a": "/path/to/disk-a.msa",
  "floppy-b": "/path/to/disk-b.msa",
  "hd-size-mb": 30,
  "rtc": true,
  "cpu-mhz": 8,
  "cpu-clock-hz": 8000000,
  "color-monitor": false,
  "trace-start": "0xE00000",
  "trace-end": "0xE01000"
}
```

Load order is: preset defaults, then JSON config file, then CLI flags.

### Configuration launcher

Running the desktop build with no arguments (or with `--launcher`) opens a
configuration screen before the ST boots. It lets you:

- pick an Atari ST model preset (520 ST, 1040 STF, 1040 STE, Mega ST 1/2/4, Mega STE)
- choose a colour or monochrome monitor, RAM size, and CPU speed
- toggle fullscreen and set the window scale
- select a TOS ROM, floppy A/B images, and a hard-disk image with native file
  pickers (the hard-disk `New` button opens a save dialog to create a fresh image)
- save the current setup as a named profile and reload it later

Profiles are stored as JSON in `<user config dir>/gost/profiles` (override the
location with the `GOST_CONFIG_DIR` environment variable), using the same schema
as the files in `configs/`. The last configuration used is remembered and
pre-selected the next time the launcher opens. Passing `--config` or any machine
flag boots directly and skips the launcher.

Ready-to-use machine profiles are available in `configs/`:

- `configs/atari-520st-color.json`
- `configs/atari-1040stf-color.json`
- `configs/atari-1040stf-mono.json`
- `configs/atari-1040ste-color.json`
- `configs/atari-1040ste-mono.json`
- `configs/atari-mega-st4-mono.json`
- `configs/atari-mega-ste.json`

Use them with `--config`, for example:

```bash
go run ./cmd/gost --config configs/atari-1040ste-color.json
```

### CLI Flags

- `--config <path>`: optional JSON config file loaded before CLI overrides
- `--launcher`: open the desktop configuration launcher before boot (implied when no other arguments are given)
- `--preset <name>`: machine preset: `default` (1040 STF, monochrome), `520st`, `1040stf`, `1040ste`, `megast1`, `megast2`, `megast4`, or `megaste`; the older names `st`, `stf`, and `mega-st` map to `520st`, `1040stf`, and `megast2`
- `--model <name>`: hardware model, currently `st` or `ste`
- `--rom <path>`: path to the TOS ROM image; bundled EmuTOS is used when omitted
- `--cartridge <path>`: optional cartridge ROM image mapped read-only at `$FA0000-$FBFFFF` (up to 128 KiB)
- `--floppy-a <path>`: optional floppy disk image for drive A (`.st`, `.msa`, `.stx`, `.dim`, or compatible headered `.adi`)
- `--floppy-b <path>`: optional floppy disk image for drive B (`.st`, `.msa`, `.stx`, `.dim`, or compatible headered `.adi`)
- `--hd-size-mb <n>`: virtual ACSI hard disk size in MiB (default `30`, set `0` to disable)
- `--hd-image <path>`: optional persistent ACSI hard disk image file; raw sector images and `.hdi` containers are supported
- `--rtc`: enable the optional ICD-compatible ACSI real-time clock
- `--mega-rtc`: enable the RP5C15 real-time clock built into the Mega ST and Mega STE (set by the Mega presets)
- `--fast-floppy`: complete floppy commands instantly instead of at real drive speed (motor spin-up, seeks and rotation)
- `--ram-size <bytes>`: emulated RAM size in bytes
- `--clock-hz <n>`: base machine clock frequency in Hz
- `--cpu-mhz <n>`: CPU frequency in MHz; changes CPU speed without changing other hardware timing
- `--cpu-clock-hz <n>`: CPU frequency in Hz; equivalent to `--cpu-mhz` but avoids decimal conversion
- `--frame-hz <n>`: display and VBL refresh rate in Hz; frame timing is derived from `clock-hz / frame-hz`
- `--color-monitor`: emulate an Atari color monitor instead of monochrome
- `--midres-y-scale <n>`: scale medium-resolution display height on host output (`1` = off)
- `--scale <n>`: window scale factor
- `--fullscreen`: start fullscreen
- `--headless`: run without opening a window
- `--frames <n>`: number of frames to run in headless mode
- `--trace <mode>`: enable tracing, currently `cpu`, `cpu-verbose`, `boot`, `boot-verbose`, `shifter`, or `shifter-verbose`
- `--trace-start <addr>`: first PC included in `boot` and `boot-verbose` traces
- `--trace-end <addr>`: last PC included in `boot` and `boot-verbose` traces
- `--dump-frame <path>`: write the last rendered framebuffer to a PNG file; encoding uses the same snapshot-safe frame dump path that can queue multiple PNG jobs in parallel from host-side tooling

During desktop execution, press `F12` to open the GoST configuration panel as a HUD over the running ST screen — opening it never resizes or rescales the emulated display; if the panel is taller than the current ST resolution, scroll with the mouse wheel to reach the rest of it. It exposes the same settings as the launcher (model preset, monitor, RAM, CPU, ROM, floppy A/B, hard disk, RTC, fullscreen, scale) plus profile save/load. `Apply & Reboot` rebuilds the machine and cold-boots the emulated ST with the new settings; `Browse` opens the native file selector where supported, with manual path entry available on every build.

Save states freeze the running ST and let you continue from that exact moment later: `F11` saves to the quick slot and `Shift+F11` loads it, and the `Save States` page of the `F12` panel saves and loads named states. A state holds the CPU, RAM, every chip and the disks in the floppy drives, stored under `<user config dir>/gost/states`. It loads only into the same machine setup (model, RAM, TOS ROM, monitor, clocks). The hard disk's contents are not part of a state.

## WebAssembly

GoST compiles to `GOOS=js GOARCH=wasm`, and the bundled EmuTOS image lets the browser build boot without a separate ROM download step.

Build the browser demo assets into `wasm/`:

```bash
make wasm
```

Serve the generated files locally:

```bash
python3 -m http.server --directory wasm 8000
```

Then open [http://localhost:8000](http://localhost:8000).

The repository also includes a GitHub Pages workflow at [`./.github/workflows/pages.yml`](./.github/workflows/pages.yml).

Current browser-build limitations:

- The browser build always boots the bundled EmuTOS image.
- CLI paths such as `--rom`, `--floppy-a`, `--floppy-b`, `--hd-size-mb`, `--hd-image`, and `--dump-frame` remain desktop/headless features unless a browser-side file picker is added later.
- The generated `.wasm` binary must be served over HTTP; opening `wasm/index.html` directly from disk will not work.

## Development

Run tests:

```bash
make test
```

```bash
go test ./...
```

Real TOS regression tests boot every supported TOS image found in the git-ignored `TOS/` folder (or `$GOST_TOS_DIR`) in color and mono, check that the GEM desktop is drawn, open the About dialog, and require blitter and software rendering of it to match pixel for pixel. Images are identified by the version in their ROM header, so any file name works; without images the tests are skipped. They add about 30 seconds and are skipped with `-short`:

```bash
go test ./internal/emulator -run TestRealTOSBootsToDesktop -v
```

Debug-oriented emulator probes are kept behind a build tag so the default suite stays fast:

```bash
go test -tags debugtests ./internal/emulator
```

Build everything:

```bash
make build
```

```bash
go build ./...
```

See available targets:

```bash
make help
```

## Concurrency Notes

At this stage, the emulator core is intentionally single-threaded. The CPU, bus, memory map, device advancement, and interrupt dispatch currently run in a deterministic lockstep loop. That makes bring-up, debugging, and test behavior much easier to reason about while the hardware models are still incomplete.

Using goroutines "wherever possible" is not recommended in the emulation core. For an emulator, broad concurrency tends to introduce races, lock contention, and timing bugs before correctness is established. Current concurrency is kept at phase boundaries and host-side pipelines where immutable snapshots or queues make ownership explicit.

### Recommended Near-Term Approach

- Keep the emulation core single-threaded.
- Prefer goroutines only at host-side boundaries such as async file loading, trace/log streaming, debugger tooling, audio buffering, or frame/screenshot/video export.
- If concurrency is introduced in the machine layer, prefer a single emulation goroutine that owns all `Machine` state and accepts input/events through channels.

### Host-Side Export Guidance

Frame dumping and screenshot-style export are safe concurrency boundaries after a frame has completed. The emulator captures an RGBA framebuffer snapshot, then worker goroutines can encode PNG output without touching live RAM, shifter registers, or the active framebuffer. The same model should be used for future video encoding: queue immutable frame snapshots to an encoder pipeline and keep all codec work outside the emulation step.

### Shifter Guidance

The shifter render path now parallelizes scanline conversion within the frame boundary while keeping emulation-side state single-threaded. Register/RAM sampling remains deterministic; worker goroutines operate on prepared line state and write disjoint framebuffer ranges. Host export still uses copied framebuffer snapshots rather than the live back buffer.

## Current Implementation Notes

- The CPU core is provided by `m68kemu`; this repo does not implement its own 68000.
- If no ROM path is passed, `cmd/gost` boots the bundled EmuTOS image by default.
- The machine runs with an 8 MHz default clock and 50 Hz frame cadence.
- The video path renders from RAM-backed bitplanes into an RGBA framebuffer for the host frontend, with host-side PNG export queued from immutable framebuffer snapshots.
- Interrupts are routed into the CPU through the machine layer.
- The floppy controller now covers WD1772 command groups (type I/II/III/IV) over sector images, including seek/step commands, sector and track DMA reads/writes, and read-address support.
- Pasti `.stx` files are decoded into GoST's current sector-image model when they contain normal 512-byte sectors. STX-specific protection metadata such as fuzzy bits, timing records, duplicate sector IDs, non-512-byte sectors, and exact track-image behavior is not fully emulated yet.
- 1st Word Plus 2.02 has been verified from Atarimania `.stx` disk images with drive A/B mounted under the 1040STE monochrome profile.
- A virtual ACSI hard disk is attached by default with 30 MiB capacity.
- Use `--hd-image` to persist hard-disk contents across emulator restarts; `.hdi` files are stored with an Anex86-compatible header.
- Use `--rtc` to attach the ICD-compatible ACSI real-time clock backed by the host system clock.
- On the STE model, an MMU bank configured larger than the installed RAM repeats modulo its real size; the ST model keeps the STF row/column aliasing. This is what lets STE TOS detect 512K-bank memory.
- A TOS image that is exactly one byte short of 192, 256, or 512 KiB is loaded with a warning: such dumps are usually truncated, and the missing last byte can hold a pointer TOS needs (a 196,607-byte TOS 1.02 image loses its desktop start address and crashes).
- STE MICROWIRE writes complete like a real transfer (the data register clears), but the LMC1992 volume/tone mixer is not emulated.

## Known Gaps

- An empty floppy drive fails reads immediately instead of timing out like real hardware, so TOS gets the wrong error code (visible as TOS 2.05's "output device" alert without a disk in A:)
- Cycle-exact GLUE/shifter timing is still incomplete
- Shifter timing and register coverage are partial
- IKBD protocol coverage is incomplete
- Host MIDI backend/timing and copy-protected disk format support are still missing

## Next Steps

- Emulate empty floppy drives realistically (TOS timeout and "drive not ready" error)
- Improve cycle-exact shifter/GLUE behavior for broader software compatibility
- Expand MFP coverage and timing accuracy
- Flesh out IKBD and ACIA behavior to match TOS expectations
- Improve ACSI hard-disk command coverage and real-software compatibility
- Build debugger and trace tooling around the existing machine core
