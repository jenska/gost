package devices

import (
	"encoding/gob"
	"fmt"
	"time"
)

// Save states. Every device with state the guest can observe implements
// Stateful: SaveState writes that state to a gob stream and LoadState reads
// it back. The machine calls them in a fixed order between frames, so the
// per-frame working state of the shifter (line states, palette events) is not
// part of it. Configuration, wiring (callbacks, the RAM a device DMAs into)
// and host-side caches stay as the device was built.
//
// A device's LoadState decodes the whole record before it changes anything,
// so a failed decode leaves that device as it was. The machine makes the whole
// load atomic by restoring a backup when a later device fails.
type Stateful interface {
	SaveState(*gob.Encoder) error
	LoadState(*gob.Decoder) error
}

// decodeState reads one record of type T, naming the device in errors.
func decodeState[T any](d *gob.Decoder, device string) (T, error) {
	var s T
	if err := d.Decode(&s); err != nil {
		return s, fmt.Errorf("%s state: %w", device, err)
	}
	return s, nil
}

// --- RAM and memory configuration ---

type ramState struct{ Data []byte }

func (r *RAM) SaveState(e *gob.Encoder) error { return e.Encode(ramState{Data: r.data}) }

func (r *RAM) LoadState(d *gob.Decoder) error {
	s, err := decodeState[ramState](d, "RAM")
	if err != nil {
		return err
	}
	if len(s.Data) != len(r.data) {
		return fmt.Errorf("RAM state: %d bytes, the machine has %d", len(s.Data), len(r.data))
	}
	copy(r.data, s.Data)
	return nil
}

type overlayState struct{ Enabled bool }

func (o *OverlayROM) SaveState(e *gob.Encoder) error {
	return e.Encode(overlayState{Enabled: o.enabled})
}

func (o *OverlayROM) LoadState(d *gob.Decoder) error {
	s, err := decodeState[overlayState](d, "ROM overlay")
	if err != nil {
		return err
	}
	o.enabled = s.Enabled
	return nil
}

type memoryConfigState struct {
	Value        byte
	MMUBank0Size uint32
	MMUBank1Size uint32
}

func (m *MemoryConfig) SaveState(e *gob.Encoder) error {
	return e.Encode(memoryConfigState{Value: m.value, MMUBank0Size: m.mmuBank0Size, MMUBank1Size: m.mmuBank1Size})
}

// LoadState restores the bank configuration and lets the bus remap RAM.
func (m *MemoryConfig) LoadState(d *gob.Decoder) error {
	s, err := decodeState[memoryConfigState](d, "memory configuration")
	if err != nil {
		return err
	}
	m.value, m.mmuBank0Size, m.mmuBank1Size = s.Value, s.MMUBank0Size, s.MMUBank1Size
	if m.onLayoutChange != nil {
		m.onLayoutChange()
	}
	return nil
}

type scratchState struct{ Value uint16 }

func (r *ScratchRegion) SaveState(e *gob.Encoder) error { return e.Encode(scratchState{r.value}) }

func (r *ScratchRegion) LoadState(d *gob.Decoder) error {
	s, err := decodeState[scratchState](d, "scratch register")
	if err != nil {
		return err
	}
	r.value = s.Value
	return nil
}

// --- Video ---

type shifterState struct {
	BaseHigh, BaseMid, BaseLow byte
	LineOffset, FineScroll     byte
	SyncMode, Resolution       byte
	Palette                    [paletteRegisterCt]uint16
	VideoCounter               uint32
	FrameResolution            byte
	FrameHasBlank              bool
	Width, Height              int
	Framebuffer                []byte
	DisplayBuffer              []byte
	DisplayWidth               int
	DisplayHeight              int
	DisplayOffsetX             int
	DisplayOffsetY             int
	DisplayViewportW           int
	DisplayViewportH           int
}

