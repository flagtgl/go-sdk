# FlagTGL Go Server SDK

Go server SDK for [FlagTGL](https://flagtgl.com) feature flag management. Evaluates flags locally with zero latency using server-side evaluation and real-time SSE streaming.

## Installation

```bash
go get github.com/flagtgl/go-sdk
```

## Quick Start

```go
package main

import (
	"fmt"
	"log"

	flags "github.com/flagtgl/go-sdk"
)

func main() {
	client, err := flags.NewClient("sdk-srv-your-key", flags.Config{
		BaseURL: "https://flagtgl.com",
	})
	if err != nil {
		log.Fatal(err)
	}
	defer client.Close()

	user := flags.User{
		Key:        "user-123",
		Attributes: map[string]interface{}{"plan": "premium"},
	}

	enabled := client.BoolVariation("new-feature", user, false)
	fmt.Println("Feature enabled:", enabled)
}
```

## Features

- **Local evaluation** - flags are downloaded and evaluated locally for zero-latency decisions
- **Real-time streaming** - SSE streaming for instant flag updates
- **Targeting rules** - user targeting, percentage rollouts, prerequisites
- **Thread-safe** - safe for concurrent use across goroutines
- **Consistent bucketing** - MurmurHash3-based deterministic rollouts

## API Reference

### Client Creation

```go
client, err := flags.NewClient(sdkKey string, cfg flags.Config) (*flags.Client, error)
```

### Evaluation Methods

```go
client.BoolVariation(key string, user User, defaultValue bool) bool
client.StringVariation(key string, user User, defaultValue string) string
client.NumberVariation(key string, user User, defaultValue float64) float64
client.JSONVariation(key string, user User, dest interface{}, defaultValue interface{}) interface{}
client.AllFlags(user User) map[string]interface{}
```

### Configuration

```go
type Config struct {
    BaseURL        string        // Base URL of the FlagTGL server
    RequestTimeout time.Duration // HTTP request timeout (default: 10s)
    Streaming      bool          // Enable SSE streaming (default: true)
}
```

### User Context

```go
type User struct {
    Key        string
    Attributes map[string]interface{}
}
```

## Documentation

Full documentation available at [flagtgl.com/docs](https://flagtgl.com/docs).

## License

MIT
