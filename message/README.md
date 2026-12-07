# Message Package

The message codec: `BaseMessage`, the envelope that carries a typed payload with its type name, and `Decoder`,
which rebuilds the payload from the wire through a payload registry.

```go
import "github.com/c360studio/semengine/message"
```

## When a type travels in a BaseMessage

Only an input that reads without knowing which type will arrive takes a `BaseMessage`: graph-ingest's stream lane,
the object store's input, the rule message input. A subject whose type the subject fixes, such as a query verb or a
mutation operation, carries an exported struct declared beside the subject as plain JSON, and a KV record is its
bucket owner's struct. Registration is a separate question: an entity's message type is registered even when no
message carries it, because graph-ingest refuses to create an entity whose type its registry does not hold. The
`new-payload` skill (`.agents/skills/new-payload/SKILL.md`) has both rules and the steps for adding a payload type.

## Core Concepts

### Message Structure

Every SemEngine message consists of:

1. **Envelope** (`BaseMessage`): Polymorphic wrapper with type metadata
2. **Payload**: Concrete data implementing the Payload interface
3. **Behavioral Interfaces**: Optional capabilities for specialized processing

```text
┌─ BaseMessage ────────────────────────────┐
│ Type: "core.json.v1"                     │
│ PayloadData: <raw JSON>                  │
│ ├─ payloadInstance ─────────────────┐    │
│ │  GenericJSONPayload               │    │
│ │  ├─ Data: map[string]any          │    │
│ │  ├─ Implements: Payload           │    │
│ │  └─ Optionally: RuleReadable,     │    │
│ │                 Storable, etc.    │    │
│ └───────────────────────────────────┘    │
└──────────────────────────────────────────┘
```

### Type System

Payloads are identified by "domain.category.version" strings:

- `core.json.v1` - Generic JSON, the one type this package registers (`RegisterPayloads`)
- every other type is registered by the package that declares it, such as `storage/objectstore` or `pkg/lifecycle`,
  or by a consumer for its own domain

In Go, a payload's `Schema()` returns `message.Type`, an alias of `types.Type` from `pkg/types`, so payload code does
not import that package. Entity identifiers are `types.EntityID`; `message.ParseEntityID` returns one.

### Behavioral Interfaces

Optional capabilities that payloads can implement:

| Interface | Purpose | Methods | Use Case |
|-----------|---------|---------|----------|
| **IndexingProfiler** | Indexing profile hint | `IndexingProfile() string` | Embedding and clustering eligibility |
| **RuleReadable** | Fields rules may read | `RuleFields() map[string]any` | Rule conditions and substitutions |
| **RuleKeyed** | Entity whose rule state a message changes | `RuleEntityID() string` | Rule cooldowns, caps, `$state`, lifecycle actions |
| **Storable** | Entity with a storage reference | `EntityID()`, `Triples()`, `StorageRef()` | Graph storage of large payloads |

Processors type-assert to the specific behaviors they need, making components reusable across different payload types.

## Quick Start

### Creating Messages

```go
// Create a GenericJSON payload
payload := message.NewGenericJSON(map[string]any{
    "sensor_id": "temp-001",
    "temperature": 23.5,
    "unit": "celsius",
})

// Wrap in BaseMessage: type, payload, source
msg := message.NewBaseMessage(payload.Schema(), payload, "temperature-monitor")

// Serialize to JSON
data, err := json.Marshal(msg)
// Result: {"id":"…","type":{"domain":"core","category":"json","version":"v1"},
//          "payload":{"data":{"sensor_id":"temp-001"…}},
//          "meta":{"created_at":…,"received_at":…,"source":"temperature-monitor"}}
```

### Deserializing Messages

```go
// A Decoder resolves the "type" field against the registry it was built
// with; there is no global registry. Build the registry once at startup.
reg := payloadregistry.New()
if err := message.RegisterPayloads(reg); err != nil { // core.json.v1
    return err
}
decoder := message.NewDecoder(reg)

msg, err := decoder.Decode(data)
if err != nil {
    return err // malformed JSON, unregistered type, or a payload that does not fit it
}

// json.Unmarshal into a zero-value message.BaseMessage always fails: it has
// no registry to resolve the payload type.

// Access the payload
payload := msg.Payload()
if genericJSON, ok := payload.(*message.GenericJSONPayload); ok {
    if temperature, ok := number(genericJSON.Data["temperature"]); ok {
        fmt.Printf("Temperature: %.1f°C\n", temperature)
    }
}

// number reads a JSON number from GenericJSON data. A decoded payload holds a json.Number (its exact
// literal, so no integer is rounded); a payload built in process holds the Go number it was given.
// A missing key or a value that is not a number reports false.
func number(v any) (float64, bool) {
    switch n := v.(type) {
    case json.Number:
        f, err := n.Float64()
        return f, err == nil
    case float64:
        return n, true
    case int:
        return float64(n), true
    case int64:
        return float64(n), true
    }
    return 0, false
}
```

### Using Behavioral Interfaces

```go
// Check if payload declares the fields rules may read
if readable, ok := msg.Payload().(message.RuleReadable); ok {
    fields := readable.RuleFields()
    fmt.Printf("Rule fields: %v\n", fields)
}
```

## Payload Registry

There is no global registry. The application creates a `payloadregistry.Registry` (`payloadregistry.New()`),
registers its payload types on it, and builds a `message.Decoder` from it. The registry maps type identifiers to
factory functions:

When `Decoder.Decode` reads a message whose type is `core.json.v1`, it:

