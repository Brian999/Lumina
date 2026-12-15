//go:build !windows

package overlay

// State is what the main UI reports to the floating controller.
type State struct {
	Active   bool    `json:"active"`
	Kind     string  `json:"kind"`
	Title    string  `json:"title"`
	Artist   string  `json:"artist"`
	Subtitle string  `json:"subtitle"`
	Playing  bool    `json:"playing"`
	Position float64 `json:"position"`
	Duration float64 `json:"duration"`
}

// Controller is a no-op on platforms without the native overlay.
type Controller struct {
	enabled bool
	opacity int
	state   State
	fn      func(string)
}

func New() *Controller { return &Controller{enabled: true, opacity: 85} }

func (c *Controller) Start() error                { return nil }
func (c *Controller) SetEnabled(on bool)          { c.enabled = on }
func (c *Controller) Enabled() bool               { return c.enabled }
func (c *Controller) SetOpacity(pct int)          { c.opacity = pct }
func (c *Controller) Opacity() int                { return c.opacity }
func (c *Controller) SetOnAction(fn func(string)) { c.fn = fn }
func (c *Controller) SetState(st State)           { c.state = st }
func (c *Controller) State() State                { return c.state }
func (c *Controller) SetSuspended(on bool)        {}
