package ebiten

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	ebitenlib "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/ebitenutil"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/jenska/gost/internal/config"
)

// quickStateName is the slot F11 saves to and Shift+F11 loads from.
const quickStateName = "quick"

// toastDuration is how long a hotkey's confirmation stays on screen.
const toastDuration = 2 * time.Second

// saveState writes the running machine's state under name. It runs from
// Update, between frames, as Machine.SaveState requires.
func (a *App) saveState(name string) error {
	path, err := config.StatePath(name)
	if err != nil {
		return err
	}
	var state bytes.Buffer
	if err := a.machine.SaveState(&state); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// Write next to the file and rename, so a failed save never leaves a
	// broken state behind.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, state.Bytes(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// loadState continues the running machine from the state saved under name.
func (a *App) loadState(name string) error {
	path, err := config.StatePath(name)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := a.machine.LoadState(bytes.NewReader(data)); err != nil {
		return err
	}
	a.resetMouseTracking()
	// Keys held while loading would otherwise stay down in the loaded ST.
	a.prevKeys = make(map[ebitenlib.Key]bool)
	return nil
}

// handleStateHotkeys quick-saves on F11 and quick-loads on Shift+F11. The ST
// keyboard has no F11, so the key never reaches the emulated machine.
func (a *App) handleStateHotkeys() {
	if runtime.GOOS == "js" || !inpututil.IsKeyJustPressed(ebitenlib.KeyF11) {
		return
	}
	if ebitenlib.IsKeyPressed(ebitenlib.KeyShift) {
		if err := a.loadState(quickStateName); err != nil {
			a.showToast(fmt.Sprintf("Load state failed: %v", err))
			return
		}
		a.showToast("State loaded")
		return
	}
	if err := a.saveState(quickStateName); err != nil {
		a.showToast(fmt.Sprintf("Save state failed: %v", err))
		return
	}
	a.showToast("State saved (Shift+F11 loads it)")
}

func (a *App) showToast(text string) {
	a.toast = text
	a.toastUntil = time.Now().Add(toastDuration)
}

// drawToast shows the last hotkey's confirmation in the picture's corner.
func (a *App) drawToast(screen *ebitenlib.Image) {
	if a.toast == "" || time.Now().After(a.toastUntil) {
		return
	}
	ebitenutil.DebugPrintAt(screen, a.toast, 4, 4)
}
