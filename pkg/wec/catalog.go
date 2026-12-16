package wec

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// Zone is a place machines run.
type Zone struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Size is a machine size (a service offering).
type Size struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DisplayText string `json:"display_text,omitempty"`
	CPUCount    int    `json:"cpu_count"`
	CPUSpeedMHz int    `json:"cpu_speed_mhz,omitempty"`
	MemoryMB    int    `json:"memory_mb"`
}

// Template is an operating system image.
type Template struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	DisplayText     string `json:"display_text,omitempty"`
	OSType          string `json:"os_type,omitempty"`
	ZoneID          string `json:"zone_id,omitempty"`
	ZoneName        string `json:"zone_name,omitempty"`
	SizeBytes       int64  `json:"size_bytes,omitempty"`
	PasswordEnabled bool   `json:"password_enabled"`
}

// Disk is a root disk size a machine can launch with.
type Disk struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	DisplayText string  `json:"display_text,omitempty"`
	SizeGB      float64 `json:"size_gb"`
	CustomSize  bool    `json:"custom_size"`
}

func zoneQuery(zone string) ListOptions {
	if zone == "" {
		return ListOptions{}
	}
	return ListOptions{Extra: url.Values{"zone_id": {zone}}}
}

// ListZones returns the zones.
func (c *Client) ListZones(ctx context.Context) ([]Zone, error) {
	return listAll[Zone](ctx, c, "/zones", ListOptions{})
}

// ListSizes returns the machine sizes, optionally for one zone (id).
func (c *Client) ListSizes(ctx context.Context, zoneID string) ([]Size, error) {
	return listAll[Size](ctx, c, "/sizes", zoneQuery(zoneID))
}

// ListTemplates returns the operating systems, optionally for one zone (id).
func (c *Client) ListTemplates(ctx context.Context, zoneID string) ([]Template, error) {
	return listAll[Template](ctx, c, "/templates", zoneQuery(zoneID))
}

// ListDisks returns the root disk sizes, optionally for one zone (id).
func (c *Client) ListDisks(ctx context.Context, zoneID string) ([]Disk, error) {
	return listAll[Disk](ctx, c, "/disks", zoneQuery(zoneID))
}

// ResolveTemplateID turns a template name or id into its id, in one zone (id).
func (c *Client) ResolveTemplateID(ctx context.Context, template, zoneID string) (string, error) {
	all, err := c.ListTemplates(ctx, zoneID)
	if err != nil {
		return "", err
	}
	return resolve(all, template, "template", func(t Template) (string, string) { return t.ID, t.Name })
}

// FindSize reads one machine size by name or id, in one zone (id).
func (c *Client) FindSize(ctx context.Context, size, zoneID string) (*Size, error) {
	all, err := c.ListSizes(ctx, zoneID)
	if err != nil {
		return nil, err
	}
	return findRef(all, size, "size", func(s Size) (string, string) { return s.ID, s.Name })
}

// FindRootDisk finds the disk offering for a root disk of gb: the one of
// exactly that size, else the one that takes any size.
func (c *Client) FindRootDisk(ctx context.Context, gb int, zoneID string) (*Disk, error) {
	all, err := c.ListDisks(ctx, zoneID)
	if err != nil {
		return nil, err
	}
	var custom *Disk
	var sizes []any
	for i, d := range all {
		switch {
		case d.CustomSize:
			custom = &all[i]
		case d.SizeGB == float64(gb):
			return &all[i], nil
		default:
			sizes = append(sizes, fmt.Sprintf("%g GB", d.SizeGB))
		}
	}
	if custom == nil {
		return nil, &APIError{Status: http.StatusNotFound, Code: "unknown_disk_size",
			Message: fmt.Sprintf("There is no %d GB disk", gb), Extra: map[string]any{"available": sizes}}
	}
	return custom, nil
}

// FindZone reads one zone by name or id.
func (c *Client) FindZone(ctx context.Context, zone string) (*Zone, error) {
	all, err := c.ListZones(ctx)
	if err != nil {
		return nil, err
	}
	return findRef(all, zone, "zone", func(z Zone) (string, string) { return z.ID, z.Name })
}

// ResolveZoneID turns a zone name or id into its id.
func (c *Client) ResolveZoneID(ctx context.Context, zone string) (string, error) {
	zones, err := c.ListZones(ctx)
	if err != nil {
		return "", err
	}
	return resolve(zones, zone, "zone", func(z Zone) (string, string) { return z.ID, z.Name })
}
