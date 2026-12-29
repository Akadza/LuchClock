// Package devices defines the clock controller registry.
package devices

// Device identifies a controller and its observed connection state.
type Device struct {
	ID     string `json:"id"`
	Online bool   `json:"online"`
}

// Registry holds the four expected clock controllers.
type Registry struct {
	devices [4]Device
}

// NewRegistry starts without any observed connections.
func NewRegistry() Registry {
	return Registry{devices: [4]Device{
		{ID: "clock-1"},
		{ID: "clock-2"},
		{ID: "clock-3"},
		{ID: "clock-4"},
	}}
}

// Snapshot returns a copy of the current device states.
func (r Registry) Snapshot() [4]Device {
	return r.devices
}