// SaveState saves the shifter between frames: its registers, the video
// counter and the last picture, which the host keeps showing until the next
// frame is rendered.
func (s *Shifter) SaveState(e *gob.Encoder) error {
	if s.frameActive {
		return fmt.Errorf("shifter state: a frame is in progress")
	}
	return e.Encode(shifterState{
		BaseHigh: s.baseHigh, BaseMid: s.baseMid, BaseLow: s.baseLow,
		LineOffset: s.lineOffset, FineScroll: s.fineScroll,
		SyncMode: s.syncMode, Resolution: s.resolution,
		Palette:          s.palette,
		VideoCounter:     s.videoCounter,
		FrameResolution:  s.frameResolution,
		FrameHasBlank:    s.frameHasBlank,
		Width:            s.width,
		Height:           s.height,
		Framebuffer:      s.framebuffer,
		DisplayBuffer:    s.displayBuffer,
		DisplayWidth:     s.displayWidth,
		DisplayHeight:    s.displayHeight,
		DisplayOffsetX:   s.displayOffsetX,
		DisplayOffsetY:   s.displayOffsetY,
		DisplayViewportW: s.displayViewportW,
		DisplayViewportH: s.displayViewportH,
	})
}

func (s *Shifter) LoadState(d *gob.Decoder) error {
	st, err := decodeState[shifterState](d, "shifter")
	if err != nil {
		return err
	}
	if len(st.Framebuffer) != st.Width*st.Height*4 {
		return fmt.Errorf("shifter state: %d framebuffer bytes for %dx%d", len(st.Framebuffer), st.Width, st.Height)
	}
	s.baseHigh, s.baseMid, s.baseLow = st.BaseHigh, st.BaseMid, st.BaseLow
	s.lineOffset, s.fineScroll = st.LineOffset, st.FineScroll
	s.syncMode, s.resolution = st.SyncMode, st.Resolution
	s.palette = st.Palette
	s.videoCounter = st.VideoCounter
	s.frameResolution = st.FrameResolution
	s.frameHasBlank = st.FrameHasBlank
	s.width, s.height = st.Width, st.Height
	s.framebuffer = st.Framebuffer
	s.displayBuffer = st.DisplayBuffer
	s.displayWidth, s.displayHeight = st.DisplayWidth, st.DisplayHeight
	s.displayOffsetX, s.displayOffsetY = st.DisplayOffsetX, st.DisplayOffsetY
	s.displayViewportW, s.displayViewportH = st.DisplayViewportW, st.DisplayViewportH
	s.frameActive = false
	s.frameCyclePos, s.scheduledPos = 0, 0
	s.paletteEvents = s.paletteEvents[:0]
	s.lastRendered = 0
	return nil
}

type glueState struct {
	CycleInFrame uint64
	NextLine     uint64
	LineLevel    uint8
}

func (g *GLUE) SaveState(e *gob.Encoder) error {
	return e.Encode(glueState{CycleInFrame: g.cycleInFrame, NextLine: g.nextLine, LineLevel: g.lineLevel})
}

func (g *GLUE) LoadState(d *gob.Decoder) error {
	s, err := decodeState[glueState](d, "GLUE")
	if err != nil {
		return err
	}
	g.cycleInFrame, g.nextLine, g.lineLevel = s.CycleInFrame, s.NextLine, s.LineLevel
	return nil
}

type blitterState struct{ Regs [blitterSize]byte }

func (b *Blitter) SaveState(e *gob.Encoder) error { return e.Encode(blitterState{b.regs}) }

func (b *Blitter) LoadState(d *gob.Decoder) error {
	s, err := decodeState[blitterState](d, "blitter")
	if err != nil {
		return err
	}
	b.regs = s.Regs
	return nil
}

// --- MFP ---

type mfpTimerState struct {
	DataReg   uint32
	Control   byte
	Counter   uint64
	Prescaler uint64
	Enabled   bool
}

