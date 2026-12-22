package messaging

// PublishRequest contains the message and routing information for publication.
type PublishRequest struct {
	Key     string
	ID      string
	Body    []byte
	Headers map[string]any
}
