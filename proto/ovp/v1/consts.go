package ovpv1

import "time"

// Hand-written protocol constants shared by the agent and the hub.
// This file is not generated; scripts/gen.sh leaves it alone.
const (
	// Subprotocol is the WebSocket subprotocol name of /ws/agent.
	Subprotocol = "ovp.v1"
	// ProtocolVersion is the value agents send in Hello.protocol.
	ProtocolVersion = 1

	// WebSocket close codes.
	CloseProtocol    = 4001 // incompatible protocol version
	CloseBadToken    = 4003 // invalid token
	CloseReplaced    = 4008 // replaced by a newer connection of the same device
	CloseRateLimited = 4029 // rate limited

	// Heartbeat: a WebSocket ping every PingInterval; the peer is considered
	// gone when no pong arrives within PingTimeout.
	PingInterval = 25 * time.Second
	PingTimeout  = 10 * time.Second

	// Request headers used when enrolling with an enroll token.
	HeaderEnroll      = "X-OVP-Enroll"
	HeaderFingerprint = "X-OVP-Fingerprint"
)
