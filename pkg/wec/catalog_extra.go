package wec

import (
	"context"
	"encoding/json"
)

// Price is a machine size with its price. The billing engine owns this
// shape, so only the fields the CLI shows are typed; Raw keeps the rest.
type Price struct {
	City          string   `json:"city"`
	PricePerHour  *float64 `json:"price_per_hour"`
	PricePerMonth *float64 `json:"price_per_month"`
	Offering      struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		CPUCount int    `json:"cpunumber"`
		MemoryMB int    `json:"memory"`
	} `json:"cloudstack_offering"`
	Raw map[string]any `json:"-"`
}

func (p *Price) UnmarshalJSON(data []byte) error {
	type plain Price
	return keepRaw(data, (*plain)(p), &p.Raw)
}

func (p Price) MarshalJSON() ([]byte, error) { return json.Marshal(p.Raw) }

// ListPrices returns the machine sizes with their prices.
func (c *Client) ListPrices(ctx context.Context) ([]Price, error) {
	var out struct {
		Offerings []Price `json:"offerings"`
	}
	err := c.get(ctx, "/prices", nil, &out)
	return out.Offerings, err
}

// keepRaw decodes data into typed and keeps the whole object in raw.
func keepRaw(data []byte, typed any, raw *map[string]any) error {
	if err := json.Unmarshal(data, typed); err != nil {
		return err
	}
	return json.Unmarshal(data, raw)
}

// Offering is a kind of network or VPC that can be created.
type Offering struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DisplayText string `json:"display_text,omitempty"`
	ForVPC      *bool  `json:"for_vpc,omitempty"`
}

func offeringKey(o Offering) (string, string) { return o.ID, o.Name }

// ListNetworkOfferings returns the network offerings, optionally of one zone (id).
func (c *Client) ListNetworkOfferings(ctx context.Context, zoneID string) ([]Offering, error) {
	return listAll[Offering](ctx, c, "/network-offerings", zoneQuery(zoneID))
}

// ListVPCOfferings returns the VPC offerings, optionally of one zone (id).
func (c *Client) ListVPCOfferings(ctx context.Context, zoneID string) ([]Offering, error) {
	return listAll[Offering](ctx, c, "/vpc-offerings", zoneQuery(zoneID))
}

// ResolveNetworkOffering turns a network offering's name or id into its id.
func (c *Client) ResolveNetworkOffering(ctx context.Context, ref string) (string, error) {
	all, err := c.ListNetworkOfferings(ctx, "")
	if err != nil {
		return "", err
	}
	return resolve(all, ref, "network_offering", offeringKey)
}

// ResolveVPCOffering turns a VPC offering's name or id into its id.
func (c *Client) ResolveVPCOffering(ctx context.Context, ref string) (string, error) {
	all, err := c.ListVPCOfferings(ctx, "")
	if err != nil {
		return "", err
	}
	return resolve(all, ref, "vpc_offering", offeringKey)
}
