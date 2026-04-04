package camera

import (
	"time"

	"github.com/google/uuid"
)

// EventType classifies camera domain events.
type EventType string

const (
	EventDiscovered     EventType = "camera.discovered"
	EventRegistered     EventType = "camera.registered"
	EventOnline         EventType = "camera.online"
	EventOffline        EventType = "camera.offline"
	EventDegraded       EventType = "camera.degraded"
	EventDeleted        EventType = "camera.deleted"
	EventConfigChanged  EventType = "camera.config_changed"
	EventStreamStarted  EventType = "camera.stream.started"
	EventStreamStopped  EventType = "camera.stream.stopped"
	EventVideoLoss      EventType = "camera.video_loss"
	EventTamperDetected EventType = "camera.tamper_detected"
	EventFirmwareUpdate EventType = "camera.firmware_updated"
)

// Event is a domain event emitted when camera state changes.
type Event struct {
	ID        uuid.UUID      `json:"id"`
	Type      EventType      `json:"type"`
	CameraID  uuid.UUID      `json:"camera_id"`
	SiteID    uuid.UUID      `json:"site_id"`
	Timestamp time.Time      `json:"timestamp"`
	Data      map[string]any `json:"data,omitempty"`
}

// NewEvent creates a camera domain event.
func NewEvent(typ EventType, cameraID, siteID uuid.UUID) Event {
	return Event{
		ID:        uuid.New(),
		Type:      typ,
		CameraID:  cameraID,
		SiteID:    siteID,
		Timestamp: time.Now().UTC(),
	}
}

// WithData attaches arbitrary data to the event.
func (e Event) WithData(data map[string]any) Event {
	e.Data = data
	return e
}
