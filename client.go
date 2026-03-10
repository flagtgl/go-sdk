// Package flags provides a Go server SDK for the Flags feature flag service.
//
// The SDK fetches all flag configurations on initialization and evaluates flags
// locally with zero latency. It uses SSE streaming to receive real-time updates
// when flag configurations change.
//
// Usage:
//
//	client, err := flags.NewClient("sdk-srv-your-key", flags.Config{
//	    BaseURL: "http://localhost:8080",
//	})
//	if err != nil {
//	    log.Fatal(err)
//	}
//	defer client.Close()
//
//	user := flags.User{Key: "user-123", Attributes: map[string]interface{}{"plan": "premium"}}
//	enabled := client.BoolVariation("my-flag", user, false)
package flags

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"
)

// Config holds SDK configuration.
type Config struct {
	BaseURL        string        // Base URL of the Flags server (e.g., "http://localhost:8080")
	RequestTimeout time.Duration // HTTP request timeout (default: 10s)
	Streaming      bool          // Enable SSE streaming for real-time updates (default: true)
}

// Client is the Flags server SDK client.
type Client struct {
	sdkKey string
	config Config
	store  *flagStore
	stream *streamConnection
	http   *http.Client
}

// NewClient creates a new SDK client, fetches initial flag configs, and starts streaming.
func NewClient(sdkKey string, cfg Config) (*Client, error) {
	if sdkKey == "" {
		return nil, fmt.Errorf("SDK key is required")
	}
	if cfg.BaseURL == "" {
		return nil, fmt.Errorf("BaseURL is required")
	}
	if cfg.RequestTimeout == 0 {
		cfg.RequestTimeout = 10 * time.Second
	}

	c := &Client{
		sdkKey: sdkKey,
		config: cfg,
		store:  newFlagStore(),
		http: &http.Client{
			Timeout: cfg.RequestTimeout,
		},
	}

	// Initial fetch
	if err := c.fetchFlags(); err != nil {
		return nil, fmt.Errorf("initial flag fetch failed: %w", err)
	}

	// Start SSE streaming unless explicitly disabled
	if cfg.Streaming {
		c.stream = newStreamConnection(cfg.BaseURL, sdkKey, c.handleSSEEvent)
		c.stream.start()
	}

	return c, nil
}

// Close shuts down the client and stops streaming.
func (c *Client) Close() {
	if c.stream != nil {
		c.stream.stop()
	}
}

// BoolVariation evaluates a boolean flag. Returns defaultValue if the flag is not found or not a boolean.
func (c *Client) BoolVariation(key string, user User, defaultValue bool) bool {
	result := c.evaluate(key, user)
	if result == nil {
		return defaultValue
	}
	if v, ok := result.(bool); ok {
		return v
	}
	return defaultValue
}

// StringVariation evaluates a string flag. Returns defaultValue if the flag is not found or not a string.
func (c *Client) StringVariation(key string, user User, defaultValue string) string {
	result := c.evaluate(key, user)
	if result == nil {
		return defaultValue
	}
	if v, ok := result.(string); ok {
		return v
	}
	return defaultValue
}

// NumberVariation evaluates a number flag. Returns defaultValue if the flag is not found or not a number.
func (c *Client) NumberVariation(key string, user User, defaultValue float64) float64 {
	result := c.evaluate(key, user)
	if result == nil {
		return defaultValue
	}
	if v, ok := result.(float64); ok {
		return v
	}
	return defaultValue
}

// JSONVariation evaluates a JSON flag and unmarshals the result into dest.
// Returns the default value if the flag is not found.
func (c *Client) JSONVariation(key string, user User, dest interface{}, defaultValue interface{}) interface{} {
	result := c.evaluate(key, user)
	if result == nil {
		return defaultValue
	}
	// Re-marshal/unmarshal to populate dest
	data, err := json.Marshal(result)
	if err != nil {
		return defaultValue
	}
	if err := json.Unmarshal(data, dest); err != nil {
		return defaultValue
	}
	return result
}

// AllFlags evaluates all flags for a user and returns a map of flag key -> value.
func (c *Client) AllFlags(user User) map[string]interface{} {
	allConfigs := c.store.all()
	results := make(map[string]interface{}, len(allConfigs))

	getter := c.buildGetter(allConfigs)

	for key, fc := range allConfigs {
		ec := buildEvalConfig(fc)
		result := evaluate(ec, user, getter)
		results[key] = result.Value
	}

	return results
}

func (c *Client) evaluate(key string, user User) interface{} {
	fc, ok := c.store.get(key)
	if !ok {
		return nil
	}

	allConfigs := c.store.all()
	getter := c.buildGetter(allConfigs)

	ec := buildEvalConfig(fc)
	result := evaluate(ec, user, getter)
	return result.Value
}

func (c *Client) buildGetter(allConfigs map[string]FlagConfig) func(key string) *evalFlagConfig {
	return func(key string) *evalFlagConfig {
		fc, ok := allConfigs[key]
		if !ok {
			return nil
		}
		ec := buildEvalConfig(fc)
		return &ec
	}
}

// fetchFlags fetches all flag configurations from the server.
func (c *Client) fetchFlags() error {
	req, err := http.NewRequest("GET", c.config.BaseURL+"/api/sdk/flags", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.sdkKey)

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("server returned %d: %s", resp.StatusCode, string(body))
	}

	var configs []FlagConfig
	if err := json.NewDecoder(resp.Body).Decode(&configs); err != nil {
		return err
	}

	c.store.setAll(configs)
	log.Printf("[flags-sdk] loaded %d flags", len(configs))
	return nil
}
