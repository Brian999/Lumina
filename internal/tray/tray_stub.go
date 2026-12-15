//go:build !windows

package tray

// Labels localises the tray menu.
type Labels struct {
	Tooltip   string
	Show      string
	PlayPause string
	Next      string
	Previous  string
	Overlay   string
	Quit      string
}

// Callbacks tells the app what the user clicked.
type Callbacks struct {
	Show           func()
	Quit           func()
	ToggleOverlay  func() bool
	OverlayEnabled func() bool
	Action         func(string)
}

// Icon is a no-op tray replacement on non-Windows platforms.
type Icon struct{}

func New(cb Callbacks, labels Labels) *Icon { return &Icon{} }
func (t *Icon) Start() error                { return nil }
func (t *Icon) Stop()                       {}
func (t *Icon) SetLabels(l Labels)          {}
