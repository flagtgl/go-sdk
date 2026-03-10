package flags

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
)

type sseEvent struct {
	Type string
	Data string
}

// streamConnection manages an SSE connection with auto-reconnect.
type streamConnection struct {
	url     string
	sdkKey  string
	client  *http.Client
	onEvent func(sseEvent)
	stopCh  chan struct{}
}

func newStreamConnection(baseURL, sdkKey string, onEvent func(sseEvent)) *streamConnection {
	return &streamConnection{
		url:     baseURL + "/api/sdk/stream",
		sdkKey:  sdkKey,
		client:  &http.Client{Timeout: 0}, // No timeout for streaming
		onEvent: onEvent,
		stopCh:  make(chan struct{}),
	}
}

func (sc *streamConnection) start() {
	go sc.connectLoop()
}

func (sc *streamConnection) stop() {
	close(sc.stopCh)
}

func (sc *streamConnection) connectLoop() {
	backoff := time.Second

	for {
		select {
		case <-sc.stopCh:
			return
		default:
		}

		err := sc.connect()
		if err != nil {
			log.Printf("[flags-sdk] SSE connection error: %v, reconnecting in %v", err, backoff)
		}

		select {
		case <-sc.stopCh:
			return
		case <-time.After(backoff):
		}

		// Exponential backoff with cap
		backoff *= 2
		if backoff > 30*time.Second {
			backoff = 30 * time.Second
		}
	}
}

func (sc *streamConnection) connect() error {
	req, err := http.NewRequest("GET", sc.url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+sc.sdkKey)
	req.Header.Set("Accept", "text/event-stream")

	resp, err := sc.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("SSE stream returned status %d", resp.StatusCode)
	}

	scanner := bufio.NewScanner(resp.Body)
	var currentEvent sseEvent

	for scanner.Scan() {
		select {
		case <-sc.stopCh:
			return nil
		default:
		}

		line := scanner.Text()

		if line == "" {
			// Empty line = end of event
			if currentEvent.Type != "" || currentEvent.Data != "" {
				sc.onEvent(currentEvent)
				currentEvent = sseEvent{}
			}
			continue
		}

		if strings.HasPrefix(line, "event: ") {
			currentEvent.Type = strings.TrimPrefix(line, "event: ")
		} else if strings.HasPrefix(line, "data: ") {
			currentEvent.Data = strings.TrimPrefix(line, "data: ")
		}
	}

	return scanner.Err()
}

// handleSSEEvent processes incoming SSE events and updates the flag store.
func (c *Client) handleSSEEvent(event sseEvent) {
	switch event.Type {
	case "connected":
		log.Println("[flags-sdk] SSE connected")
	case "flag_update":
		var payload struct {
			FlagKey string `json:"flag_key"`
			Version int    `json:"version"`
		}
		json.Unmarshal([]byte(event.Data), &payload)
		log.Printf("[flags-sdk] flag updated: %s (v%d)", payload.FlagKey, payload.Version)
		// Re-fetch all flag configs to get the latest state
		c.fetchFlags()
	case "flag_delete":
		var payload struct {
			FlagKey string `json:"flag_key"`
		}
		json.Unmarshal([]byte(event.Data), &payload)
		log.Printf("[flags-sdk] flag deleted: %s", payload.FlagKey)
		c.store.delete(payload.FlagKey)
	case "segment_update":
		log.Println("[flags-sdk] segment updated, re-fetching flags")
		c.fetchFlags()
	}
}