type mfpState struct {
	Registers          [mfpSize]byte
	VectorBase         uint8
	SoftwareEOI        bool
	InFlight           [16]bool
	AckChannel         int
	ACIAIRQActive      bool
	PrinterBusy        bool
	FDCIRQActive       bool
	GPIPInput          byte
	Timers             [4]mfpTimerState
	SerialRx           byte
	SerialRxReady      bool
	SerialRxActive     bool
	SerialRxByte       byte
	SerialRxCycles     uint64
	SerialTxActive     bool
	SerialTxByte       byte
	SerialTxCycles     uint64
	ClockRemainder     uint64
	EventCountTiming   VideoTiming
	EventCountCycle    uint64
	EventCountNextLine uint64
}

func (m *MFP) SaveState(e *gob.Encoder) error {
	s := mfpState{
		Registers: m.registers, VectorBase: m.vectorBase, SoftwareEOI: m.softwareEOI,
		InFlight: m.inFlight, AckChannel: m.ackChannel,
		ACIAIRQActive: m.aciaIRQActive, PrinterBusy: m.printerBusy, FDCIRQActive: m.fdcIRQActive,
		GPIPInput: m.gpipInput,
		SerialRx:  m.serialRx, SerialRxReady: m.serialRxReady, SerialRxActive: m.serialRxActive,
		SerialRxByte: m.serialRxByte, SerialRxCycles: m.serialRxCycles,
		SerialTxActive: m.serialTxActive, SerialTxByte: m.serialTxByte, SerialTxCycles: m.serialTxCycles,
		ClockRemainder:     m.clockRemainder,
		EventCountTiming:   m.eventCountTiming,
		EventCountCycle:    m.eventCountCycle,
		EventCountNextLine: m.eventCountNextLine,
	}
	for i, t := range m.timers {
		s.Timers[i] = mfpTimerState{DataReg: t.dataReg, Control: t.control, Counter: t.counter, Prescaler: t.prescaler, Enabled: t.enabled}
	}
	return e.Encode(s)
}

func (m *MFP) LoadState(d *gob.Decoder) error {
	s, err := decodeState[mfpState](d, "MFP")
	if err != nil {
		return err
	}
	m.registers, m.vectorBase, m.softwareEOI = s.Registers, s.VectorBase, s.SoftwareEOI
	m.inFlight, m.ackChannel = s.InFlight, s.AckChannel
	m.aciaIRQActive, m.printerBusy, m.fdcIRQActive = s.ACIAIRQActive, s.PrinterBusy, s.FDCIRQActive
	m.gpipInput = s.GPIPInput
	for i, t := range s.Timers {
		m.timers[i].dataReg, m.timers[i].control = t.DataReg, t.Control
		m.timers[i].counter, m.timers[i].prescaler, m.timers[i].enabled = t.Counter, t.Prescaler, t.Enabled
	}
	m.serialRx, m.serialRxReady, m.serialRxActive = s.SerialRx, s.SerialRxReady, s.SerialRxActive
	m.serialRxByte, m.serialRxCycles = s.SerialRxByte, s.SerialRxCycles
	m.serialTxActive, m.serialTxByte, m.serialTxCycles = s.SerialTxActive, s.SerialTxByte, s.SerialTxCycles
	m.clockRemainder = s.ClockRemainder
	m.eventCountTiming, m.eventCountCycle, m.eventCountNextLine = s.EventCountTiming, s.EventCountCycle, s.EventCountNextLine
	return nil
}

// --- ACIA, IKBD and MIDI ---

type aciaState struct {
	Control       [aciaChannelCt]byte
	Status        [aciaChannelCt]byte
	Data          [aciaChannelCt]byte
	RxLoaded      [aciaChannelCt]bool
	RxShift       [aciaChannelCt]byte
	RxShifting    [aciaChannelCt]bool
	RxShiftCycles [aciaChannelCt]uint64
	IKBD          *ikbdState
	MIDI          *midiState
}

type ikbdState struct {
	Queue            []byte
	Command          [7]byte
	CommandAt        int
	Remaining        int
	MouseDisabled    bool
	OutputPaused     bool
	InvertMouseY     bool
	LastMouseButtons byte
	MouseMode        byte
	AbsX, AbsY       uint16
	AbsMaxX, AbsMaxY uint16
	AbsScaleX        uint8
	AbsScaleY        uint8
	AbsButtons       byte
	ClockBase        time.Time
	ClockSetAt       time.Time
	EmulatedClockHz  uint64
	EmulatedStart    time.Time
	EmulatedCycles   uint64
}

