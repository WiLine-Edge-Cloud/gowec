package wec

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

// LoadBalancer spreads connections to one public address over machines on
// one of a VPC's subnets. Its ID is the ID of that address. State is ready,
// updating (a change is being applied) or deleting.
type LoadBalancer struct {
	ID        string                 `json:"id"`
	Name      string                 `json:"name,omitempty"`
	Address   string                 `json:"address,omitempty"`
	Created   string                 `json:"created,omitempty"`
	State     string                 `json:"state"`
	Subnet    LoadBalancerSubnet     `json:"subnet"`
	Listeners []LoadBalancerListener `json:"listeners"`
	Machines  []LoadBalancerMachine  `json:"machines"`
	Supports  LoadBalancerSupports   `json:"supports"`
}

// LoadBalancerSupports says what the balancer's region can do: https
// listeners, changing allowed sources in place, and applying health checks.
type LoadBalancerSupports struct {
	HTTPS       bool `json:"https"`
	EditSources bool `json:"edit_sources"`
	HealthCheck bool `json:"health_check"`
}

// HealthCheck is a listener's health check. No Path = a TCP connect.
// Interval and Timeout are seconds; Healthy and Unhealthy count checks.
type HealthCheck struct {
	Path      string `json:"path,omitempty"`
	Interval  int    `json:"interval,omitempty"`
	Timeout   int    `json:"timeout,omitempty"`
	Healthy   int    `json:"healthy,omitempty"`
	Unhealthy int    `json:"unhealthy,omitempty"`
}

// CertificateRef is the certificate an https listener holds.
type CertificateRef struct {
	ID      string `json:"id,omitempty"`
	Name    string `json:"name,omitempty"`
	Expires string `json:"expires,omitempty"`
}

// LoadBalancerSubnet is the subnet a balancer's machines are on.
type LoadBalancerSubnet struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
	CIDR string `json:"cidr,omitempty"`
}

// LoadBalancerListener passes one public port to one port on its machines.
// Protocol is tcp, tcp-proxy or https; Algorithm roundrobin, leastconn or
// source; Sticky none, source or cookie. AllowedSources empty = anyone.
// Sticky, Certificate and HealthCheck are set only when one balancer is read.
// MachineIDs is nil from an API that puts every machine on every listener.
type LoadBalancerListener struct {
	ID             string          `json:"id"`
	PublicPort     int             `json:"public_port"`
	PrivatePort    int             `json:"private_port"`
	Protocol       string          `json:"protocol"`
	Algorithm      string          `json:"algorithm,omitempty"`
	Sticky         string          `json:"sticky,omitempty"`
	AllowedSources []string        `json:"allowed_sources,omitempty"`
	Certificate    *CertificateRef `json:"certificate,omitempty"`
	HealthCheck    *HealthCheck    `json:"health_check,omitempty"`
	MachineIDs     []string        `json:"machine_ids"`
	State          string          `json:"state,omitempty"`
}

// LoadBalancerMachine is a machine behind a balancer. State is the
// machine's own (Running, Stopped…), not a health check.
type LoadBalancerMachine struct {
	ID             string `json:"id"`
	Name           string `json:"name,omitempty"`
	PrivateAddress string `json:"private_address,omitempty"`
	State          string `json:"state,omitempty"`
}

// ListenerSpec is a listener to create. Sticky "cookie" needs public port 80,
// which the VPC router always serves as HTTP. Protocol "https" needs
// CertificateID. AllowedSources are IPv4 addresses or ranges (up to 20).
// MachineIDs nil = every machine of the balancer; empty = none.
type ListenerSpec struct {
	PublicPort     int          `json:"public_port"`
	PrivatePort    int          `json:"private_port"`
	Protocol       string       `json:"protocol,omitempty"`
	Algorithm      string       `json:"algorithm,omitempty"`
	Sticky         string       `json:"sticky,omitempty"`
	AllowedSources []string     `json:"allowed_sources,omitempty"`
	CertificateID  string       `json:"certificate_id,omitempty"`
	HealthCheck    *HealthCheck `json:"health_check,omitempty"`
	MachineIDs     *[]string    `json:"machine_ids,omitempty"`
}

// CreateLoadBalancer is the body of POST /vpcs/{id}/load-balancers.
// A listener's own machines must be among MachineIDs.
type CreateLoadBalancer struct {
	Name       string         `json:"name"`
	SubnetID   string         `json:"subnet_id"`
	Listeners  []ListenerSpec `json:"listeners"`
	MachineIDs []string       `json:"machine_ids"`
}