1. Looks up `core.json.v1` in the decoder's registry, and fails if it is not registered
2. Calls the factory to create an empty payload instance
3. Unmarshals the payload JSON into that instance, and fails if it does not fit
4. Returns a `*BaseMessage` holding the typed payload

This enables polymorphic deserialization without reflection or code generation.

## GenericJSON as the Fallback

`GenericJSONPayload` (`core.json.v1`) is the fallback for JSON whose shape is not known when the code is written:
outside input, or a transform the user configures. Code that builds a shape it knows registers a payload type
through the registry instead.

`Data` holds JSON-shaped values only: `map[string]any`, `[]any`, `string`, Go numbers, `json.Number`, `bool` and
`nil`, nested to any depth. Encoding refuses any other value (a struct, `time.Time`, a pointer, a typed map or
slice such as `map[string]string`) with an error naming its type and path, such as `data.a[2].b`. It also refuses a
string or key that is not valid UTF-8.

```go
// Wrap a JSON object from outside whose shape the code does not know.
func wrapExternal(body []byte, source string) (*message.BaseMessage, error) {
    var data map[string]any
    d := json.NewDecoder(bytes.NewReader(body))
    d.UseNumber() // keep each number's exact value, as a decoded core.json.v1 payload does
    if err := d.Decode(&data); err != nil {
        return nil, err
    }
    payload := message.NewGenericJSON(data)
    if err := payload.Validate(); err != nil { // a JSON null body gives nil data
        return nil, err
    }
    return message.NewBaseMessage(payload.Schema(), payload, source), nil
}

// Read a field a user-configured rule names, such as metrics.cpu > limit. The message may come
// from wrapExternal in the same process or off the wire; number (above) reads either.
func cpuAbove(msg *message.BaseMessage, limit float64) bool {
    genericJSON, ok := msg.Payload().(*message.GenericJSONPayload)
    if !ok {
        return false
    }
    metrics, ok := genericJSON.Data["metrics"].(map[string]any)
    if !ok {
        return false
    }
    cpu, ok := number(metrics["cpu"])
    return ok && cpu > limit
}
```

**When to use GenericJSON**:

- ✅ JSON from outside whose shape the code does not know
- ✅ User-configured transforms (filter, map) over such JSON

**When NOT to use GenericJSON**:

- ❌ Any shape the code builds from fields it knows: register a payload type
- ❌ Type-safe domain models
- ❌ Performance-critical paths (use typed payloads)

## Testing

### Testing Round-Trip Serialization

```go
func TestMessageRoundTrip(t *testing.T) {
    // Create original message
    original := message.NewGenericJSON(map[string]any{
        "test": "value",
        "number": 42,
    })
    originalMsg := message.NewBaseMessage(original.Schema(), original, "test")

    // Marshal to JSON
    data, err := json.Marshal(originalMsg)
    require.NoError(t, err)

    // Decode back through a registry holding core.json.v1
    reg := payloadregistry.New()
    require.NoError(t, message.RegisterPayloads(reg))
    reconstructed, err := message.NewDecoder(reg).Decode(data)
    require.NoError(t, err)

    // Verify type and payload
    assert.Equal(t, "core.json.v1", reconstructed.Type().Key())
    payload, ok := reconstructed.Payload().(*message.GenericJSONPayload)
    require.True(t, ok, "payload is %T", reconstructed.Payload())
    assert.Equal(t, "value", payload.Data["test"])
    assert.Equal(t, json.Number("42"), payload.Data["number"])
}
```

## Thread Safety

**Messages are immutable after creation**:

- `BaseMessage` fields set once during construction or unmarshaling
- Payload instances should be immutable or use copy-on-write
- Safe for concurrent reads from multiple goroutines
- **NOT safe** for concurrent modification

**The payload registry is thread-safe**:

- `payloadregistry.Registry` uses internal synchronization
- Safe to register types concurrently (at startup, before decoding)
- Safe to create payloads, and to share one `Decoder`, across goroutines

## Troubleshooting

### "unregistered payload type" Error

**Problem**: `Decoder.Decode` fails with "unregistered payload type: X.Y.Z"

**Solution**: Register the payload type on the registry the decoder was built from, before decoding:

```go
reg := payloadregistry.New()
if err := reg.Register(&payloadregistry.Registration{
    Domain:   "X",
    Category: "Y",
    Version:  "Z",
    Factory:  func() any { return &MyPayload{} },
}); err != nil {
    return err
}
decoder := message.NewDecoder(reg)
```

### Type Assertion Fails

**Problem**: Type assertion returns `ok=false`

**Debugging**:

```go
// Check actual type
payload := msg.Payload()
fmt.Printf("Payload type: %T\n", payload)
fmt.Printf("Payload type ID: %s\n", payload.Schema().String())

// Check behavioral interface
if _, ok := payload.(message.Storable); ok {
    fmt.Println("Payload IS Storable")
} else {
    fmt.Println("Payload is NOT Storable")
    // Check what interfaces it does implement
}
```

### JSON Deserialization Fails

**Problem**: `Decoder.Decode` succeeds but payload fields are zero-valued

**Cause**: JSON field names don't match struct tags

**Solution**: Ensure struct tags match JSON field names:

```go
// Wrong
type MyPayload struct {
    Value string // Missing json tag
}

// Correct
type MyPayload struct {
    Value string `json:"value"`
}
```

## Examples

- `base_message_test.go` - round-trip serialization, behavioral interfaces
- `generic_json_test.go` - GenericJSON usage, nested structures
- `behaviors.go` - behavioral interface definitions with documentation
