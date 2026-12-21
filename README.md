# GraphStructManager - Gremlin Query Builder [![Go Reference](https://pkg.go.dev/badge/github.com/jbrusegaard/graph-struct-manager.svg)](https://pkg.go.dev/github.com/jbrusegaard/graph-struct-manager) [![Documentation](https://img.shields.io/badge/docs-GSM--Documentation-blue)](https://jbrusegaard.github.io/GSM-Documentation/)

A type-safe, chainable query builder for Gremlin graph databases in Go. This ORM provides an intuitive interface for building and executing Gremlin queries with full type safety.

**Documentation:** <https://jbrusegaard.github.io/GSM-Documentation/> —
getting started, concept walkthroughs, task guides, the API reference, and
the Gremlin-to-GSM conversion guide.

## Table of Contents

- [Overview](#overview)
- [Setup](#setup)
  - [Custom Property Serialization](#custom-property-serialization)
  - [Custom Labels](#custom-labels)
  - [Customizing Last-Modified Tracking](#customizing-last-modified-tracking)
- [Working with Edges](#working-with-edges)
- [Database Configuration](#database-configuration)
  - [Database Driver Types](#database-driver-types)
  - [Custom ID Generator](#custom-id-generator)
- [Hooks](#hooks)
- [Transactions](#transactions)
- [Environment Variables](#environment-variables)
- [Query Builder Functions](#query-builder-functions)
  - [NewQuery](#newquery)
  - [Where](#where)
  - [WhereTraversal](#wheretraversal)
  - [AddSubTraversal](#addsubtraversal)
  - [Preload](#preload)
  - [Scopes](#scopes)
- [Labels](#labels)
- [Select](#select)
  - [Dedup](#dedup)
  - [Limit](#limit)
  - [Offset](#offset)
  - [OrderBy](#orderby)
  - [Find](#find)
  - [Take](#take)
  - [Count](#count)
  - [Id](#id)
  - [Delete](#delete)
  - [Update](#update)
  - [Updates](#updates)
  - [RemoveProperty](#removeproperty)
  - [RemoveProperties](#removeproperties)
- [Complete Examples](#complete-examples)
- [Comparison Operators](#comparison-operators)

## Overview

The query builder uses Go generics to provide type-safe operations on vertex types that implement the `VertexType` interface and edge types that implement the `EdgeType` interface. All functions are chainable, allowing for fluent query construction.

## Requirements

- Go 1.27+
- Gremlin 3.7.4

## Setup

First, define your vertex struct with the required gremlin tags shown below. By default, the vertex label will be your struct name converted to lower snake case. So for this example the created vertex label would be `test_vertex`.
The GSM expects that gsmtypes.Vertex will be set as an anonymous struct on the struct in which you are creating a vertex.
```go
type TestVertex struct {
    gsmtypes.Vertex                               // Anonymous embedding required
    Name        string   `gremlin:"name"`      // Field with gremlin tag
    Age         int      `gremlin:"age"`
    Email       string   `gremlin:"email"`
    Tags        []string `gremlin:"tags"`
}
```

### Capturing unmapped properties

Gremlin is schema-less, so results can include properties not represented in your struct. To preserve
them, implement `gsmtypes.UnmappedPropertiesType` to receive unmapped properties during result
unpacking.

```go
type User struct {
    gsmtypes.Vertex
    Name     string         `gremlin:"name"`
    Email    string         `gremlin:"email"`
    Unmapped map[string]any `gremlin:"-"`
}

func (u *User) SetUnmappedProperties(props map[string]any) {
    u.Unmapped = props
}
```

All properties returned by Gremlin that do not match a `gremlin` or `gremlinSubTraversal` tag will
be collected into the map you set in `SetUnmappedProperties(map[string]any)`. When this interface
is implemented, GSM avoids auto-selecting fields so that all properties are returned, then calls
`SetUnmappedProperties` during unpacking.

### Using omitempty

The `omitempty` option can be added to gremlin tags to skip fields with zero values when creating or updating vertices. This is similar to how JSON's `omitempty` works.

**Syntax:**
```go
type User struct {
    gsmtypes.Vertex
    Name        string  `gremlin:"name"`                    // Always included
    Email       string  `gremlin:"email,omitempty"`         // Omit if empty string
    Age         int     `gremlin:"age,omitempty"`           // Omit if zero
    IsActive    bool    `gremlin:"is_active,omitempty"`     // Omit if false
    Tags        []string `gremlin:"tags,omitempty"`         // Omit if empty slice
    Metadata    *string  `gremlin:"metadata,omitempty"`     // Omit if nil
}
```

**When a field is omitted:**
- Empty strings (`""`)
- Zero numbers (`0`, `0.0`)
- False booleans (`false`)
- Nil pointers (a non-nil pointer to a zero value, e.g. `&false`, counts as set and is written)
- Nil slices and maps (empty non-nil slices and maps are written)
- Any type with a zero value

**When to use omitempty:**
- Optional fields that should not create properties in the graph when empty
- Reducing graph storage by not storing empty/default values
- When you want to distinguish between "not set" and "set to zero value"
- Fields that are populated conditionally

**Example:**
```go
// Create user with only non-empty fields
newUser := User{
    Name:  "John Doe",
    Email: "john@example.com",
    // Age is 0 (zero value) - will be omitted if has omitempty
    // IsActive is false (zero value) - will be omitted if has omitempty
    // Tags is nil - will be omitted if has omitempty
}

err := driver.Create(db, &newUser)
// Only "name" and "email" properties will be created in the graph
// (assuming other fields have omitempty)
```

### Custom Property Serialization

Gremlin property values must be primitives, so types it cannot store natively (maps, nested
structs, ...) need to be converted to a string before they are written. Implement
`gsmtypes.SerializerType` and `gsmtypes.DeserializerType` on a field's type to control how its
value is stored and loaded:

```go
type SerializerType interface {
    SerializeGremlinValue() (string, error)
}

type DeserializerType interface {
    DeserializeGremlinValue(value any) error
}
```

For example, a map alias can be persisted as a JSON string and converted back automatically
when results are unpacked:

```go
type Attributes map[string]string

func (a Attributes) SerializeGremlinValue() (string, error) {
    encoded, err := json.Marshal(a)
    if err != nil {
        return "", err
    }
    return string(encoded), nil
}

// DeserializeGremlinValue must use a pointer receiver so it can populate the value.
func (a *Attributes) DeserializeGremlinValue(value any) error {
    encoded, ok := value.(string)
    if !ok {
        return fmt.Errorf("expected string, got %T", value)
    }
    return json.Unmarshal([]byte(encoded), a)
}

type Server struct {
    gsmtypes.Vertex
    Name       string     `gremlin:"name"`
    Attributes Attributes `gremlin:"attributes"`
}

server := Server{
    Name:       "web-1",
    Attributes: Attributes{"env": "prod", "region": "us-east-1"},
}
err := driver.Create(db, &server)      // attributes stored as `{"env":"prod","region":"us-east-1"}`

loaded, err := driver.Model[Server](db).ID(server.ID)
// loaded.Attributes == Attributes{"env": "prod", "region": "us-east-1"}
```

**Where serialization applies:**
- `Create` / `Save` / `SaveEdge` / `CreateEdge`: tagged fields whose type implements
  `SerializerType` are serialized before being written
- `Query.Update` / `Query.Updates`: values implementing `SerializerType` are serialized before
  being written
- `Query.Where`: condition values implementing `SerializerType` are serialized so equality
  checks match the stored representation
- `Find` / `Take` / `ID` / `Preload`: stored values are passed to `DeserializeGremlinValue` on
  fields whose type implements `DeserializerType`

**Notes:**
- Both value and pointer receivers work for `SerializeGremlinValue`; `DeserializeGremlinValue`
  must use a pointer receiver so it can populate the field
- Pointer fields (e.g. `*Attributes`) are supported: nil pointers are skipped on write and the
  field is allocated automatically on read
- `omitempty` is evaluated against the original value, before serialization
- Serialization and deserialization errors abort the operation and are returned with the
  property name wrapped in the error

### Custom Labels

You can provide a custom label for your vertex by implementing the `Label()` method on your struct. This is useful when you need a specific label that differs from the normalized struct name, or when you want more control over the label format.

**Example with custom label:**
```go
type User struct {
    gsmtypes.Vertex
    Name  string `gremlin:"name"`
    Email string `gremlin:"email"`
}

// Custom label implementation - supports both value and pointer receivers
func (u User) Label() string {
    return "custom_user_label"
}

// Or with pointer receiver:
// func (u *User) Label() string {
//     return "custom_user_label"
// }
```

**When to use custom labels:**
- When you need a specific label format that doesn't match the struct name pattern
- When migrating from existing graph databases with established label conventions
- When you want shorter or more descriptive labels than the auto-generated ones
- When working with multiple structs that should share the same label

**Default behavior:**
If you don't implement `Label()`, or if `Label()` returns an empty string, the system will automatically use the struct name normalized to snake_case (e.g., `MyCustomVertex` → `my_custom_vertex`). This ensures backward compatibility with existing code.

### Customizing Last-Modified Tracking

By default, GSM automatically refreshes the `last_modified` property whenever a vertex or edge is created (`Create`/`CreateEdge`/`Save`/`SaveEdge`) or updated (`Save`, `SaveEdge`, `Update`, `Updates`). You can rename this property, or disable the automatic tracking entirely, per model by implementing `gsmtypes.LastModifiedPropertyType`:

```go
type LastModifiedPropertyType interface {
    LastModifiedProperty() string
}
```

**Renaming the tracked property:**
```go
type Article struct {
    gsmtypes.Vertex
    Title     string    `gremlin:"title"`
    UpdatedAt time.Time `gremlin:"updated_at"`
}

// Query.Update/Query.Updates will refresh "updated_at" instead of "last_modified"
func (a *Article) LastModifiedProperty() string {
    return "updated_at"
}
```

**Disabling tracking for legacy schemas:**

Legacy data schemas can reject writes that contain unexpected properties. Return an empty string to stop GSM from ever writing a last-modified property on its own:

```go
type LegacyRecord struct {
    ID   any    `gremlin:"id"`
    Name string `gremlin:"name"`
}

// ... implement the gsmtypes.VertexType methods ...

// Disable automatic last-modified tracking for this model only
func (r *LegacyRecord) LastModifiedProperty() string {
    return ""
}
```

Edge models opt out the same way:

```go
type SubscribesTo struct {
    gsmtypes.Edge
    Weight float64 `gremlin:"weight"`
}

// CreateEdge/SaveEdge will never write a last_modified property for this edge
func (s *SubscribesTo) LastModifiedProperty() string {
    return ""
}
```

With tracking disabled:
- `Create`, `Save`, `CreateEdge` and `SaveEdge` no longer call `SetVertexLastModified`/`SetEdgeLastModified` automatically, so only values you set explicitly are persisted (through the model's `gremlin` tags).
- A zero (never-set) `last_modified` field is skipped on struct-based writes even when it is tagged — models embedding `gsmtypes.Vertex`/`gsmtypes.Edge` no longer persist `0001-01-01T00:00:00Z` behind your back, so tracking can be disabled for edge models the same way as for vertex models. Fields whose type implements `gsmtypes.SerializerType` are exempt: their value always goes through the serializer, zero included.
- `Query.Update`/`Query.Updates` no longer inject a last-modified property into the update traversal.

**Important notes:**
- Models that don't implement the interface keep the default `last_modified` behavior, so existing code is unaffected.
- The property is resolved once per model type from a zero value and cached; the implementation must return a constant that does not depend on receiver state.
- For struct-based writes (`Create`/`Save`), the persisted property name always comes from the field's `gremlin` tag. If you rename the tracked property, also override `SetVertexLastModified`/`GetVertexLastModified` to use your custom field, or avoid embedding `gsmtypes.Vertex`'s `last_modified` tag. Either way, a zero `last_modified` field is skipped on struct-based writes whenever it is not the tracked property, so an overridden setter never leaves a `0001-01-01T00:00:00Z` property behind.

### Custom IDs

By default, the graph database automatically generates unique IDs for new vertices. However, you can provide a custom ID by setting the `ID` field in your struct before calling the `Create` function. This is useful when you need to maintain specific ID formats or integrate with existing systems.

**Example with custom ID:**
```go
type User struct {
    gsmtypes.Vertex
    Name  string `gremlin:"name"`
    Email string `gremlin:"email"`
}

// Create user with custom ID
newUser := User{
    Name:  "John Doe",
    Email: "john@example.com",
}
newUser.ID = "custom-user-123" // Set custom ID

err := driver.Create(db, &newUser)
if err != nil {
    log.Fatal(err)
}
// The vertex will be created with ID "custom-user-123"
```

**When to use custom IDs:**
- When integrating with external systems that have their own ID schemes
- When you need predictable or human-readable IDs
- When migrating data from other databases and need to preserve original IDs
- When implementing specific ID formats (e.g., UUIDs, prefixed IDs)

**Important notes:**
- If no ID is set, the database will automatically generate one
- Custom IDs must be unique within the graph
- The ID type can be string, int, or any type supported by your graph database

## Working with Edges

Edges are first-class models, just like vertices. Define an edge struct by embedding `gsmtypes.Edge` anonymously and tagging properties with `gremlin` tags. By default the edge label is the struct name converted to lower snake case (`SubscribesTo` becomes `subscribes_to`); implement `Label() string` to override it, exactly like vertices.

```go
type SubscribesTo struct {
    gsmtypes.Edge                      // Anonymous embedding required
    Weight float64 `gremlin:"weight"`
    Notes  string  `gremlin:"notes,omitempty"`
}
```

### Creating Edges

`CreateEdge` creates an edge between two vertices. The `from` and `to` endpoints can be GSM vertex structs (their IDs are used) or raw vertex IDs:

```go
person := Person{Name: "alice"}
_ = driver.Create(db, &person)
topic := Topic{Title: "graphs"}
_ = driver.Create(db, &topic)

sub := SubscribesTo{Weight: 1.5}
err := driver.CreateEdge(db, &sub, &person, &topic)   // person -[subscribes_to]-> topic
// or with raw IDs:
err = driver.CreateEdge(db, &sub, person.ID, topic.ID)
```

Like vertex `Create`, `CreateEdge`:
- Stamps `created_at` and `last_modified` (rename or disable last-modified tracking via `gsmtypes.LastModifiedPropertyType`)
- Runs `BeforeCreate`/`AfterCreate` hooks
- Writes the generated edge ID back to the struct (`sub.ID`)
- Uses the driver's `IDGenerator` for custom edge IDs when configured

### Saving Edges

`SaveEdge` creates the edge when its ID is unset, otherwise it updates the existing edge's properties in place:

```go
sub.Weight = 3.0
err := driver.SaveEdge(db, &sub, &person, &topic) // updates the existing edge
```

Gremlin cannot re-point an existing edge, so the endpoints are only used on create; updates match the edge by ID and label and leave its endpoints untouched. To move a relationship, delete the edge and create a new one.

### Querying Edges

Prefer `Edge[E]` when querying edges — it matches `CreateEdge`/`SaveEdge` and fails fast if `E` is not an edge type. `Model[E]` still works for edge types via schema detection, but `Edge` makes the element kind explicit. Because the struct embeds `gsmtypes.Edge`, the query traverses `g.E()` instead of `g.V()`:

```go
// Find, Take, ID, Count
heavy, err := driver.Edge[SubscribesTo](db).
    Where("weight", comparator.GT, 2.0).
    OrderBy("weight", driver.Desc).
    Find()

sub, err := driver.Edge[SubscribesTo](db).ID(edgeID)

// Targeted property updates and removals
err = driver.Edge[SubscribesTo](db).
    Where("weight", comparator.GT, 2.0).
    Updates(map[string]any{"notes": "heavy subscription"})

err = driver.Edge[SubscribesTo](db).RemoveProperty("notes")

// Delete matching edges
err = driver.Edge[SubscribesTo](db).
    Where("weight", comparator.LT, 0.1).
    Delete()
```

### Querying a Vertex's Edges

Use `From` and `To` to query the edges attached to a specific vertex. Both accept a GSM vertex struct (its ID is used) or a raw vertex ID, and both start the traversal at that vertex (`g.V(id).OutE()` / `g.V(id).InE()`) instead of scanning every edge, so they are also the fast way to run these queries:

```go
// All subscriptions leaving a person
subs, err := driver.Edge[SubscribesTo](db).From(&person).Find()

// All subscriptions arriving at a topic
subs, err = driver.Edge[SubscribesTo](db).To(&topic).Find()

// The edge(s) between a specific pair of vertices
sub, err := driver.Edge[SubscribesTo](db).From(&person).To(&topic).Take()

// Chain with the rest of the query builder as usual
err = driver.Edge[SubscribesTo](db).From(&person).To(&topic).Delete() // unsubscribe
heavy, err := driver.Edge[SubscribesTo](db).
    From(&person).
    Where("weight", comparator.GT, 2.0).
    Find()
```

`From`/`To` are only valid on edge queries and cannot be combined with `PreQuery` (for traversal starts these steps don't cover, build the start yourself with `PreQuery`, e.g. `PreQuery(db.G().V(id).BothE())` for edges in either direction).

To find the vertices an edge connects, use a raw traversal: `db.G().E(edgeID).OutV()` / `db.G().E(edgeID).InV()`.

**Important notes:**
- Edge properties are single-valued in Gremlin, so no cardinality is applied when writing them. Slice fields are written as a single list value, which is backend-dependent (TinkerGraph accepts lists; Neptune does not)
- `Preload` is not supported on edge queries; preload related vertices from a vertex query instead
- `last_modified` is refreshed by `SaveEdge`, `Update`/`Updates`, and `RemoveProperty`/`RemoveProperties`, the same as vertices

## Hooks

Implement hook interfaces on your vertex or edge types to run logic before/after create or update.
Hooks receive the `*GremlinDriver` used for the operation and can abort by returning an error.

**Available hooks:**
- `BeforeCreate(db *GremlinDriver) error`
- `AfterCreate(db *GremlinDriver) error`
- `BeforeUpdate(db *GremlinDriver) error`
- `AfterUpdate(db *GremlinDriver) error`
- `AfterFind(db *GremlinDriver) error`

**Order of execution:**
- `Create` calls `BeforeCreate`, writes the vertex, sets `ID/CreatedAt/LastModified`, then `AfterCreate`.
- `Save` uses `BeforeCreate`/`AfterCreate` when `ID` is empty, otherwise uses `BeforeUpdate`/`AfterUpdate`, writes the changes, and updates `LastModified`.
- Automatic `LastModified` stamping is skipped for models that disable it via [`gsmtypes.LastModifiedPropertyType`](#customizing-last-modified-tracking).
- `Find`/`Take`/`ID` call `AfterFind` on each loaded vertex before returning.

**Example:**
```go
type User struct {
    gsmtypes.Vertex
    Name   string `gremlin:"name"`
    Status string `gremlin:"status"`
}

func (u *User) BeforeCreate(db *driver.GremlinDriver) error {
    if u.Name == "" {
        return errors.New("name is required")
    }
    u.Status = "active"
    return nil
}

func (u *User) AfterCreate(db *driver.GremlinDriver) error {
    // e.g. enqueue an event
    return nil
}

func (u *User) BeforeUpdate(db *driver.GremlinDriver) error {
    if u.ID == nil {
        return errors.New("missing id")
    }
    return nil
}

func (u *User) AfterUpdate(db *driver.GremlinDriver) error {
    return nil
}
```

## Transactions

Run multiple operations atomically with `Transaction`. The callback receives a
`*GremlinDriver` bound to the transaction, so all generic functions
(`Create`, `Save`, `Model[T]`, `Where[T]`, etc.) work inside it unchanged.
If the callback returns an error (or panics), the transaction is rolled back;
otherwise it is committed automatically.

```go
err := db.Transaction(func(tx *driver.GremlinDriver) error {
    user := User{Name: "alice"}
    if err := driver.Create(tx, &user); err != nil {
        return err // rolls back
    }

    account := Account{Owner: user.Name, Balance: 100}
    if err := driver.Create(tx, &account); err != nil {
        return err // rolls back, user is not persisted either
    }

    return nil // commits
})
```

For manual control, use `Begin`/`Commit`/`Rollback`:

```go
tx, err := db.Begin()
if err != nil {
    return err
}

if err := driver.Create(tx, &user); err != nil {
    _ = tx.Rollback()
    return err
}

if err := tx.Commit(); err != nil {
    return err
}
```

**Notes:**
- Nested transactions are not supported; calling `Begin` (or `Transaction`) on a
  transaction-bound driver returns `ErrNestedTransaction`.
- `Commit`/`Rollback` on a non-transaction driver return `ErrNotInTransaction`.
- `InTransaction()` reports whether a driver is bound to a transaction.
- Transaction support depends on the backing graph database. Plain TinkerGraph
  does not support transactions — use a transaction-capable graph such as
  `TinkerTransactionGraph` (TinkerPop 3.7+), JanusGraph, or Neptune. The
  bundled `docker-compose.yml` dev server is configured with
  `TinkerTransactionGraph`.

Import the necessary packages and connect to your Gremlin database:

```go
import (
    "github.com/jbrusegaard/graph-struct-manager/gremlin/driver"
    "github.com/jbrusegaard/graph-struct-manager/comparator"
    // ... other imports
)

db, err := driver.Open("ws://localhost:8182")
if err != nil {
    log.Fatal(err)
}
defer db.Close()
```

## Database Configuration

The `Open` function accepts an optional configuration parameter that allows you to customize the database driver behavior. You can specify the database driver type and provide a custom ID generator function.

### Configuration Options

```go
type Config struct {
    Driver      DatabaseDriver  // Database driver type (Gremlin or Neptune)
    IDGenerator func() any      // Custom ID generator function
    Logger      log.Logger      // Custom logger (optional, defaults to the built-in logger)
}
```

### Database Driver Types

GraphStructManager supports multiple database backends:

- **`driver.Gremlin`** (default) - Standard Apache TinkerPop Gremlin Server
- **`driver.Neptune`** - AWS Neptune with Neptune-specific optimizations for handling slices and maps

#### Slice storage

A non-empty slice field on a vertex is stored as one property per element. `Create`, `Save`, `Update`, and `Updates` all write the same shape:

- `driver.Gremlin`: `property(list, 'tags', 'x').property(list, 'tags', 'y')`
- `driver.Neptune`: `property(set, 'tags', 'x').property(set, 'tags', 'y')`

`Save` and `Update` remove the old elements first. A pointer element is stored by value. A nil element is not stored.

Empty and nil slices:

- `driver.Gremlin`: `Save` writes an empty or nil slice as one property that holds an empty list. It loads as an empty slice. `Update` with an empty or nil slice removes the property. The field then loads as nil.
- `driver.Neptune`: an empty or nil slice writes no property.

Special values with `driver.Gremlin`:

- A slice with `uint8` elements (`[]byte`, `json.RawMessage`, other named byte slices) is binary data. It is stored as one single-cardinality property.
- A slice that has a slice or an array as an element (for example `[]any{[]any{1, 2}}`) is stored as one single-cardinality property. One property per element cannot keep the nesting when it loads.
- A `uuid.UUID` is an array, but gremlin-go writes it as one value. A slice of UUIDs is stored per element.

`driver.Neptune` stores every slice as a set. Repeated elements are stored once, and the order is not kept. This also applies to a `[]byte`, which is stored per byte. Do not store binary data in a slice field with `driver.Neptune`.

Queries on a slice field:

- Each comparison matches a vertex if one element matches.
- `comparator.EQ` tests membership: `Where("tags", comparator.EQ, "x")`.
- `comparator.CONTAINS` is a substring test on each element.
- `comparator.NEQ` and `comparator.WITHOUT` do not exclude a vertex that holds the value, because another element can match. To exclude it, use `WhereTraversal(gremlingo.T__.Not(gremlingo.T__.Has("tags", "x")))`.
- `Where` with a whole slice (`Where("tags", comparator.EQ, []string{"x", "y"})`) does not match. Compare one element, or use `comparator.IN` to match any of several values.
- `RawQuery.Next` returns one element for a slice property. Use `Find` or `Take` to load the whole slice.

Known limitation: a slice in a field with the declared type `any` is stored per element like any other slice. A one-element slice then loads back as a single value, not as a slice. Use a field with a slice type.

Data from earlier releases: `Save` and `Create` with `driver.Gremlin` stored a slice as one property that holds the whole list. This data loads correctly. `Where` on one element does not match it. The next `Save` of the vertex, or an `Update` of that field, writes the per-element shape.

**Example:**

```go
// Connect with default Gremlin driver
db, err := driver.Open("ws://localhost:8182")

// Connect with explicit Gremlin driver
db, err := driver.Open("ws://localhost:8182", driver.Config{
    Driver: driver.Gremlin,
})

// Connect to AWS Neptune
db, err := driver.Open("wss://your-neptune-endpoint:8182", driver.Config{
    Driver: driver.Neptune,
})
```

**When to specify the driver:**
- Use `driver.Gremlin` for standard TinkerPop Gremlin Server, JanusGraph, or other Gremlin-compatible databases
- Use `driver.Neptune` when connecting to AWS Neptune to enable Neptune-specific property handling for collections

### Custom ID Generator

By default, the graph database automatically generates unique IDs for new vertices. You can provide a custom ID generator function in the configuration to control how IDs are generated for all vertices created through the driver.

**Signature:**
```go
IDGenerator func() any
```

The function should return a unique identifier of any type supported by your graph database (string, int, UUID, etc.).

**Examples:**

```go
import (
    "github.com/google/uuid"
    "github.com/jbrusegaard/graph-struct-manager/gremlin/driver"
)

// Use UUID v4 for all new vertices
db, err := driver.Open("ws://localhost:8182", driver.Config{
    IDGenerator: func() any {
        return uuid.New().String()
    },
})

// Use custom prefixed IDs
var counter int64
db, err := driver.Open("ws://localhost:8182", driver.Config{
    IDGenerator: func() any {
        counter++
        return fmt.Sprintf("vertex-%d", counter)
    },
})

// Use timestamp-based IDs
db, err := driver.Open("ws://localhost:8182", driver.Config{
    IDGenerator: func() any {
        return time.Now().UnixNano()
    },
})

// Combine driver type and ID generator
db, err := driver.Open("wss://neptune-endpoint:8182", driver.Config{
    Driver: driver.Neptune,
    IDGenerator: func() any {
        return uuid.New().String()
    },
})
```

**When to use a custom ID generator:**
- When you need consistent ID formats across all vertices (e.g., all UUIDs)
- When integrating with external systems that expect specific ID schemes
- When you want readable or predictable IDs for debugging
- When implementing distributed systems that require globally unique IDs

**Important notes:**
- The ID generator is called for every `Create` operation
- The function must return unique values to avoid conflicts
- If `IDGenerator` is `nil` (default), the database will auto-generate IDs
- The generator function should be thread-safe if used in concurrent environments
- Individual vertices can still override the ID by setting the `ID` field before calling `Create` (see [Custom IDs](#custom-ids) section)

### Custom Logger

By default the driver logs through a built-in logger whose level is controlled by the [`GSM_LOG_LEVEL`](#gsm_log_level) environment variable. If you want to route the driver's logs through your own logging stack (similar to [GORM's logger](https://gorm.io/docs/logger.html)), you can provide any value that satisfies the `log.Logger` interface via `Config.Logger`.

**Interface:**

```go
// github.com/jbrusegaard/graph-struct-manager/log
type Logger interface {
    Debugf(format string, args ...any)
    Infof(format string, args ...any)
    Warnf(format string, args ...any)
    Errorf(format string, args ...any)
}
```

The interface is printf-style. The default logger is backed by the standard library's [`log/slog`](https://pkg.go.dev/log/slog) using a built-in colorized handler (`log.ColorHandler`). Colors are enabled automatically when stdout is a terminal and the `NO_COLOR` environment variable is unset. Most logging libraries can be adapted with a thin wrapper.

**Using your own `*slog.Logger`:**

```go
import (
    "log/slog"
    "os"

    gsmlog "github.com/jbrusegaard/graph-struct-manager/log"
    gsmdriver "github.com/jbrusegaard/graph-struct-manager/gremlin/driver"
)

handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug})
db, err := gsmdriver.Open("ws://localhost:8182", gsmdriver.Config{
    Logger: gsmlog.NewSlogLogger(slog.New(handler)),
})
```

**Example (wrapping the standard library logger):**

```go
import (
    "log"

    gsmdriver "github.com/jbrusegaard/graph-struct-manager/gremlin/driver"
)

type stdLogger struct{ l *log.Logger }

func (s stdLogger) Debugf(format string, args ...any) { s.l.Printf("DEBUG "+format, args...) }
func (s stdLogger) Infof(format string, args ...any)  { s.l.Printf("INFO "+format, args...) }
func (s stdLogger) Warnf(format string, args ...any)  { s.l.Printf("WARN "+format, args...) }
func (s stdLogger) Errorf(format string, args ...any) { s.l.Printf("ERROR "+format, args...) }

db, err := gsmdriver.Open("ws://localhost:8182", gsmdriver.Config{
    Logger: stdLogger{l: log.Default()},
})
```

**When to use a custom logger:**
- When you want driver logs to flow through your application's existing logging pipeline
- When you need structured logging or a specific output format/destination
- When integrating with log aggregation tooling

> If `Logger` is `nil` (default), the built-in logger is used and its verbosity is controlled by `GSM_LOG_LEVEL`.

## Environment Variables

GraphStructManager supports the following environment variables for configuration and debugging:

### GSM_LOG_LEVEL

Controls the logging level for the library. Available values:
- `debug` - Most verbose logging
- `info` - Standard informational logging (default)
- `warn` - Warning messages only
- `error` - Error messages only
- `fatal` - Fatal errors only

**Example:**
```bash
export GSM_LOG_LEVEL=debug
```

### NO_COLOR

When set to any non-empty value, disables colorized output in the default logger. Color is otherwise enabled automatically when logs are written to a terminal. See [no-color.org](https://no-color.org/).

**Example:**
```bash
export NO_COLOR=1
```

### GSM_DEBUG

When set to `true`, every traversal GraphStructManager executes is logged beforehand — queries (`Find`/`Take`/`Count`/`ID`), creates, updates, property removals, deletes and raw label queries.

The logged string is produced by the Gremlin driver's translator from the traversal bytecode the driver already tracks, so it matches what is sent to the server, including steps the library adds internally (`valueMap` projections, preloads, cardinality writes, last-modified stamps). This makes it the place to look when a query does not behave as expected.

The variable is read when a driver is opened, so set it before calling `driver.Open`.

**Example:**
```bash
export GSM_DEBUG=true
```

**Output example:**
```
INFO Running Query: g.V().hasLabel('person').has('name','John').limit(1).valueMap(true,'id','created_at').by(choose(count(local).is(eq(1)),unfold(),identity()))
```

## Query Builder Functions

### NewQuery[T]

Creates a new query builder for the specified vertex type.

**Signature:**
```go
func NewQuery[T VertexType](db *GremlinDriver) *Query[T]
```

**Usage:**
```go
// Create a new query builder for TestVertex
query := driver.NewQuery[TestVertex](db)

// Or use the convenience function
query := driver.Model[TestVertex](db)
```

### Where

Adds a condition to the query using comparison operators.

**Signature:**
```go
func (q *Query[T]) Where(field string, operator comparator.Comparator, value any) *Query[T]
```

**Examples:**
```go
// Equal comparison
users := driver.Model[TestVertex](db).Where("name", comparator.EQ, "John")

// Not equal
users := driver.Model[TestVertex](db).Where("age", comparator.NEQ, 25)

// Greater than
users := driver.Model[TestVertex](db).Where("age", comparator.GT, 18)

// Greater than or equal
users := driver.Model[TestVertex](db).Where("age", comparator.GTE, 21)

// Less than
users := driver.Model[TestVertex](db).Where("age", comparator.LT, 65)

// Less than or equal
users := driver.Model[TestVertex](db).Where("age", comparator.LTE, 30)

// In array
users := driver.Model[TestVertex](db).Where("name", comparator.IN, []any{"John", "Jane", "Bob"})

// Contains (for string fields)
users := driver.Model[TestVertex](db).Where("email", comparator.CONTAINS, "@gmail.com")

// Without (exclude values from array)
users := driver.Model[TestVertex](db).Where("status", comparator.WITHOUT, []any{"banned", "suspended"})

// Chain multiple conditions
users := driver.Model[TestVertex](db).
    Where("age", comparator.GT, 18).
    Where("email", comparator.CONTAINS, "@company.com")
```

A condition on `"id"` compares the element ID (a `hasId` step) for every operator, on vertices and
edges: `Where("id", comparator.IN, ids)` selects exactly those elements. `CONTAINS` on `"id"`
matches part of the string form of the ID. `GT`, `GTE`, `LT` and `LTE` on `"id"` compare a number as a number and a
string as text (`"k10"` is before `"k2"`), so give the value in the type of the stored ID.

`Where` rejects an operator that is not in the list above (the aliases `"eq"`, `"neq"`, `"gt"`,
`"gte"`, `"lt"` and `"lte"` are also accepted). It also rejects `CONTAINS` with a value that is not
a string after serialization. A named string type and a non-nil `*string` are accepted.
For a slice value, the error tells you to use `comparator.EQ` to match an element of a slice field.
`IN` and `WITHOUT` follow a non-nil pointer to a slice; a nil pointer is an error. An empty list
and a `nil` value are also errors, so check for an empty list before the query.
`WhereTraversal(nil)` and `PreQuery(nil)` are also errors. The query keeps the first error. The
terminal methods (`Find`, `Take`, `Count`, `Delete`, `Updates`, and so on) then return the error
and send no traversal. `BuildQuery` returns nil when the query has any error (also from `Edge`,
`From`, `To` and `Preload`); check `Query.Err()` first:

```go
q := driver.Model[TestVertex](db).Where("name", "like", "J")
if err := q.Err(); err != nil {
    return err // where name: operator "like": unsupported operator
}
traversal := q.BuildQuery()
```

### WhereTraversal

Adds a custom Gremlin traversal condition for advanced queries.

**Signature:**
```go
func (q *Query[T]) WhereTraversal(traversal *gremlingo.GraphTraversal) *Query[T]
```

**Examples:**
```go
// Custom traversal with has step
users := driver.Model[TestVertex](db).
    WhereTraversal(gremlingo.T__.Has("name", "John"))

// Complex traversal
users := driver.Model[TestVertex](db).
    WhereTraversal(gremlingo.T__.Has("age", gremlingo.P.Between(25, 35)))

// Combine with regular Where conditions
users := driver.Model[TestVertex](db).
    Where("name", comparator.EQ, "John").
    WhereTraversal(gremlingo.T__.Has("email", gremlingo.P.StartingWith("j")))
```

### AddSubTraversal

Allows you to pass sub traversals that will be executed and mapped to struct fields based on their gremlin tags. This is useful when you need to fetch related data or perform complex traversals that should populate specific fields in your struct.

**Signature:**
```go
func (q *Query[T]) AddSubTraversal(gremlinTag string, traversal *gremlingo.GraphTraversal) *Query[T]
```

**How it works:**
- The `gremlinTag` parameter must match a `gremlin` tag on a field in your struct
- The `traversal` is executed as part of the query and its result is projected
- The result from the subtraversal is automatically mapped to the struct field with the matching gremlin tag

**Examples:**

```go
// Define a struct with a field that will be populated by a subtraversal
type User struct {
    gsmtypes.Vertex
    Name        string   `gremlin:"name"`
    Email       string   `gremlin:"email"`
    FriendCount int      `gremlinSubTraversal:"friend_count"`  // Will be populated by subtraversal
    Friends     []string `gremlinSubTraversal:"friends"`        // Another subtraversal field
}

// Get user with friend count using a subtraversal
user, err := driver.Model[User](db).
    Where("email", comparator.EQ, "john@example.com").
    AddSubTraversal("friend_count", gremlingo.T__.Out("friends").Count()).
    Take()

// Get user with list of friend names
user, err := driver.Model[User](db).
    Where("email", comparator.EQ, "john@example.com").
    AddSubTraversal("friends", gremlingo.T__.Out("friends").Values("name").Fold()).
    Take()

// Multiple subtraversals for different fields
user, err := driver.Model[User](db).
    Where("email", comparator.EQ, "john@example.com").
    AddSubTraversal("friend_count", gremlingo.T__.Out("friends").Count()).
    AddSubTraversal("friends", gremlingo.T__.Out("friends").Values("name").Fold()).
    Take()

// Complex subtraversal - get average age of friends
type UserWithStats struct {
    gsmtypes.Vertex
    Name           string  `gremlin:"name"`
    AvgFriendAge   float64 `gremlinSubTraversal:"avg_friend_age"`  // Populated by subtraversal
}

user, err := driver.Model[UserWithStats](db).
    Where("name", comparator.EQ, "John").
    AddSubTraversal("avg_friend_age",
        gremlingo.T__.Out("friends").
            Values("age").
            Mean()).
    Take()
```

**Important notes:**
- The gremlin tag in `AddSubTraversal` must exactly match the `gremlinSubTraversal` tag on the struct field
- Subtraversals are executed as part of the main query using Gremlin's `Project` step
- The result type from the subtraversal must be compatible with the struct field type
- You can add multiple subtraversals to populate different fields in a single query
- Subtraversals work with `Find()`, `Take()`, and other query execution methods

### Preload

Eagerly loads related GSM vertex structs over edges, similar to GORM associations. Declare the relationship on your struct with the `gremlinEdge` tag and load it with `Preload()` — no manual traversals required.

**Signature:**
```go
func (q *Query[T]) Preload(fieldNames ...string) *Query[T]
func (q *Query[T]) PreloadDedup(fieldNames ...string) *Query[T]
```

**The `gremlinEdge` tag:**
```go
`gremlinEdge:"edge_label"`           // follows outgoing edges (default)
`gremlinEdge:"edge_label,out"`      // follows outgoing edges
`gremlinEdge:"edge_label,in"`       // follows incoming edges
`gremlinEdge:"edge_label,both"`     // follows edges in both directions
```

**Examples:**

```go
type Post struct {
    gsmtypes.Vertex
    Title string `gremlin:"title"`
}

type Topic struct {
    gsmtypes.Vertex
    Title string `gremlin:"title"`
    Posts []Post `gremlinEdge:"contains"`                // topic -[contains]-> post
}

type Person struct {
    gsmtypes.Vertex
    Name       string  `gremlin:"name"`
    Topics     []Topic `gremlinEdge:"subscribed"`        // person -[subscribed]-> topic
    BestFriend *Person `gremlinEdge:"best_friend,out"`   // single related vertex
}

// Load people with their subscribed topics
people, err := driver.Model[Person](db).Preload("Topics").Find()
for _, person := range people {
    for _, topic := range person.Topics {
        fmt.Println(person.Name, "is subscribed to", topic.Title)
    }
}

// Preload multiple relationships at once
person, err := driver.Model[Person](db).
    Where("name", comparator.EQ, "alice").
    Preload("Topics", "BestFriend").
    Take()

// Nested preloads with dot separated paths; intermediate levels
// ("Topics" here) are preloaded implicitly
person, err := driver.Model[Person](db).
    Where("name", comparator.EQ, "alice").
    Preload("Topics.Posts").
    Take()
fmt.Println(person.Topics[0].Posts[0].Title)

// Load a topic with everyone subscribed to it (incoming edges)
type TopicWithSubscribers struct {
    gsmtypes.Vertex
    Title       string   `gremlin:"title"`
    Subscribers []Person `gremlinEdge:"subscribed,in"`
}

func (t *TopicWithSubscribers) Label() string { return "topic" }

topic, err := driver.Model[TopicWithSubscribers](db).
    Where("title", comparator.EQ, "graphs").
    Preload("Subscribers").
    Take()

// Deduplicate a loaded relationship slice (by vertex identity). Useful when
// the same vertex is reachable through more than one edge, e.g. "both"
// direction edges or multiple parallel edges.
person, err := driver.Model[Person](db).PreloadDedup("Friends").Find()

// Dedup applies to the relationship at the end of the path, so this
// deduplicates each topic's Posts slice
person, err := driver.Model[Person](db).PreloadDedup("Topics.Posts").Take()
```

**How it works:**
- `Preload()` takes **Go field names** (e.g. `"Topics"`), not gremlin property names; nested relationships use dot separated paths (e.g. `"Topics.Posts"`)
- Each field in the path must be tagged with `gremlinEdge:"edge_label[,direction]"` and be a struct, pointer to struct, or slice of (pointers to) structs where the related type is a GSM vertex struct
- GSM builds the edge traversal automatically, filters related vertices by the related struct's label, and maps each result into the related struct (including its `gremlin` tagged fields and vertex metadata)
- Nested paths can mix directions and reference self-referential types (e.g. `"Subscribers.BestFriend"`); separate `Preload` calls for overlapping paths merge into one traversal
- For non-slice fields, the first related vertex is loaded; pointer fields stay `nil` when no edge exists
- `PreloadDedup()` behaves like `Preload()` but removes duplicate related vertices (deduplicated by vertex identity) from the loaded slice; dedup applies to the relationship at the end of each path
- Works with `Find()`, `Take()`, and `ID()`

**Important notes:**
- `gremlinEdge` fields are never persisted as vertex properties by `Create`/`Save` — they only describe the relationship for loading
- Preloading an unknown field or a field without a `gremlinEdge` tag (at any level of a nested path) returns an error from the query execution method
- Only relationships named in preload paths are loaded; relationships declared on related structs are not loaded implicitly
- Each nested level fans out the traversal and duplicates shared vertices per parent, so keep paths reasonably shallow on dense graphs
- Edges themselves must already exist; create them with [`CreateEdge`](#creating-edges), e.g. `driver.CreateEdge(db, &Subscribed{}, &person, &topic)`

### Scopes

Scopes let you package commonly used query logic (filters, ordering, pagination) into reusable functions and apply them with `Scopes()`. This is inspired by [GORM's Scopes](https://gorm.io/docs/scopes.html), adapted for the GSM query builder.

A scope is any function that takes a `*Query[T]` and returns a `*Query[T]`. The `QueryScope[T]` type is provided for convenience, especially for parameterized scopes.

**Signature:**
```go
type QueryScope[T any] func(*Query[T]) *Query[T]

func (q *Query[T]) Scopes(scopes ...QueryScope[T]) *Query[T]
```

**How it works:**
- Each scope receives the query, applies one or more chainable steps, and returns the query
- Scopes are applied in order, left to right
- Nil scopes (and scopes that return `nil`) are ignored, so a single bad scope can't drop the rest of the chain
- Scopes can call `Scopes()` themselves to compose other scopes

**Examples:**

```go
// A plain scope: matches the QueryScope[User] signature directly
func ActiveUsers(q *driver.Query[User]) *driver.Query[User] {
    return q.Where("status", comparator.EQ, "active")
}

// A parameterized scope: returns a QueryScope[User]
func OlderThan(age int) driver.QueryScope[User] {
    return func(q *driver.Query[User]) *driver.Query[User] {
        return q.Where("age", comparator.GT, age)
    }
}

// Reusable pagination scope
func Paginate(page, pageSize int) driver.QueryScope[User] {
    return func(q *driver.Query[User]) *driver.Query[User] {
        return q.Offset((page - 1) * pageSize).Limit(pageSize)
    }
}

// Apply scopes to a query
activeAdults, err := driver.Model[User](db).
    Scopes(ActiveUsers, OlderThan(21)).
    OrderBy("name", driver.Asc).
    Find()

// Reuse the same scopes elsewhere with different combinations
page2, err := driver.Model[User](db).
    Scopes(ActiveUsers, Paginate(2, 20)).
    Find()
```

### Labels

Overrides the vertex labels used in the query. By default, GSM uses your type's `Label()` implementation or the auto-generated snake_case label. `Labels()` lets you query against one or more specific labels, which is useful when you have a custom struct that only models some properties and you want to target a different label than the precomputed one.

**Signature:**
```go
func (q *Query[T]) Labels(labels ...string) *Query[T]
```

**Examples:**
```go
// Query multiple labels
results, err := driver.Model[User](db).
    Labels("user", "legacy_user").
    Where("email", comparator.CONTAINS, "@example.com").
    Find()

// Use a different label than the struct's default
results, err := driver.Model[UserProjection](db).
    Labels("user").
    Find()
```

### Select

Limits the fields loaded into your struct. `Select()` accepts variadic field names (gremlin tag names) and only those properties are hydrated; non-selected fields remain zero values. The ID is still populated so the struct can be mapped correctly.

**Signature:**
```go
func (q *Query[T]) Select(fields ...string) *Query[T]
```

**Examples:**
```go
// Load only specific fields
results, err := driver.Model[User](db).
    Select("name", "email").
    Find()

// Single field selection
results, err := driver.Model[User](db).
    Select("name").
    Find()
```

### Dedup

Removes duplicate results from the query.

**Signature:**
```go
func (q *Query[T]) Dedup() *Query[T]
```

**Examples:**
```go
// Remove duplicates
uniqueUsers := driver.Model[TestVertex](db).
    Where("tags", comparator.EQ, "developer").
    Dedup()

// Chain with other operations
users := driver.Model[TestVertex](db).
    Where("age", comparator.GT, 25).
    Dedup().
    OrderBy("name", driver.Asc)
```

### Limit

Sets the maximum number of results to return.

**Signature:**
```go
func (q *Query[T]) Limit(limit int) *Query[T]
```

**Examples:**
```go
// Get first 10 users
users := driver.Model[TestVertex](db).
    OrderBy("name", driver.Asc).
    Limit(10)

// Top 5 oldest users
oldestUsers := driver.Model[TestVertex](db).
    OrderBy("age", driver.Desc).
    Limit(5)

// Combine with where conditions
activeUsers := driver.Model[TestVertex](db).
    Where("status", comparator.EQ, "active").
    Limit(20)
```

### Offset

Sets the number of results to skip (for pagination).

**Signature:**
```go
func (q *Query[T]) Offset(offset int) *Query[T]
```

**Examples:**
```go
// Skip first 20 results (page 2 with 20 per page)
users := driver.Model[TestVertex](db).
    OrderBy("name", driver.Asc).
    Offset(20).
    Limit(20)

// Get results 50-100
users := driver.Model[TestVertex](db).
    Offset(50).
    Limit(50)

// Pagination helper function
func getPage(db *driver.GremlinDriver, page, pageSize int) ([]TestVertex, error) {
    return driver.Model[TestVertex](db).
        OrderBy("id", driver.Asc).
        Offset((page - 1) * pageSize).
        Limit(pageSize).
        Find()
}
```

### Range

Sets a range of results to return using Gremlin's native `range()` step. This provides an alternative to using `Offset()` and `Limit()` together.

**Signature:**
```go
func (q *Query[T]) Range(lower int, upper int) *Query[T]
```

**Important Notes:**
- **Range cannot be used with Offset** - Using both together will cause undefined behavior. If `Offset()` is set, `Range()` will be ignored.
- The range is **inclusive of the lower bound** and **exclusive of the upper bound** (similar to Go slices)
- Range bounds are zero-indexed

**Examples:**
```go
// Get results 0-9 (first 10 results)
users := driver.Model[TestVertex](db).
    OrderBy("name", driver.Asc).
    Range(0, 10)

// Get results 10-19 (second page of 10)
users := driver.Model[TestVertex](db).
    OrderBy("name", driver.Asc).
    Range(10, 20)

// Get results 50-99
users := driver.Model[TestVertex](db).
    Range(50, 100)

// Pagination using Range
func getPageWithRange(db *driver.GremlinDriver, page, pageSize int) ([]TestVertex, error) {
    lower := (page - 1) * pageSize
    upper := lower + pageSize
    return driver.Model[TestVertex](db).
        OrderBy("id", driver.Asc).
        Range(lower, upper).
        Find()
}

// INCORRECT - Don't use Range with Offset (will be ignored)
users := driver.Model[TestVertex](db).
    Offset(10).    // This will cause Range to be ignored
    Range(0, 10).  // This will be ignored!
    Find()
```

### OrderBy

Adds ordering to the query with ascending or descending direction.

**Signature:**
```go
func (q *Query[T]) OrderBy(field string, order GremlinOrder) *Query[T]
```

**Order Constants:**
- `driver.Asc` - Ascending order
- `driver.Desc` - Descending order

**Examples:**
```go
// Order by name (ascending)
users := driver.Model[TestVertex](db).
    OrderBy("name", driver.Asc)

// Order by age (descending)
users := driver.Model[TestVertex](db).
    OrderBy("age", driver.Desc)

// Combine with filtering
youngUsers := driver.Model[TestVertex](db).
    Where("age", comparator.LT, 30).
    OrderBy("age", driver.Asc)
```


### Find

Executes the query and returns all matching results.

**Signature:**
```go
func (q *Query[T]) Find() ([]T, error)
```

**Examples:**
```go
// Get all users
allUsers, err := driver.Model[TestVertex](db).Find()
if err != nil {
    return err
}

// Get filtered results
activeUsers, err := driver.Model[TestVertex](db).
    Where("status", comparator.EQ, "active").
    Find()

// Get paginated results
users, err := driver.Model[TestVertex](db).
    OrderBy("name", driver.Asc).
    Limit(50).
    Find()

// Complex query
developers, err := driver.Model[TestVertex](db).
    Where("department", comparator.EQ, "engineering").
    Where("experience", comparator.GTE, 2).
    OrderBy("salary", driver.Desc).
    Find()
```

### Take

Executes the query and returns the first result.

**Signature:**
```go
func (q *Query[T]) Take() (T, error)
```

**Examples:**
```go
// Get first user by name
user, err := driver.Model[TestVertex](db).
    Where("name", comparator.EQ, "John").
    Take()
if err != nil {
    return err
}

// Get oldest user
oldestUser, err := driver.Model[TestVertex](db).
    OrderBy("age", driver.Desc).
    Take()

// Get user with specific email
user, err := driver.Model[TestVertex](db).
    Where("email", comparator.EQ, "john@example.com").
    Take()

// Handle not found
user, err := driver.Model[TestVertex](db).
    Where("id", comparator.EQ, nonExistentId).
    Take()
if err != nil {
    if err.Error() == "no more results" {
        // Handle not found case
        fmt.Println("User not found")
    } else {
        // Handle other errors
        return err
    }
}
```

### Count

Returns the number of matching results without retrieving the actual data.

**Signature:**
```go
func (q *Query[T]) Count() (int, error)
```

**Examples:**
```go
// Count all users
totalUsers, err := driver.Model[TestVertex](db).Count()
if err != nil {
    return err
}

// Count active users
activeCount, err := driver.Model[TestVertex](db).
    Where("status", comparator.EQ, "active").
    Count()

// Count users in age range
adultsCount, err := driver.Model[TestVertex](db).
    Where("age", comparator.GTE, 18).
    Where("age", comparator.LTE, 65).
    Count()

// Check if any users exist with condition
hasAdmins, err := driver.Model[TestVertex](db).
    Where("role", comparator.EQ, "admin").
    Count()
if err != nil {
    return err
}
if hasAdmins > 0 {
    fmt.Println("Admin users exist")
}
```

### ID

Finds a vertex by its ID using direct graph index lookup for optimal performance.

**Signature:**
```go
func (q *Query[T]) ID(id any) (T, error)
```

**Examples:**
```go
// Find user by ID (most efficient lookup)
user, err := driver.Model[TestVertex](db).ID("user-123")
if err != nil {
    return err
}

// Find vertex by numeric ID
vertex, err := driver.Model[TestVertex](db).ID(12345)
if err != nil {
    if err.Error() == "no more results" {
        fmt.Println("Vertex not found")
    } else {
        return err
    }
}

// Using with UUID
import "github.com/google/uuid"
userID := uuid.New()
user, err := driver.Model[TestVertex](db).ID(userID)
```

### Delete

Deletes all vertices matching the query conditions.

**Signature:**
```go
func (q *Query[T]) Delete() error
```

**Examples:**
```go
// Delete specific user
err := driver.Model[TestVertex](db).
    Where("email", comparator.EQ, "user@example.com").
    Delete()

// Delete inactive users
err := driver.Model[TestVertex](db).
    Where("status", comparator.EQ, "inactive").
    Delete()

// Delete users older than 100 (cleanup)
err := driver.Model[TestVertex](db).
    Where("age", comparator.GT, 100).
    Delete()

// Delete with multiple conditions
err := driver.Model[TestVertex](db).
    Where("department", comparator.EQ, "temp").
    Where("lastLogin", comparator.LT, oneYearAgo).
    Delete()

// Delete users excluding certain roles
err := driver.Model[TestVertex](db).
    Where("role", comparator.WITHOUT, []any{"admin", "super_admin"}).
    Where("lastLogin", comparator.LT, sixMonthsAgo).
    Delete()

if err != nil {
    log.Printf("Failed to delete users: %v", err)
    return err
}
```

### Update

Updates a single property on all vertices matching the query conditions. All other
properties are left untouched.

**Signature:**
```go
func (q *Query[T]) Update(propertyName string, value any) error
```

**Examples:**
```go
// Update one property
err := driver.Model[TestVertex](db).
    Where("email", comparator.EQ, "user@example.com").
    Update("status", "active")

// Slice properties are dropped and re-added so stale elements don't survive
err := driver.Model[TestVertex](db).
    Where("name", comparator.EQ, "second").
    Update("tags", []string{"go", "graph"})

// Pointer values are unwrapped like Save: the value behind the pointer is
// written. A pointer to a slice is replaced per-element like a plain slice,
// and a nil pointer to a slice drops the existing property
tags := []string{"go", "graph"}
err := driver.Model[TestVertex](db).
    Where("name", comparator.EQ, "second").
    Update("tags", &tags)
```

### Updates

Performs a targeted update of multiple properties in a single traversal. Only the supplied properties are written; every
other property on the vertex is left untouched (unlike `Save`, which writes all
struct fields). Map keys must match the `gremlin` struct tags on the model, and
`last_modified` is refreshed automatically (models can rename or disable this
via [`gsmtypes.LastModifiedPropertyType`](#customizing-last-modified-tracking)).

The whole update is validated up front: if any key doesn't match a gremlin tag
(or is `id`), an error is returned and nothing is written.

**Signature:**
```go
func (q *Query[T]) Updates(properties map[string]any) error
```

**Examples:**
```go
// Update only two properties, leaving the rest of the vertex untouched
err := driver.Model[TestVertex](db).
    Where("email", comparator.EQ, "user@example.com").
    Updates(map[string]any{
        "status": "active",
        "age":    30,
    })

// Targeted update by ID
err := driver.Model[TestVertex](db).
    IDs("user-123").
    Updates(map[string]any{
        "name": "New Name",
        "tags": []string{"go", "graph"}, // slices replace existing values
    })
```

### RemoveProperty

Removes a single property entirely from all vertices matching the query conditions. Unlike
`Update(propertyName, nil)`, which would write a null/zero value, `RemoveProperty` drops the
property key from the vertex so it no longer appears at all.

**Signature:**
```go
func (q *Query[T]) RemoveProperty(propertyName string) error
```

**Examples:**
```go
// Drop the "age" property from all matching users
err := driver.Model[TestVertex](db).
    Where("email", comparator.EQ, "user@example.com").
    RemoveProperty("age")

// Drop a slice property entirely (all elements are removed)
err := driver.Model[TestVertex](db).
    Where("name", comparator.EQ, "second").
    RemoveProperty("tags")
```

### RemoveProperties

Removes one or more properties in a single traversal from all vertices matching the query
conditions. Only the named properties are removed; every other property on the vertex is left
untouched. Names must match the `gremlin` struct tags on the model, and `last_modified` is
refreshed automatically (models can rename or disable this via
[`gsmtypes.LastModifiedPropertyType`](#customizing-last-modified-tracking)).

The whole removal is validated up front: if any name doesn't match a gremlin tag (or is `id`),
an error is returned and nothing is removed.

**Signature:**
```go
func (q *Query[T]) RemoveProperties(propertyNames ...string) error
```

**Examples:**
```go
// Remove multiple properties, leaving the rest of the vertex untouched
err := driver.Model[TestVertex](db).
    Where("email", comparator.EQ, "user@example.com").
    RemoveProperties("age", "tags")

// Targeted removal by ID
err := driver.Model[TestVertex](db).
    IDs("user-123").
    RemoveProperties("metadata")
```

**Important notes:**
- `RemoveProperty`/`RemoveProperties` cannot remove `id`
- Removing an unknown property (not backed by a `gremlin` tag on the model) returns an error and aborts the whole call, so a bad name can't leave a partial removal behind
- Passing no names to `RemoveProperties()` is a no-op

## Complete Examples

### Basic CRUD Operations

```go
func main() {
    // Setup
    db, err := driver.Open("ws://localhost:8182")
    if err != nil {
        log.Fatal(err)
    }
    defer db.Close()

    // Create a user
    newUser := TestVertex{
        Name:  "Alice Johnson",
        Age:   28,
        Email: "alice@example.com",
        Tags:  []string{"developer", "golang", "senior"},
    }

    err = driver.Create(db, &newUser)
    if err != nil {
        log.Fatal(err)
    }

    // Read - Find user by email
    user, err := driver.Model[TestVertex](db).
        Where("email", comparator.EQ, "alice@example.com").
        Take()
    if err != nil {
        log.Fatal(err)
    }
    fmt.Printf("Found user: %+v\n", user)

    // Read by ID (fastest lookup method)
    userByID, err := driver.Model[TestVertex](db).ID(newUser.ID)
    if err != nil {
        log.Fatal(err)
    }
    fmt.Printf("Found user by ID: %+v\n", userByID)

    // Update - modify fields and Save
    newUser.Age = 29
    err = driver.Save(db, &newUser)
    if err != nil {
        log.Fatal(err)
    }

    // Delete - Remove user
    err = driver.Model[TestVertex](db).
        Where("email", comparator.EQ, "alice@example.com").
        Delete()
    if err != nil {
        log.Fatal(err)
    }
}
```

### Advanced Querying

```go
func advancedQueries(db *driver.GremlinDriver) {
    // Pagination
    page := 2
    pageSize := 10
    users, err := driver.Model[TestVertex](db).
        OrderBy("name", driver.Asc).
        Offset((page-1) * pageSize).
        Limit(pageSize).
        Find()

    // Search with multiple filters
    seniorDevelopers, err := driver.Model[TestVertex](db).
        Where("age", comparator.GTE, 25).
        Where("experience", comparator.GT, 3).
        Where("tags", comparator.EQ, "senior").
        OrderBy("experience", driver.Desc).
        Find()

    // Find active users excluding certain statuses
    activeUsers, err := driver.Model[TestVertex](db).
        Where("status", comparator.WITHOUT, []any{"banned", "suspended", "deleted"}).
        Where("lastLogin", comparator.GTE, thirtyDaysAgo).
        Find()

    // Labels override the default struct label
    legacyUsers, err := driver.Model[TestVertex](db).
        Labels("user", "legacy_user").
        Where("status", comparator.EQ, "active").
        Find()

    // Select only a subset of fields
    userNames, err := driver.Model[TestVertex](db).
        Select("name", "email").
        Where("status", comparator.EQ, "active").
        Find()

    // Count and statistics
    totalDevelopers, err := driver.Model[TestVertex](db).
        Where("tags", comparator.EQ, "developer").
        Count()

    juniorCount, err := driver.Model[TestVertex](db).
        Where("tags", comparator.EQ, "junior").
        Count()

    fmt.Printf("Total developers: %d, Junior: %d\n", totalDevelopers, juniorCount)

    // Complex query with custom traversal
    complexResults, err := driver.Model[TestVertex](db).
        Where("department", comparator.EQ, "engineering").
        WhereTraversal(gremlingo.T__.Has("salary", gremlingo.P.Between(50000, 100000))).
        OrderBy("lastModified", driver.Desc).
        Limit(20).
        Find()
}
```

### Error Handling Patterns

```go
func handleQueryErrors(db *driver.GremlinDriver) {
    // Handle "not found" gracefully
    user, err := driver.Model[TestVertex](db).
        Where("id", comparator.EQ, "non-existent-id").
        Take()

    if err != nil {
        if strings.Contains(err.Error(), "no more results") {
            fmt.Println("User not found")
            // Handle not found case
            return
        }
        // Handle other errors
        log.Printf("Query error: %v", err)
        return
    }

    // Check if results exist before processing
    count, err := driver.Model[TestVertex](db).
        Where("status", comparator.EQ, "pending").
        Count()

    if err != nil {
        log.Printf("Count error: %v", err)
        return
    }

    if count == 0 {
        fmt.Println("No pending users found")
        return
    }

    // Process pending users
    pendingUsers, err := driver.Model[TestVertex](db).
        Where("status", comparator.EQ, "pending").
        Find()
    // ... process users
}
```

## Comparison Operators

The following comparison operators are available in the `comparator` package:

| Operator | Constant | Description | Example |
|----------|----------|-------------|---------|
| `=` | `comparator.EQ` | Equal to | `Where("age", comparator.EQ, 25)` |
| `!=` | `comparator.NEQ` | Not equal to | `Where("status", comparator.NEQ, "inactive")` |
| `>` | `comparator.GT` | Greater than | `Where("age", comparator.GT, 18)` |
| `>=` | `comparator.GTE` | Greater than or equal | `Where("score", comparator.GTE, 80)` |
| `<` | `comparator.LT` | Less than | `Where("age", comparator.LT, 65)` |
| `<=` | `comparator.LTE` | Less than or equal | `Where("attempts", comparator.LTE, 3)` |
| `in` | `comparator.IN` | Value in array | `Where("role", comparator.IN, []any{"admin", "user"})` |
| `contains` | `comparator.CONTAINS` | String contains | `Where("email", comparator.CONTAINS, "@gmail.com")` |
| `without` | `comparator.WITHOUT` | Exclude values from array | `Where("status", comparator.WITHOUT, []any{"banned", "suspended"})` |

## Performance Tips

1. **Use Id() for direct lookups** when you know the vertex ID - this hits the graph index directly and is the fastest lookup method
2. **Use Count() for existence checks** instead of Find() when you only need to know if records exist
3. **Apply filters early** in the chain to reduce the dataset size
4. **Use Limit()** for large result sets to prevent memory issues
5. **Order results** consistently when using Offset() for pagination
6. **Consider using indices** on frequently queried fields in your Gremlin database

## Thread Safety

The query builder creates a new query instance for each operation and is safe to use concurrently. However, the underlying database connection should be managed appropriately for concurrent access.