type midiState struct{ Input, Output []byte }

// SaveState saves the ACIA together with the keyboard processor and the MIDI
// port on its two channels.
func (a *ACIA) SaveState(e *gob.Encoder) error {
	s := aciaState{
		Control: a.control, Status: a.status, Data: a.data, RxLoaded: a.rxLoaded,
		RxShift: a.rxShift, RxShifting: a.rxShifting, RxShiftCycles: a.rxShiftCycles,
	}
	if k := a.ikbd; k != nil {
		s.IKBD = &ikbdState{
			Queue: k.queue, Command: k.command, CommandAt: k.commandAt, Remaining: k.remaining,
			MouseDisabled: k.mouseDisabled, OutputPaused: k.outputPaused, InvertMouseY: k.invertMouseY,
			LastMouseButtons: k.lastMouseButtons, MouseMode: byte(k.mouseMode),
			AbsX: k.absX, AbsY: k.absY, AbsMaxX: k.absMaxX, AbsMaxY: k.absMaxY,
			AbsScaleX: k.absScaleX, AbsScaleY: k.absScaleY, AbsButtons: k.absButtons,
			ClockBase: k.clockBase, ClockSetAt: k.clockSetAt,
			EmulatedClockHz: k.emulatedClockHz, EmulatedStart: k.emulatedStart, EmulatedCycles: k.emulatedCycles,
		}
	}
	if m := a.midi; m != nil {
		s.MIDI = &midiState{Input: m.input, Output: m.output}
	}
	return e.Encode(s)
}

func (a *ACIA) LoadState(d *gob.Decoder) error {
	s, err := decodeState[aciaState](d, "ACIA")
	if err != nil {
		return err
	}
	if (s.IKBD == nil) != (a.ikbd == nil) || (s.MIDI == nil) != (a.midi == nil) {
		return fmt.Errorf("ACIA state: the keyboard or MIDI port does not match this machine")
	}
	a.control, a.status, a.data, a.rxLoaded = s.Control, s.Status, s.Data, s.RxLoaded
	a.rxShift, a.rxShifting, a.rxShiftCycles = s.RxShift, s.RxShifting, s.RxShiftCycles
	if k, ks := a.ikbd, s.IKBD; k != nil {
		k.queue, k.command, k.commandAt, k.remaining = ks.Queue, ks.Command, ks.CommandAt, ks.Remaining
		k.mouseDisabled, k.outputPaused, k.invertMouseY = ks.MouseDisabled, ks.OutputPaused, ks.InvertMouseY
		k.lastMouseButtons, k.mouseMode = ks.LastMouseButtons, ikbdMouseMode(ks.MouseMode)
		k.absX, k.absY, k.absMaxX, k.absMaxY = ks.AbsX, ks.AbsY, ks.AbsMaxX, ks.AbsMaxY
		k.absScaleX, k.absScaleY, k.absButtons = ks.AbsScaleX, ks.AbsScaleY, ks.AbsButtons
		k.clockBase, k.clockSetAt = ks.ClockBase, ks.ClockSetAt
		k.emulatedClockHz, k.emulatedStart, k.emulatedCycles = ks.EmulatedClockHz, ks.EmulatedStart, ks.EmulatedCycles
	}
	if m, ms := a.midi, s.MIDI; m != nil {
		m.input, m.output = ms.Input, ms.Output
	}
	return nil
}

// --- Floppy, ACSI and the ICD clock ---

type fdcSectorError struct {
	Track, Side, Sector int
	Status              byte
}

type fdcDriveState struct {
	Image           []byte
	WriteProtected  bool
	SectorsPerTrack int
	Sides           int
	Tracks          int
	Errors          []fdcSectorError
}

