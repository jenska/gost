package devices

import cpu "github.com/jenska/m68kemu"

// ProtectedLowMemoryEnd is the end of the system area the ST's GLUE keeps from
// user mode: the exception vectors and system variables at $000000-$0007FF.
const ProtectedLowMemoryEnd = 0x800

// SupervisorOnly is a device the ST's GLUE decodes for the supervisor only. It
// reads the 68000's function code lines, and a user-mode access to the low
// 2 KB of RAM or to the I/O area at $FF8000 ends in a bus error instead of
// reaching the device. Supervisor accesses, and accesses without a CPU such as
// blitter DMA or a debugger's Bus.Read, pass through to the wrapped device.
type SupervisorOnly struct {
	device   cpu.Device
	start    uint32
	end      uint32
	contains cpu.ContainsDevice
	waits    cpu.WaitStateDevice
}

// NewSupervisorOnly guards device over the inclusive range [start, end].
func NewSupervisorOnly(start, end uint32, device cpu.Device) *SupervisorOnly {
	g := &SupervisorOnly{device: device, start: start, end: end}
	g.contains, _ = device.(cpu.ContainsDevice)
	g.waits, _ = device.(cpu.WaitStateDevice)
	return g
}

// GuardSupervisorOnly guards a device over its own address range.
func GuardSupervisorOnly(device cpu.Device) *SupervisorOnly {
	start, end := device.(cpu.AddressRangeDevice).AddressRange()
	return NewSupervisorOnly(start, end, device)
}

// Unwrap returns the guarded device.
func (g *SupervisorOnly) Unwrap() cpu.Device { return g.device }

func (g *SupervisorOnly) AddressRange() (uint32, uint32) { return g.start, g.end }

// Contains keeps a sparsely decoded device's holes open, so the bus can fall
// through to a later device there.
func (g *SupervisorOnly) Contains(address uint32) bool {
	return g.contains == nil || g.contains.Contains(address)
}

func (g *SupervisorOnly) WaitStates(size cpu.Size, address uint32) uint32 {
	if g.waits == nil {
		return 0
	}
	return g.waits.WaitStates(size, address)
}

func (g *SupervisorOnly) ReadFC(fc cpu.FunctionCode, size cpu.Size, address uint32) (uint32, error) {
	if !fc.Supervisor() {
		return 0, cpu.BusError(address)
	}
	return g.device.Read(size, address)
}

func (g *SupervisorOnly) WriteFC(fc cpu.FunctionCode, size cpu.Size, address uint32, value uint32) error {
	if !fc.Supervisor() {
		return cpu.BusError(address)
	}
	return g.device.Write(size, address, value)
}

func (g *SupervisorOnly) Read(size cpu.Size, address uint32) (uint32, error) {
	return g.device.Read(size, address)
}

func (g *SupervisorOnly) Write(size cpu.Size, address uint32, value uint32) error {
	return g.device.Write(size, address, value)
}

func (g *SupervisorOnly) Peek(size cpu.Size, address uint32) (uint32, error) {
	if p, ok := g.device.(cpu.PeekDevice); ok {
		return p.Peek(size, address)
	}
	return g.device.Read(size, address)
}

func (g *SupervisorOnly) Reset() { g.device.Reset() }

// LowMemory answers for $000000-$0007FF behind the supervisor guard: the boot
// ROM's reset vectors while the overlay is on, RAM otherwise.
type LowMemory struct {
	overlay *OverlayROM
	ram     *RAM
}

func NewLowMemory(overlay *OverlayROM, ram *RAM) *LowMemory {
	return &LowMemory{overlay: overlay, ram: ram}
}

func (l *LowMemory) target(address uint32) cpu.Device {
	if l.overlay != nil && l.overlay.Contains(address) {
		return l.overlay
	}
	return l.ram
}

func (l *LowMemory) Read(size cpu.Size, address uint32) (uint32, error) {
	return l.target(address).Read(size, address)
}

func (l *LowMemory) Peek(size cpu.Size, address uint32) (uint32, error) {
	return l.target(address).(cpu.PeekDevice).Peek(size, address)
}

func (l *LowMemory) Write(size cpu.Size, address uint32, value uint32) error {
	return l.target(address).Write(size, address, value)
}

// Reset is a no-op: the overlay and RAM are on the bus themselves and get
// their own reset.
func (l *LowMemory) Reset() {}
