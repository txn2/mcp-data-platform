package audit

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

const (
	redactedValue          = "[REDACTED]"
	eventTestDurationMS    = 100
	eventTestRespChars     = 500
	eventTestContentBlocks = 3
)

func TestNewEvent(t *testing.T) {
	event := NewEvent("test_tool")

	if event.ToolName != "test_tool" {
		t.Errorf("ToolName = %q, want %q", event.ToolName, "test_tool")
	}
	if event.ID == "" {
		t.Error("ID should not be empty")
	}
	if event.Timestamp.IsZero() {
		t.Error("Timestamp should not be zero")
	}
}

func TestEvent_Builders(t *testing.T) {
	event := NewEvent("test_tool").
		WithUser("user123", "user@example.com").
		WithPersona("analyst").
		WithToolkit("trino", "production").
		WithConnection("prod-cluster").
		WithPurpose("Sizing Q3 revenue by region for the board deck.").
		WithParameters(map[string]any{"query": "SELECT 1"}).
		WithResult(true, "", eventTestDurationMS).
		WithRequestID("req-123").
		WithSessionID("session-abc").
		WithResponseSize(eventTestRespChars, eventTestContentBlocks).
		WithRequestSize(eventTestDurationMS).
		WithTransport("stdio", "mcp").
		WithEnrichment(true).
		WithAuthorized(true).
		WithEnrichmentTokens(500, 45).
		WithEnrichmentMode("full").
		WithEventKind(EventTypeMCPToolCall)

	assertEventCoreFields(t, event)
	assertEventNewFields(t, event)
	if event.Purpose != "Sizing Q3 revenue by region for the board deck." {
		t.Errorf("Purpose = %q, want the stated purpose", event.Purpose)
	}
	if event.EventKind != EventTypeMCPToolCall {
		t.Errorf("EventKind = %q, want %q", event.EventKind, EventTypeMCPToolCall)
	}
}

func TestEventKindForToolkit(t *testing.T) {
	tests := []struct {
		toolkitKind string
		want        EventType
	}{
		{"api", EventTypeAPIGatewayInvoke},
		{"trino", EventTypeMCPToolCall},
		{"graphql", EventTypeMCPToolCall},
		{"s3", EventTypeMCPToolCall},
		{"mcp", EventTypeMCPToolCall},
		{"", EventTypeMCPToolCall},
	}
	for _, tc := range tests {
		t.Run(tc.toolkitKind, func(t *testing.T) {
			if got := EventKindForToolkit(tc.toolkitKind); got != tc.want {
				t.Errorf("EventKindForToolkit(%q) = %q, want %q", tc.toolkitKind, got, tc.want)
			}
		})
	}
}

func assertEventCoreFields(t *testing.T, event *Event) {
	t.Helper()
	if event.UserID != "user123" {
		t.Errorf("UserID = %q, want %q", event.UserID, "user123")
	}
	if event.UserEmail != "user@example.com" {
		t.Errorf("UserEmail = %q, want %q", event.UserEmail, "user@example.com")
	}
	if event.Persona != "analyst" {
		t.Errorf("Persona = %q, want %q", event.Persona, "analyst")
	}
	if event.ToolkitKind != "trino" {
		t.Errorf("ToolkitKind = %q, want %q", event.ToolkitKind, "trino")
	}
	if event.ToolkitName != "production" {
		t.Errorf("ToolkitName = %q, want %q", event.ToolkitName, "production")
	}
	if event.Connection != "prod-cluster" {
		t.Errorf("Connection = %q, want %q", event.Connection, "prod-cluster")
	}
	if event.Parameters["query"] != "SELECT 1" {
		t.Error("Parameters not set correctly")
	}
	if !event.Success {
		t.Error("Success = false, want true")
	}
	if event.DurationMS != eventTestDurationMS {
		t.Errorf("DurationMS = %d, want %d", event.DurationMS, eventTestDurationMS)
	}
	if event.RequestID != "req-123" {
		t.Errorf("RequestID = %q, want %q", event.RequestID, "req-123")
	}
}

func assertEventNewFields(t *testing.T, event *Event) {
	t.Helper()
	if event.SessionID != "session-abc" {
		t.Errorf("SessionID = %q, want %q", event.SessionID, "session-abc")
	}
	if event.ResponseChars != eventTestRespChars {
		t.Errorf("ResponseChars = %d, want %d", event.ResponseChars, eventTestRespChars)
	}
	if event.ContentBlocks != eventTestContentBlocks {
		t.Errorf("ContentBlocks = %d, want %d", event.ContentBlocks, eventTestContentBlocks)
	}
	if event.RequestChars != eventTestDurationMS {
		t.Errorf("RequestChars = %d, want %d", event.RequestChars, eventTestDurationMS)
	}
	if event.Transport != "stdio" {
		t.Errorf("Transport = %q, want %q", event.Transport, "stdio")
	}
	if event.Source != "mcp" {
		t.Errorf("Source = %q, want %q", event.Source, "mcp")
	}
	if !event.EnrichmentApplied {
		t.Error("EnrichmentApplied = false, want true")
	}
	if !event.Authorized {
		t.Error("Authorized = false, want true")
	}
	if event.EnrichmentTokensFull != 500 {
		t.Errorf("EnrichmentTokensFull = %d, want 500", event.EnrichmentTokensFull)
	}
	if event.EnrichmentTokensDedup != 45 {
		t.Errorf("EnrichmentTokensDedup = %d, want 45", event.EnrichmentTokensDedup)
	}
	if event.EnrichmentMode != "full" {
		t.Errorf("EnrichmentMode = %q, want %q", event.EnrichmentMode, "full")
	}
}

func TestSanitizeParameters(t *testing.T) {
	params := map[string]any{
		"query":    "SELECT 1",
		"password": "secret123",
		"token":    "abc123",
		"limit":    eventTestDurationMS,
	}

	sanitized := SanitizeParameters(params)

	if sanitized["query"] != "SELECT 1" {
		t.Error("query should not be sanitized")
	}
	if sanitized["password"] != redactedValue {
		t.Errorf("password = %v, want %s", sanitized["password"], redactedValue)
	}
	if sanitized["token"] != redactedValue {
		t.Errorf("token = %v, want %s", sanitized["token"], redactedValue)
	}
	if sanitized["limit"] != eventTestDurationMS {
		t.Error("limit should not be sanitized")
	}
}

func TestSanitizeParameters_Nil(t *testing.T) {
	sanitized := SanitizeParameters(nil)
	if sanitized != nil {
		t.Error("SanitizeParameters(nil) should return nil")
	}
}

// TestRanNothing: a call held for a person was not made, whichever way it was
// held, and a call that failed was.
func TestRanNothing(t *testing.T) {
	for category, want := range map[string]bool{
		CategoryInputRequired: true, CategoryPlanned: true, "": false, "tool_error": false,
	} {
		assert.Equal(t, want, Held(category), category)
		assert.Equal(t, want, (&Event{ErrorCategory: category}).RanNothing(), category)
	}
}