type fdcState struct {
	Control, SectorCount    uint16
	DMAAddr                 uint32
	ModeCtl                 byte
	DMAData                 uint16
	Status, Track, Sector   byte
	Data                    byte
	TypeI                   bool
	NoIndexWait             bool
	EmptyMotorOn            bool
	BusyCycles              uint64
	HoldInterrupt           bool
	HeldInterrupt           bool
	Rotation                uint64
	MotorOn                 bool
	MotorIdle               uint64
	HeadTrack               int
	LastStepDirection       int
	Drives                  [fdcDriveCount]fdcDriveState
	SelectedDrive           int
	SelectedSide            int
	Pending                 []Interrupt
	Vector                  uint8
	DMAOK                   bool
	HardDiskSize            int
	HardDisk0WriteProtected bool
	ACSIStatus, ACSISense   byte
	ACSICmdBuf              [12]byte
	ACSICmdLen              int
	ACSIExpectedLen         int
	ACSILastNotNewCDB       bool
	ACSIStatusPending       bool
	RTC                     *icdRTCState
}

// SaveState saves the DMA chip, the WD1772, both drives with their disks, the
// ACSI bus and the ICD clock on it. The hard disk's contents are not part of
// it: the image lives in its own file and only its size is checked.
func (f *FDC) SaveState(e *gob.Encoder) error {
	s := fdcState{
		Control: f.control, SectorCount: f.sectorCount, DMAAddr: f.dmaAddr, ModeCtl: f.modeCtl, DMAData: f.dmaData,
		Status: f.status, Track: f.track, Sector: f.sector, Data: f.data, TypeI: f.typeI,
		NoIndexWait: f.noIndexWait, EmptyMotorOn: f.emptyMotorOn,
		BusyCycles: f.busyCycles, HoldInterrupt: f.holdInterrupt, HeldInterrupt: f.heldInterrupt,
		Rotation: f.rotation, MotorOn: f.motorOn, MotorIdle: f.motorIdle,
		HeadTrack: f.headTrack, LastStepDirection: f.lastStepDirection,
		SelectedDrive: f.selectedDrive, SelectedSide: f.selectedSide,
		Pending: f.pending, Vector: f.vector, DMAOK: f.dmaOK,
		HardDiskSize: len(f.hardDisk0), HardDisk0WriteProtected: f.hardDisk0WriteProtected,
		ACSIStatus: f.acsiStatus, ACSISense: f.acsiSense, ACSICmdBuf: f.acsiCmdBuf,
		ACSICmdLen: f.acsiCmdLen, ACSIExpectedLen: f.acsiExpectedLen,
		ACSILastNotNewCDB: f.acsiLastNotNewCDB, ACSIStatusPending: f.acsiStatusPending,
	}
	for i, drive := range f.drives {
		ds := fdcDriveState{
			Image: drive.image, WriteProtected: drive.writeProtected,
			SectorsPerTrack: drive.sectorsPerTrack, Sides: drive.sides, Tracks: drive.tracks,
		}
		for key, status := range drive.errors {
			ds.Errors = append(ds.Errors, fdcSectorError{Track: key.track, Side: key.side, Sector: key.sector, Status: status})
		}
		s.Drives[i] = ds
	}
	if f.rtc != nil {
		s.RTC = f.rtc.state()
	}
	return e.Encode(s)
}

