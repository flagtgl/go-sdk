package flags

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func testServer(flags []FlagConfig) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/sdk/flags":
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(flags)
		case "/api/sdk/stream":
			w.Header().Set("Content-Type", "text/event-stream")
			w.Write([]byte("event: connected\ndata: {}\n\n"))
			// Block until client disconnects
			<-r.Context().Done()
		default:
			w.WriteHeader(404)
		}
	}))
}

func boolFlagConfig(key string, on bool) FlagConfig {
	variations, _ := json.Marshal([]interface{}{true, false})
	ft, _ := json.Marshal(map[string]interface{}{"variation": 0})
	return FlagConfig{
		Key:        key,
		FlagType:   "boolean",
		Variations: variations,
		Config: &EnvConfig{
			On:           on,
			OffVariation: 1,
			Fallthrough:  ft,
			Targets:      json.RawMessage("[]"),
		},
	}
}

func TestNewClient(t *testing.T) {
	server := testServer([]FlagConfig{boolFlagConfig("test-flag", true)})
	defer server.Close()

	client, err := NewClient("sdk-srv-test", Config{
		BaseURL:   server.URL,
		Streaming: false,
	})
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}
	defer client.Close()

	// Flag should be loaded
	result := client.BoolVariation("test-flag", User{Key: "u1"}, false)
	if result != true {
		t.Errorf("Expected true, got %v", result)
	}
}

func TestBoolVariation_FlagOff(t *testing.T) {
	server := testServer([]FlagConfig{boolFlagConfig("disabled-flag", false)})
	defer server.Close()

	client, err := NewClient("sdk-srv-test", Config{BaseURL: server.URL, Streaming: false})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	result := client.BoolVariation("disabled-flag", User{Key: "u1"}, true)
	if result != false {
		t.Errorf("Expected false for disabled flag, got %v", result)
	}
}

func TestBoolVariation_MissingFlag(t *testing.T) {
	server := testServer([]FlagConfig{})
	defer server.Close()

	client, err := NewClient("sdk-srv-test", Config{BaseURL: server.URL, Streaming: false})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	result := client.BoolVariation("nonexistent", User{Key: "u1"}, true)
	if result != true {
		t.Errorf("Expected default value true, got %v", result)
	}
}

func TestStringVariation(t *testing.T) {
	variations, _ := json.Marshal([]interface{}{"red", "blue"})
	ft, _ := json.Marshal(map[string]interface{}{"variation": 0})
	flag := FlagConfig{
		Key:        "color",
		FlagType:   "string",
		Variations: variations,
		Config: &EnvConfig{
			On:           true,
			OffVariation: 1,
			Fallthrough:  ft,
			Targets:      json.RawMessage("[]"),
		},
	}

	server := testServer([]FlagConfig{flag})
	defer server.Close()

	client, err := NewClient("sdk-srv-test", Config{BaseURL: server.URL, Streaming: false})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	result := client.StringVariation("color", User{Key: "u1"}, "green")
	if result != "red" {
		t.Errorf("Expected red, got %v", result)
	}
}

func TestNumberVariation(t *testing.T) {
	variations, _ := json.Marshal([]interface{}{100.0, 50.0})
	ft, _ := json.Marshal(map[string]interface{}{"variation": 0})
	flag := FlagConfig{
		Key:        "limit",
		FlagType:   "number",
		Variations: variations,
		Config: &EnvConfig{
			On:           true,
			OffVariation: 1,
			Fallthrough:  ft,
			Targets:      json.RawMessage("[]"),
		},
	}

	server := testServer([]FlagConfig{flag})
	defer server.Close()

	client, err := NewClient("sdk-srv-test", Config{BaseURL: server.URL, Streaming: false})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	result := client.NumberVariation("limit", User{Key: "u1"}, 0)
	if result != 100.0 {
		t.Errorf("Expected 100, got %v", result)
	}
}

func TestTargeting(t *testing.T) {
	variations, _ := json.Marshal([]interface{}{true, false})
	ft, _ := json.Marshal(map[string]interface{}{"variation": 1})
	targets, _ := json.Marshal([]target{
		{Variation: 0, Values: []string{"special-user"}},
	})

	flag := FlagConfig{
		Key:        "targeted",
		FlagType:   "boolean",
		Variations: variations,
		Config: &EnvConfig{
			On:           true,
			OffVariation: 1,
			Fallthrough:  ft,
			Targets:      targets,
		},
	}

	server := testServer([]FlagConfig{flag})
	defer server.Close()

	client, err := NewClient("sdk-srv-test", Config{BaseURL: server.URL, Streaming: false})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	// Targeted user gets true
	if !client.BoolVariation("targeted", User{Key: "special-user"}, false) {
		t.Error("Expected true for targeted user")
	}

	// Non-targeted user falls through to false
	if client.BoolVariation("targeted", User{Key: "other"}, false) {
		t.Error("Expected false for non-targeted user")
	}
}

func TestAllFlags(t *testing.T) {
	flags := []FlagConfig{
		boolFlagConfig("flag-a", true),
		boolFlagConfig("flag-b", false),
	}

	server := testServer(flags)
	defer server.Close()

	client, err := NewClient("sdk-srv-test", Config{BaseURL: server.URL, Streaming: false})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	all := client.AllFlags(User{Key: "u1"})
	if len(all) != 2 {
		t.Errorf("Expected 2 flags, got %d", len(all))
	}
	if all["flag-a"] != true {
		t.Errorf("Expected flag-a=true, got %v", all["flag-a"])
	}
	if all["flag-b"] != false {
		t.Errorf("Expected flag-b=false, got %v", all["flag-b"])
	}
}

func TestNewClient_MissingSDKKey(t *testing.T) {
	_, err := NewClient("", Config{BaseURL: "http://localhost"})
	if err == nil {
		t.Error("Expected error for empty SDK key")
	}
}

func TestNewClient_MissingBaseURL(t *testing.T) {
	_, err := NewClient("sdk-srv-test", Config{})
	if err == nil {
		t.Error("Expected error for empty BaseURL")
	}
}
