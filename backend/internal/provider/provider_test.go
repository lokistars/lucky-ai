package provider

import (
	"strings"
	"testing"

	"github.com/lokistars/lucky-ai/backend/internal/config"
)

func TestRegisteredProviderTypes(t *testing.T) {
	want := []string{
		"openai-compat",
		"claude",
		"gemini",
		"wencore",
		"private-example",
		"mock",
	}
	for _, name := range want {
		if _, ok := registry[name]; !ok {
			t.Errorf("provider type %q is not registered", name)
		}
	}
}

func TestNewRejectsUnknownType(t *testing.T) {
	_, err := New(config.Provider{Name: "x", Type: "does-not-exist"})
	if err == nil || !strings.Contains(err.Error(), "not registered") {
		t.Fatalf("err = %v, want a not-registered error", err)
	}
}

func TestPrivateExampleRefusesToBuild(t *testing.T) {
	_, err := New(config.Provider{
		Name:   "p",
		Type:   "private-example",
		Models: []string{"m"},
	})
	if err == nil {
		t.Fatal("private-example should fail to build")
	}
}

func TestVendorNeedsAModel(t *testing.T) {
	_, err := New(config.Provider{Name: "p", Type: "claude", APIKey: "k"})
	if err == nil || !strings.Contains(err.Error(), "needs a model") {
		t.Fatalf("err = %v, want a needs-a-model error", err)
	}
}
