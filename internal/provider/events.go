package provider

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/MicahParks/terraform-provider-emailauthn/internal/client"
	adminv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/admin/v1"
	emailauthnv1 "github.com/MicahParks/terraform-provider-emailauthn/internal/gen/emailauthn/v1"
)

// eventCatalog converts event types and their dotted names, such as user.created, with the list
// the instance serves, fetched on first use and kept for the provider instance's life.
type eventCatalog struct {
	list   func(context.Context) ([]*adminv1.EventTypeName, error)
	mu     sync.Mutex
	byName map[string]emailauthnv1.EventType
	byType map[emailauthnv1.EventType]string
}

func newEventCatalog(c *client.Client) *eventCatalog {
	return &eventCatalog{list: func(ctx context.Context) ([]*adminv1.EventTypeName, error) {
		got, err := client.Call(ctx, c.SecurityEvents.ListEventTypes, &adminv1.ListEventTypesRequest{})
		return got.GetEventTypes(), err
	}}
}

func (c *eventCatalog) load(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byName != nil {
		return nil
	}
	listed, err := c.list(ctx)
	if err != nil {
		return fmt.Errorf("listing the instance's event types: %w", err)
	}
	byName := make(map[string]emailauthnv1.EventType, len(listed))
	byType := make(map[emailauthnv1.EventType]string, len(listed))
	for _, e := range listed {
		byName[e.GetDottedName()] = e.GetType()
		byType[e.GetType()] = e.GetDottedName()
	}
	c.byName, c.byType = byName, byType
	return nil
}

// unknown returns the names among names the instance does not write, in their order, and every
// name it does, sorted.
func (c *eventCatalog) unknown(ctx context.Context, names []string) ([]string, []string, error) {
	if err := c.load(ctx); err != nil {
		return nil, nil, err
	}
	var out []string
	for _, name := range names {
		if _, ok := c.byName[name]; !ok {
			out = append(out, name)
		}
	}
	all := make([]string, 0, len(c.byName))
	for name := range c.byName {
		all = append(all, name)
	}
	slices.Sort(all)
	return out, all, nil
}

func (c *eventCatalog) types(ctx context.Context, names []string) ([]emailauthnv1.EventType, error) {
	if err := c.load(ctx); err != nil {
		return nil, err
	}
	out := make([]emailauthnv1.EventType, len(names))
	for i, name := range names {
		t, ok := c.byName[name]
		if !ok {
			return nil, fmt.Errorf("%q is not an event type this instance writes", name)
		}
		out[i] = t
	}
	return out, nil
}

func (c *eventCatalog) names(ctx context.Context, types []emailauthnv1.EventType) ([]string, error) {
	if err := c.load(ctx); err != nil {
		return nil, err
	}
	out := make([]string, len(types))
	for i, t := range types {
		name, ok := c.byType[t]
		if !ok {
			return nil, fmt.Errorf("the instance lists no name for event type %d", t)
		}
		out[i] = name
	}
	return out, nil
}