// ListenerChanges is the body of PATCH …/listeners/{id}: empty fields are
// kept. Ports can't change; delete the listener and add another.
// AllowedSources replaces the list when not nil (empty = anyone).
// HealthCheck sets the check; RemoveHealthCheck drops it. MachineIDs replaces
// the listener's machines when not nil (empty = none).
type ListenerChanges struct {
	Algorithm         string
	Sticky            string
	AllowedSources    *[]string
	CertificateID     string
	HealthCheck       *HealthCheck
	RemoveHealthCheck bool
	MachineIDs        *[]string
}

// MarshalJSON sends only what changes, and health_check null to remove it.
func (c ListenerChanges) MarshalJSON() ([]byte, error) {
	body := map[string]any{}
	if c.Algorithm != "" {
		body["algorithm"] = c.Algorithm
	}
	if c.Sticky != "" {
		body["sticky"] = c.Sticky
	}
	if c.AllowedSources != nil {
		body["allowed_sources"] = append([]string{}, *c.AllowedSources...)
	}
	if c.CertificateID != "" {
		body["certificate_id"] = c.CertificateID
	}
	if c.HealthCheck != nil {
		body["health_check"] = c.HealthCheck
	} else if c.RemoveHealthCheck {
		body["health_check"] = nil
	}
	if c.MachineIDs != nil {
		body["machine_ids"] = append([]string{}, *c.MachineIDs...)
	}
	return json.Marshal(body)
}

// Empty reports whether nothing would change.
func (c ListenerChanges) Empty() bool {
	return c.Algorithm == "" && c.Sticky == "" && c.AllowedSources == nil &&
		c.CertificateID == "" && c.HealthCheck == nil && !c.RemoveHealthCheck &&
		c.MachineIDs == nil
}

// LoadBalancerAccepted answers a create: the new balancer's ID and the
// operation building it (follow it with WaitOperation).
type LoadBalancerAccepted struct {
	LoadBalancerID string    `json:"load_balancer_id"`
	Operation      Operation `json:"operation"`
}

func lbPath(vpcID, lbID string) string {
	p := vpcPath(vpcID) + "/load-balancers"
	if lbID != "" {
		p += "/" + PathEscape(lbID)
	}
	return p
}

// ListLoadBalancers returns a VPC's (id) balancers. Listener stickiness is
// left out of lists; GetLoadBalancer has it.
func (c *Client) ListLoadBalancers(ctx context.Context, vpcID string) ([]LoadBalancer, error) {
	return listAll[LoadBalancer](ctx, c, lbPath(vpcID, ""), ListOptions{})
}

// GetLoadBalancer reads one balancer (id) of a VPC (id).
func (c *Client) GetLoadBalancer(ctx context.Context, vpcID, lbID string) (*LoadBalancer, error) {
	var lb LoadBalancer
	return &lb, c.get(ctx, lbPath(vpcID, lbID), nil, &lb)
}

// FindLoadBalancer reads a VPC's (id) balancer by name, address or id.
func (c *Client) FindLoadBalancer(ctx context.Context, vpcID, ref string) (*LoadBalancer, error) {
	all, err := c.ListLoadBalancers(ctx, vpcID)
	if err != nil {
		return nil, err
	}
	for _, lb := range all {
		if lb.Address != "" && lb.Address == ref {
			return c.GetLoadBalancer(ctx, vpcID, lb.ID)
		}
	}
	found, err := findRef(all, ref, "load balancer", func(lb LoadBalancer) (string, string) { return lb.ID, lb.Name })
	if err != nil {
		return nil, err
	}
	return c.GetLoadBalancer(ctx, vpcID, found.ID)
}

// CreateLoadBalancer reserves a new public address on the VPC (id) and
// builds the balancer on it. It needs an idempotency key.
func (c *Client) CreateLoadBalancer(ctx context.Context, vpcID string, body CreateLoadBalancer, idemKey string) (*LoadBalancerAccepted, error) {
	var out LoadBalancerAccepted
	return &out, c.Do(ctx, http.MethodPost, lbPath(vpcID, ""), body, &out, &RequestOptions{IdempotencyKey: idemKey})
}

// DeleteLoadBalancer deletes a balancer. Its address is kept unless
// releaseAddress.
func (c *Client) DeleteLoadBalancer(ctx context.Context, vpcID, lbID string, releaseAddress bool) (*Operation, error) {
	path := lbPath(vpcID, lbID)
	if releaseAddress {
		path += "?" + url.Values{"release_address": {"true"}}.Encode()
	}
	return c.lbChange(ctx, http.MethodDelete, path, nil, "")
}