func (f *FDC) LoadState(d *gob.Decoder) error {
	s, err := decodeState[fdcState](d, "FDC")
	if err != nil {
		return err
	}
	if s.HardDiskSize != len(f.hardDisk0) {
		return fmt.Errorf("FDC state: a %d byte hard disk, the machine has %d bytes", s.HardDiskSize, len(f.hardDisk0))
	}
	if (s.RTC == nil) != (f.rtc == nil) {
		return fmt.Errorf("FDC state: the ICD clock does not match this machine")
	}
	f.control, f.sectorCount, f.dmaAddr, f.modeCtl, f.dmaData = s.Control, s.SectorCount, s.DMAAddr, s.ModeCtl, s.DMAData
	f.status, f.track, f.sector, f.data, f.typeI = s.Status, s.Track, s.Sector, s.Data, s.TypeI
	f.noIndexWait, f.emptyMotorOn = s.NoIndexWait, s.EmptyMotorOn
	f.busyCycles, f.holdInterrupt, f.heldInterrupt = s.BusyCycles, s.HoldInterrupt, s.HeldInterrupt
	f.rotation, f.motorOn, f.motorIdle = s.Rotation, s.MotorOn, s.MotorIdle
	f.headTrack, f.lastStepDirection = s.HeadTrack, s.LastStepDirection
	for i, ds := range s.Drives {
		drive := fdcDrive{
			image: ds.Image, writeProtected: ds.WriteProtected,
			sectorsPerTrack: ds.SectorsPerTrack, sides: ds.Sides, tracks: ds.Tracks,
		}
		if len(ds.Errors) > 0 {
			drive.errors = make(map[fdcSectorKey]byte, len(ds.Errors))
			for _, se := range ds.Errors {
				drive.errors[fdcSectorKey{track: se.Track, side: se.Side, sector: se.Sector}] = se.Status
			}
		}
		f.drives[i] = drive
	}
	f.selectedDrive, f.selectedSide = s.SelectedDrive, s.SelectedSide
	f.pending, f.vector, f.dmaOK = s.Pending, s.Vector, s.DMAOK
	f.hardDisk0WriteProtected = s.HardDisk0WriteProtected
	f.acsiStatus, f.acsiSense, f.acsiCmdBuf = s.ACSIStatus, s.ACSISense, s.ACSICmdBuf
	f.acsiCmdLen, f.acsiExpectedLen = s.ACSICmdLen, s.ACSIExpectedLen
	f.acsiLastNotNewCDB, f.acsiStatusPending = s.ACSILastNotNewCDB, s.ACSIStatusPending
	if f.rtc != nil {
		f.rtc.setState(s.RTC)
	}
	return nil
}

type icdRTCState struct {
	ClockBase  time.Time
	ClockSetAt time.Time
	Active     bool
	Selected   int
	ReadLatch  byte
	SelectHigh bool
	Armed      bool
	Shadow     [icdRTCRegCount]byte
}

func (r *ICDRTC) state() *icdRTCState {
	return &icdRTCState{
		ClockBase: r.clockBase, ClockSetAt: r.clockSetAt, Active: r.active, Selected: r.selected,
		ReadLatch: r.readLatch, SelectHigh: r.selectHigh, Armed: r.armed, Shadow: r.shadow,
	}
}

func (r *ICDRTC) setState(s *icdRTCState) {
	r.clockBase, r.clockSetAt, r.active, r.selected = s.ClockBase, s.ClockSetAt, s.Active, s.Selected
	r.readLatch, r.selectHigh, r.armed, r.shadow = s.ReadLatch, s.SelectHigh, s.Armed, s.Shadow
}

// --- Sound ---

type psgState struct {
	Address     byte
	Chip        []byte // ym2149 Chip.MarshalBinary
	ClockDomain []byte // ym2149 ClockDomain.MarshalBinary
	PortALatch  byte
	PortBLatch  byte
}

// SaveState saves the YM2149 whole: registers, tone, noise and envelope
// generators with their counters, and the resampler phase, so a note playing
// while the state was saved continues where it was. The CPU-to-PSG clock
// domain keeps its fractional cycle. PCM already queued for the host is not
// part of it.
func (p *PSG) SaveState(e *gob.Encoder) error {
	chip, err := p.chip.MarshalBinary()
	if err != nil {
		return fmt.Errorf("YM2149 state: %w", err)
	}
	domain, err := p.clockDomain.MarshalBinary()
	if err != nil {
		return fmt.Errorf("YM2149 state: %w", err)
	}
	return e.Encode(psgState{Address: p.address, Chip: chip, ClockDomain: domain, PortALatch: p.portALatch, PortBLatch: p.portBLatch})
}

