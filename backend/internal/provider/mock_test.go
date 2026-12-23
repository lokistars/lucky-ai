package provider

import (
	"context"
	"testing"

	"github.com/lokistars/lucky-ai/backend/internal/config"
)

func TestMockReturnsCannedReply(t *testing.T) {
	p, err := New(config.Provider{Name: "m", Type: "mock", Models: []string{"m"}})
	if err != nil {
		t.Fatal(err)
	}
	m := p.(*mock)
	if m.Name() != "m" || len(m.Models()) != 1 || m.Models()[0] != "m" {
		t.Fatalf("mock identity wrong: %q %v", m.Name(), m.Models())
	}
	resp, err := m.Chat(context.Background(), Request{})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Choices) != 1 || resp.Choices[0].Message.Content == "" {
		t.Fatalf("Chat returned %+v, want a canned completion", resp)
	}
}
