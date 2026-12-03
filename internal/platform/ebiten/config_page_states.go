package ebiten

import (
	"strings"

	"github.com/ebitenui/ebitenui/widget"
	"github.com/jenska/gost/internal/config"
)

// newStatesPage is the "Save States" topic of the F12 overlay: freezing the
// running ST under a name and continuing from it later.
func (p *configPanel) newStatesPage() *configPage {
	page := newPage("Save States", "Freeze the running ST and continue from that moment later.")

	p.stateGrid = widget.NewContainer(
		widget.ContainerOpts.WidgetOpts(widget.WidgetOpts.MinSize(pageInnerWidth, 0)),
		widget.ContainerOpts.Layout(widget.NewGridLayout(
			widget.GridLayoutOpts.Columns(3),
			widget.GridLayoutOpts.Spacing(4, 4),
			widget.GridLayoutOpts.DefaultStretch(true, false),
		)),
	)
	p.stateEmpty = newPanelText("No saved states yet.", 12, panelTextColor)
	saved := widget.NewContainer(widget.ContainerOpts.Layout(widget.NewRowLayout(
		widget.RowLayoutOpts.Direction(widget.DirectionVertical),
	)))
	saved.AddChild(p.stateEmpty)
	saved.AddChild(p.stateGrid)
	page.addSetting("Saved states", "Click a state to pick its name, then Load it.", saved)

	row := newHorizontalRow()
	p.stateName = newPanelTextInput("(state name)", 220)
	p.stateName.SetText(quickStateName)
	row.AddChild(p.stateName)
	row.AddChild(newPanelButton("Save", p.saveMachineState))
	row.AddChild(newPanelButton("Load", p.loadMachineState))
	page.addSetting("State", "F11 quick-saves, Shift+F11 quick-loads. Floppies are saved, the hard disk is not.", row)

	p.reloadStates()
	return page
}

func (p *configPanel) reloadStates() {
	if p.stateGrid == nil {
		return
	}
	names, err := config.ListStates()
	if err != nil {
		p.setStatus("list states: " + err.Error())
		return
	}
	p.stateGrid.RemoveChildren()
	for _, name := range names {
		p.stateGrid.AddChild(newPanelButtonW(name, func() {
			p.stateName.SetText(name)
		}))
	}
	p.stateGrid.RequestRelayout()
	if len(names) == 0 {
		p.stateEmpty.Label = "No saved states yet."
	} else {
		p.stateEmpty.Label = ""
	}
}

func (p *configPanel) saveMachineState() {
	name := strings.TrimSpace(p.stateName.GetText())
	if err := p.app.saveState(name); err != nil {
		p.setStatus("save state: " + err.Error())
		return
	}
	p.setStatus("Saved state " + name)
	p.reloadStates()
}

func (p *configPanel) loadMachineState() {
	name := strings.TrimSpace(p.stateName.GetText())
	if err := p.app.loadState(name); err != nil {
		p.setStatus("load state: " + err.Error())
		return
	}
	p.setStatus("Loaded state " + name + " · F12 returns to the ST")
}