func (p *PSG) LoadState(d *gob.Decoder) error {
	s, err := decodeState[psgState](d, "YM2149")
	if err != nil {
		return err
	}
	// Check the clock domain on a copy first: the chip's UnmarshalBinary
	// changes nothing when it fails, so nothing changes unless both load.
	domain := *p.clockDomain
	if err := domain.UnmarshalBinary(s.ClockDomain); err != nil {
		return fmt.Errorf("YM2149 state: %w", err)
	}
	if err := p.chip.UnmarshalBinary(s.Chip); err != nil {
		return fmt.Errorf("YM2149 state: %w", err)
	}
	*p.clockDomain = domain
	p.address = s.Address
	p.portALatch, p.portBLatch = s.PortALatch, s.PortBLatch
	return nil
}

type steSoundState struct {
	Control             byte
	Mode                byte
	FrameStart          uint32
	FrameEnd            uint32
	Current             uint32
	MicrowireData       uint16
	MicrowireMask       uint16
	MicrowireBusyCycles uint64
	OutputPhase         uint64
	DMAPhase            uint64
	LastSample          float32
}

func (s *STESound) SaveState(e *gob.Encoder) error {
	return e.Encode(steSoundState{
		Control: s.control, Mode: s.mode,
		FrameStart: s.frameStart, FrameEnd: s.frameEnd, Current: s.current,
		MicrowireData: s.microwireData, MicrowireMask: s.microwireMask, MicrowireBusyCycles: s.microwireBusyCycles,
		OutputPhase: s.outputPhase, DMAPhase: s.dmaPhase, LastSample: s.lastSample,
	})
}

func (s *STESound) LoadState(d *gob.Decoder) error {
	st, err := decodeState[steSoundState](d, "STE sound")
	if err != nil {
		return err
	}
	s.control, s.mode = st.Control, st.Mode
	s.frameStart, s.frameEnd, s.current = st.FrameStart, st.FrameEnd, st.Current
	s.microwireData, s.microwireMask, s.microwireBusyCycles = st.MicrowireData, st.MicrowireMask, st.MicrowireBusyCycles
	s.outputPhase, s.dmaPhase, s.lastSample = st.OutputPhase, st.DMAPhase, st.LastSample
	s.samples = s.samples[:0]
	return nil
}

// --- Clocks and ports ---

type megaRTCState struct {
	Base   [megaRTCTimeRegs]byte
	BaseAt time.Time
	Mode   byte
	Test   byte
	Bank1  [megaRTCTimeRegs]byte
}

func (r *MegaRTC) SaveState(e *gob.Encoder) error {
	return e.Encode(megaRTCState{Base: r.base, BaseAt: r.baseAt, Mode: r.mode, Test: r.test, Bank1: r.bank1})
}

func (r *MegaRTC) LoadState(d *gob.Decoder) error {
	s, err := decodeState[megaRTCState](d, "Mega RTC")
	if err != nil {
		return err
	}
	r.base, r.baseAt, r.mode, r.test, r.bank1 = s.Base, s.BaseAt, s.Mode, s.Test, s.Bank1
	return nil
}

type printerState struct {
	Data       byte
	StrobeHigh bool
	StrobeSeen bool
	Busy       bool
	Output     []byte
}

func (p *PrinterPort) SaveState(e *gob.Encoder) error {
	return e.Encode(printerState{Data: p.data, StrobeHigh: p.strobeHigh, StrobeSeen: p.strobeSeen, Busy: p.busy, Output: p.output})
}

func (p *PrinterPort) LoadState(d *gob.Decoder) error {
	s, err := decodeState[printerState](d, "printer port")
	if err != nil {
		return err
	}
	p.data, p.strobeHigh, p.strobeSeen, p.busy, p.output = s.Data, s.StrobeHigh, s.StrobeSeen, s.Busy, s.Output
	return nil
}

type rs232State struct{ Input, Output []byte }

func (r *RS232) SaveState(e *gob.Encoder) error {
	return e.Encode(rs232State{Input: r.input, Output: r.output})
}

func (r *RS232) LoadState(d *gob.Decoder) error {
	s, err := decodeState[rs232State](d, "RS-232 port")
	if err != nil {
		return err
	}
	r.input, r.output = s.Input, s.Output
	return nil
}