// AddLoadBalancerMachines puts machines (ids, on the balancer's subnet)
// behind the listeners named (ids), or behind every one when none is. It
// needs an idempotency key.
func (c *Client) AddLoadBalancerMachines(ctx context.Context, vpcID, lbID string, machineIDs, listenerIDs []string, idemKey string) (*Operation, error) {
	body := map[string]any{"machine_ids": machineIDs}
	if len(listenerIDs) > 0 {
		body["listener_ids"] = listenerIDs
	}
	return c.lbChange(ctx, http.MethodPost, lbPath(vpcID, lbID)+"/machines", body, idemKey)
}

// RemoveLoadBalancerMachine takes a machine (id) off every listener; the
// machine itself is not changed.
func (c *Client) RemoveLoadBalancerMachine(ctx context.Context, vpcID, lbID, machineID string) (*Operation, error) {
	return c.lbChange(ctx, http.MethodDelete, lbPath(vpcID, lbID)+"/machines/"+PathEscape(machineID), nil, "")
}

// AddListener adds a listener; all the balancer's machines join it unless the
// spec names some. It needs an idempotency key.
func (c *Client) AddListener(ctx context.Context, vpcID, lbID string, spec ListenerSpec, idemKey string) (*Operation, error) {
	return c.lbChange(ctx, http.MethodPost, lbPath(vpcID, lbID)+"/listeners", spec, idemKey)
}

// UpdateListener changes a listener's (id) algorithm, stickiness, allowed
// sources, certificate or health check.
func (c *Client) UpdateListener(ctx context.Context, vpcID, lbID, listenerID string, changes ListenerChanges) (*Operation, error) {
	return c.lbChange(ctx, http.MethodPatch, lbPath(vpcID, lbID)+"/listeners/"+PathEscape(listenerID), changes, "")
}

// DeleteListener deletes a listener (id). The last one can't go: delete the
// balancer instead.
func (c *Client) DeleteListener(ctx context.Context, vpcID, lbID, listenerID string) (*Operation, error) {
	return c.lbChange(ctx, http.MethodDelete, lbPath(vpcID, lbID)+"/listeners/"+PathEscape(listenerID), nil, "")
}

// lbChange sends one balancer change; every change answers with the
// operation applying it.
func (c *Client) lbChange(ctx context.Context, method, path string, body any, idemKey string) (*Operation, error) {
	var op Operation
	var opts *RequestOptions
	if idemKey != "" {
		opts = &RequestOptions{IdempotencyKey: idemKey}
	}
	return &op, c.Do(ctx, method, path, body, &op, opts)
}

// Certificate is one the account uploaded for https listeners. UsedBy lists
// the listeners holding it; one in use can't be deleted.
type Certificate struct {
	ID      string           `json:"id"`
	Name    string           `json:"name,omitempty"`
	Subject string           `json:"subject,omitempty"`
	Expires string           `json:"expires,omitempty"`
	UsedBy  []CertificateUse `json:"used_by,omitempty"`
}

// CertificateUse is one listener holding a certificate.
type CertificateUse struct {
	LoadBalancerID   string `json:"load_balancer_id,omitempty"`
	LoadBalancerName string `json:"load_balancer_name,omitempty"`
	ListenerID       string `json:"listener_id,omitempty"`
	PublicPort       int    `json:"public_port,omitempty"`
}

// UploadCertificate is the body of POST /certificates: PEM text, the private
// key without a passphrase.
type UploadCertificate struct {
	Name        string `json:"name"`
	Certificate string `json:"certificate"`
	PrivateKey  string `json:"private_key"`
	Chain       string `json:"chain,omitempty"`
}

// ListCertificates returns the account's certificates.
func (c *Client) ListCertificates(ctx context.Context) ([]Certificate, error) {
	return listAll[Certificate](ctx, c, "/certificates", ListOptions{})
}

// FindCertificate reads a certificate by name or id.
func (c *Client) FindCertificate(ctx context.Context, ref string) (*Certificate, error) {
	all, err := c.ListCertificates(ctx)
	if err != nil {
		return nil, err
	}
	return findRef(all, ref, "certificate", func(cert Certificate) (string, string) { return cert.ID, cert.Name })
}

// UploadCertificate uploads a certificate.
func (c *Client) UploadCertificate(ctx context.Context, body UploadCertificate) (*Certificate, error) {
	var out Certificate
	return &out, c.Do(ctx, http.MethodPost, "/certificates", body, &out, nil)
}

// DeleteCertificate deletes a certificate (id) no listener uses.
func (c *Client) DeleteCertificate(ctx context.Context, id string) error {
	return c.Do(ctx, http.MethodDelete, "/certificates/"+PathEscape(id), nil, nil, nil)
}
