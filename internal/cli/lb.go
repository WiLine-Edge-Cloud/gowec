package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/WiLine-Edge-Cloud/gowec/internal/ui"
	"github.com/WiLine-Edge-Cloud/gowec/pkg/wec"
)

const listenerHelp = `A listener is PUBLIC:PRIVATE, then optional key=value settings, e.g.
  80:8080
  443:8443,algorithm=leastconn,sticky=source
  25:25,protocol=tcp-proxy
  443:8080,protocol=https,cert=web-cert,allow=203.0.113.0/24|198.51.100.7
  8080:8080,vm=api-1|api-2
algorithm: roundrobin (default), leastconn or source
sticky:    none (default), source, or cookie (only on public port 80,
           which is always HTTP)
protocol:  tcp (default), tcp-proxy to send the PROXY protocol header, or
           https (TLS ends on the balancer; needs cert=, where the region has it)
cert:      a certificate's name or id (see gowec lb certs)
allow:     who can connect: IPv4 addresses or ranges joined by |, up to 20
           (default: anyone)
vm:        the machines this port uses, joined by |, or none
           (default: every machine of the balancer)
health:    a health check: an HTTP path such as /health, or tcp; with
           health-interval=SECONDS. Where the region's balancer doesn't apply
           health checks, the listener is still made and gowec warns`

func lbCmd(r *run) *cobra.Command {
	return group("lb", "Load balancers: one public address spread over a subnet's machines",
		[]string{"lbs", "load-balancer", "load-balancers"},
		lbListCmd(r), lbGetCmd(r), lbCreateCmd(r), lbDeleteCmd(r), lbMachinesCmd(r), lbListenersCmd(r),
		lbCertsCmd(r))
}

func lbCertsCmd(r *run) *cobra.Command {
	return group("certs", "Certificates for https listeners", []string{"cert", "certificates", "certificate"},
		lbCertListCmd(r), lbCertUploadCmd(r), lbCertDeleteCmd(r))
}

func lbMachinesCmd(r *run) *cobra.Command {
	return group("machines", "The machines behind a load balancer", []string{"machine", "vms", "vm"},
		lbMachinesAddCmd(r), lbMachinesRemoveCmd(r))
}

func lbListenersCmd(r *run) *cobra.Command {
	return group("listeners", "A load balancer's listeners: the public ports it passes on", []string{"listener"},
		lbListenerAddCmd(r), lbListenerUpdateCmd(r), lbListenerRemoveCmd(r))
}

// lbTarget finds the VPC and one of its load balancers (name, address or id).
func lbTarget(ctx context.Context, c *wec.Client, vpc, ref string) (*wec.VPC, *wec.LoadBalancer, error) {
	v, err := c.FindVPC(ctx, vpc)
	if err != nil {
		return nil, nil, err
	}
	lb, err := c.FindLoadBalancer(ctx, v.ID, ref)
	return v, lb, err
}

func addVPCFlag(r *run, cmd *cobra.Command, vpc *string) {
	cmd.Flags().StringVar(vpc, "vpc", "", "the VPC (name or id)")
	_ = cmd.MarkFlagRequired("vpc")
	netCompleteFlag(r, cmd, "vpc", "vpc", listVPCNames)
}

// parseListener reads PUBLIC:PRIVATE[,key=value...] (see listenerHelp).
func parseListener(s string) (wec.ListenerSpec, error) {
	var spec wec.ListenerSpec
	parts := strings.Split(s, ",")
	ports := strings.SplitN(parts[0], ":", 2)
	if len(ports) != 2 {
		return spec, usagef("listener %q: write it as PUBLIC:PRIVATE, e.g. 80:8080", s)
	}
	var err error
	if spec.PublicPort, err = strconv.Atoi(strings.TrimSpace(ports[0])); err != nil {
		return spec, usagef("listener %q: the public port must be a number", s)
	}
	if spec.PrivatePort, err = strconv.Atoi(strings.TrimSpace(ports[1])); err != nil {
		return spec, usagef("listener %q: the private port must be a number", s)
	}
	for _, kv := range parts[1:] {
		key, value, ok := strings.Cut(strings.TrimSpace(kv), "=")
		switch {
		case !ok:
			return spec, usagef("listener %q: %q isn't key=value", s, kv)
		case key == "algorithm":
			spec.Algorithm = value
		case key == "sticky":
			spec.Sticky = value
		case key == "protocol":
			spec.Protocol = value
		case key == "cert":
			spec.CertificateID = value // a name until resolveCerts
		case key == "allow":
			spec.AllowedSources = strings.Split(value, "|")
		case key == "vm":
			refs := vmRefs(strings.Split(value, "|")) // names until resolveListenerVMs
			spec.MachineIDs = &refs
		case key == "health":
			if spec.HealthCheck == nil {
				spec.HealthCheck = &wec.HealthCheck{}
			}
			if value != "tcp" {
				spec.HealthCheck.Path = value
			}
		case key == "health-interval":
			if spec.HealthCheck == nil {
				spec.HealthCheck = &wec.HealthCheck{}
			}
			if spec.HealthCheck.Interval, err = strconv.Atoi(value); err != nil {
				return spec, usagef("listener %q: health-interval must be a number of seconds", s)
			}
		default:
			return spec, usagef("listener %q: unknown setting %q (algorithm, sticky, protocol, cert, allow, vm, health or health-interval)", s, key)
		}
	}
	return spec, nil
}

// resolveCert turns a certificate name into its id.
func resolveCert(ctx context.Context, c *wec.Client, ref string) (string, error) {
	if ref == "" {
		return "", nil
	}
	cert, err := c.FindCertificate(ctx, ref)
	if err != nil {
		return "", err
	}
	return cert.ID, nil
}

// vmRefs reads a listener's machines: "none" alone is an empty list.
func vmRefs(refs []string) []string {
	if len(refs) == 1 && refs[0] == "none" {
		return []string{}
	}
	return refs
}

// resolveListenerVMs turns the machine names a listener has into ids.
func resolveListenerVMs(ctx context.Context, c *wec.Client, spec *wec.ListenerSpec) error {
	if spec.MachineIDs == nil {
		return nil
	}
	ids, _, err := machineIDs(ctx, c, *spec.MachineIDs)
	if err != nil {
		return err
	}
	spec.MachineIDs = &ids
	return nil
}

// warnings lists the steps an operation couldn't apply, one per line.
func warnings(op *wec.Operation) string {
	out := ""
	for _, w := range op.Warnings {
		where := ""
		if w.PublicPort != 0 {
			where = "port " + strconv.Itoa(w.PublicPort) + ": "
		}
		out += ui.Yellow.Render("! "+where+w.Message) + "\n"
	}
	return out
}

// machineIDs turns VM names or ids into ids.
func machineIDs(ctx context.Context, c *wec.Client, refs []string) ([]string, []string, error) {
	ids, names := make([]string, len(refs)), make([]string, len(refs))
	for i, ref := range refs {
		m, err := c.GetMachine(ctx, ref)
		if err != nil {
			return nil, nil, err
		}
		ids[i], names[i] = m.ID, m.Name
	}
	return ids, names, nil
}

// findListener finds a balancer's listener by public port or id.
func findListener(lb *wec.LoadBalancer, ref string) (*wec.LoadBalancerListener, error) {
	for i, l := range lb.Listeners {
		if strconv.Itoa(l.PublicPort) == ref || strings.EqualFold(l.ID, ref) {
			return &lb.Listeners[i], nil
		}
	}
	return nil, &wec.APIError{Status: 404, Code: "not_found",
		Message: fmt.Sprintf("%s has no listener on port %s", lb.Name, ref)}
}

func listenerText(l wec.LoadBalancerListener) string {
	return fmt.Sprintf("%d → %d", l.PublicPort, l.PrivatePort)
}

func sourcesText(l wec.LoadBalancerListener) string {
	if len(l.AllowedSources) == 0 {
		return "anyone"
	}
	return strings.Join(l.AllowedSources, "\n")
}

func healthText(l wec.LoadBalancerListener) string {
	switch {
	case l.HealthCheck == nil:
		return ui.Dim.Render("tcp check")
	case l.HealthCheck.Path == "":
		return fmt.Sprintf("tcp every %ds", l.HealthCheck.Interval)
	default:
		return fmt.Sprintf("%s every %ds", l.HealthCheck.Path, l.HealthCheck.Interval)
	}
}

func protocolText(l wec.LoadBalancerListener) string {
	if l.Certificate == nil {
		return l.Protocol
	}
	return l.Protocol + "\n" + ui.Dim.Render(dash(l.Certificate.Name))
}

// usesMachine reports whether a listener passes connections to a machine (id).
func usesMachine(l wec.LoadBalancerListener, id string) bool {
	return l.MachineIDs == nil || slices.Contains(l.MachineIDs, id)
}

func lbState(s string) string {
	if s == "ready" {
		return ui.Green.Render(s)
	}
	return ui.Yellow.Render(s)
}

func lbListCmd(r *run) *cobra.Command {
	var vpc string
	cmd := &cobra.Command{
		Use:     "list --vpc <vpc>",
		Aliases: []string{"ls"},
		Short:   "List a VPC's load balancers",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := r.client()
			if err != nil {
				return err
			}
			v, err := c.FindVPC(cmd.Context(), vpc)
			if err != nil {
				return err
			}
			lbs, err := c.ListLoadBalancers(cmd.Context(), v.ID)
			if err != nil {
				return err
			}
			ids := make([]string, len(lbs))
			for i, lb := range lbs {
				ids[i] = lb.ID
			}
			return r.show(lbs, ids, func() string {
				if len(lbs) == 0 {
					return ui.Dim.Render(v.Name+" has no load balancers.") + "\n" +
						ui.Dim.Render(r.app.Refs("  create one with: gowec lb create <name> --vpc "+v.Name+" --subnet <subnet> --listener 80:80")) + "\n"
				}
				rows := make([][]string, len(lbs))
				for i, lb := range lbs {
					ports := make([]string, len(lb.Listeners))
					for j, l := range lb.Listeners {
						ports[j] = listenerText(l)
					}
					running := 0
					for _, m := range lb.Machines {
						if m.State == "Running" {
							running++
						}
					}
					rows[i] = []string{ui.Bold.Render(dash(lb.Name)), lb.Address, strings.Join(ports, "\n"),
						fmt.Sprintf("%d of %d running", running, len(lb.Machines)), lbState(lb.State), ui.Dim.Render(lb.ID)}
				}
				return ui.RowTable([]string{"NAME", "ADDRESS", "LISTENERS", "MACHINES", "STATE", "ID"}, rows)
			})
		},
	}
	addVPCFlag(r, cmd, &vpc)
	return cmd
}

func lbGetCmd(r *run) *cobra.Command {
	var vpc string
	cmd := &cobra.Command{
		Use:     "get <lb> --vpc <vpc>",
		Aliases: []string{"show"},
		Short:   "Show a load balancer: its address, listeners and machines",
		Long:    "Show a load balancer (name, address or id). A machine's state is the machine's\nown; load balancers don't report health yet.",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := r.client()
			if err != nil {
				return err
			}
			_, lb, err := lbTarget(cmd.Context(), c, vpc, args[0])
			if err != nil {
				return err
			}
			return r.show(lb, []string{lb.ID}, func() string { return lbTable(lb) })
		},
	}
	addVPCFlag(r, cmd, &vpc)
	return cmd
}

func lbTable(lb *wec.LoadBalancer) string {
	out := ui.Pairs([][2]string{
		{"Name", ui.Bold.Render(dash(lb.Name))},
		{"Address", lb.Address},
		{"Subnet", dash(strings.TrimSpace(lb.Subnet.Name + "  " + ui.Dim.Render(lb.Subnet.CIDR)))},
		{"State", lbState(lb.State)},
	})
	listeners := make([][]string, len(lb.Listeners))
	for i, l := range lb.Listeners {
		listeners[i] = []string{listenerText(l), protocolText(l), dash(l.Algorithm), dash(l.Sticky),
			sourcesText(l), healthText(l), ui.Dim.Render(l.ID)}
	}
	out += "\n" + ui.RowTable([]string{"LISTENER", "PROTOCOL", "ALGORITHM", "STICKY", "SOURCES", "HEALTH", "ID"}, listeners)
	if len(lb.Machines) == 0 {
		return out + "\n" + ui.Dim.Render("No machines behind it yet: gowec lb machines add "+lb.Name+" --vpc <vpc> --vm <vm>") + "\n"
	}
	machines := make([][]string, len(lb.Machines))
	for i, m := range lb.Machines {
		ports := []string{}
		for _, l := range lb.Listeners {
			if usesMachine(l, m.ID) {
				ports = append(ports, strconv.Itoa(l.PublicPort))
			}
		}
		machines[i] = []string{ui.Bold.Render(dash(m.Name)), dash(m.PrivateAddress), strings.Join(ports, ", "),
			ui.State(m.State), ui.Dim.Render(m.ID)}
	}
	out += "\n" + ui.RowTable([]string{"MACHINE", "ADDRESS", "PORTS", "STATE", "ID"}, machines)
	for _, l := range lb.Listeners {
		if l.MachineIDs != nil && len(l.MachineIDs) == 0 {
			out += ui.Yellow.Render(fmt.Sprintf("! port %d has no machines: visitors get no answer", l.PublicPort)) + "\n"
		}
	}
	return out
}

func lbCreateCmd(r *run) *cobra.Command {
	var vpc, subnet string
	var listeners, vms []string
	cmd := &cobra.Command{
		Use:     "create <name> --vpc <vpc> --subnet <subnet> --listener <spec>... [--vm <vm>...]",
		Aliases: []string{"new"},
		Short:   "Create a load balancer on a new public address",
		Long: "Create a load balancer on a new public address of the VPC. It sends each\n" +
			"listener's public port to the machines on one subnet. On postpaid the address\n" +
			"is billed like any other. On prepaid the balancer costs its address: a month is\n" +
			"charged to the wallet when it is created, and deleting it releases the address.\n" +
			"gowec shows the price and asks first; in scripts you pass --yes.\n\n" +
			listenerHelp,
		Example: "  gowec lb create web --vpc prod --subnet front --listener 80:8080 --listener 443:8443 --vm web-1,web-2\n" +
			"  gowec lb create app --vpc prod --subnet front --listener 80:80 --listener 8080:80,vm=api-1 --vm web-1,web-2",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			body := wec.CreateLoadBalancer{Name: args[0], MachineIDs: []string{}}
			for _, s := range listeners {
				spec, err := parseListener(s)
				if err != nil {
					return err
				}
				body.Listeners = append(body.Listeners, spec)
			}
			c, err := r.client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			for i := range body.Listeners {
				if body.Listeners[i].CertificateID, err = resolveCert(ctx, c, body.Listeners[i].CertificateID); err != nil {
					return err
				}
			}
			v, err := c.FindVPC(ctx, vpc)
			if err != nil {
				return err
			}
			n, err := c.FindSubnet(ctx, v.ID, subnet)
			if err != nil {
				return err
			}
			body.SubnetID = n.ID
			if len(vms) > 0 {
				if body.MachineIDs, _, err = machineIDs(ctx, c, vms); err != nil {
					return err
				}
			}
			// A machine only a listener names joins the balancer, and --vm stays
			// what the listeners without vm= use.
			shared := body.MachineIDs
			for i := range body.Listeners {
				if err := resolveListenerVMs(ctx, c, &body.Listeners[i]); err != nil {
					return err
				}
				if own := body.Listeners[i].MachineIDs; own != nil {
					for _, id := range *own {
						if !slices.Contains(body.MachineIDs, id) {
							body.MachineIDs = append(slices.Clone(body.MachineIDs), id)
						}
					}
				}
			}
			if len(body.MachineIDs) > len(shared) {
				for i := range body.Listeners {
					if body.Listeners[i].MachineIDs == nil {
						body.Listeners[i].MachineIDs = &shared
					}
				}
			}
			spin := ui.StartSpinner(r.app.Err, r.tty(), "Pricing…")
			quote, err := c.QuoteLoadBalancer(ctx, v.ID)
			spin.Stop()
			var apiErr *wec.APIError
			if errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound {
				quote, err = &wec.MonthQuote{}, nil // an API from before the quote: nothing to show
			}
			if err != nil {
				return err
			}
			question := fmt.Sprintf("Create load balancer %s on %s? It reserves a new public address.%s",
				body.Name, n.Name, chargeNote(quote))
			if err := r.confirm(question, "creating a load balancer reserves an address and can charge the wallet"); err != nil {
				return err
			}
			accepted, err := c.CreateLoadBalancer(ctx, v.ID, body, r.idempotencyKey())
			if err != nil {
				return err
			}
			r.app.ForgetNames()
			op := &accepted.Operation
			if r.detach && op.OperationID != "" {
				return r.show(accepted, []string{accepted.LoadBalancerID}, func() string {
					return ui.Success("Creating "+body.Name+" · operation "+op.OperationID) + "\n"
				})
			}
			spin = ui.StartSpinner(r.app.Err, r.tty(), "Creating "+body.Name+"…")
			op, err = c.WaitOperation(ctx, op, nil)
			spin.Stop()
			if err != nil {
				return err
			}
			if op.Status == "failed" {
				return fmt.Errorf("%s", dash(op.ErrorDetail))
			}
			lb, err := c.GetLoadBalancer(ctx, v.ID, accepted.LoadBalancerID)
			if err != nil {
				return r.show(op, []string{accepted.LoadBalancerID}, func() string { return ui.Success("Created "+body.Name) + "\n" })
			}
			return r.show(lb, []string{lb.ID}, func() string {
				return ui.Success("Created "+lb.Name+" on "+lb.Address) + "\n" + warnings(op) + "\n" + lbTable(lb)
			})
		},
	}
	f := cmd.Flags()
	addVPCFlag(r, cmd, &vpc)
	f.StringVar(&subnet, "subnet", "", "the VPC subnet its machines are on (name or id)")
	f.StringArrayVar(&listeners, "listener", nil, "a listener, PUBLIC:PRIVATE[,key=value…]; repeat for more (1 to 10)")
	f.StringSliceVar(&vms, "vm", nil, "machines for every listener without its own vm=, comma-separated (name or id)")
	_ = cmd.MarkFlagRequired("subnet")
	_ = cmd.MarkFlagRequired("listener")
	netCompleteFlag(r, cmd, "subnet", "network", listNetworkNames)
	netCompleteFlag(r, cmd, "vm", "vm", listMachineNames)
	return cmd
}

func lbDeleteCmd(r *run) *cobra.Command {
	var vpc string
	var release bool
	cmd := &cobra.Command{
		Use:     "delete <lb> --vpc <vpc> [--release-address]",
		Aliases: []string{"rm", "remove"},
		Short:   "Delete a load balancer (its address is kept unless --release-address; on prepaid it always goes)",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := r.client()
			if err != nil {
				return err
			}
			v, lb, err := lbTarget(cmd.Context(), c, vpc, args[0])
			if err != nil {
				return err
			}
			question := fmt.Sprintf("Delete %s? Visitors to %s stop reaching your machines; the address stays yours.", lb.Name, lb.Address)
			if release {
				question = fmt.Sprintf("Delete %s and release %s? You may not get the same address again.", lb.Name, lb.Address)
			}
			if err := r.confirm(question, "deleting a load balancer"); err != nil {
				return err
			}
			op, err := c.DeleteLoadBalancer(cmd.Context(), v.ID, lb.ID, release)
			if err != nil {
				return err
			}
			r.app.ForgetNames()
			return r.waitOperation(cmd.Context(), c, op, "Deleting "+lb.Name, "Deleted "+lb.Name)
		},
	}
	addVPCFlag(r, cmd, &vpc)
	cmd.Flags().BoolVar(&release, "release-address", false, "also give the public address back (always, on prepaid)")
	return cmd
}

func lbMachinesAddCmd(r *run) *cobra.Command {
	var vpc string
	var vms, ports []string
	cmd := &cobra.Command{
		Use:     "add <lb> --vpc <vpc> --vm <vm>[,<vm>…] [--port <port>[,<port>…]]",
		Short:   "Put machines from the balancer's subnet behind every listener, or only some",
		Example: "  gowec lb machines add web --vpc prod --vm web-3\n  gowec lb machines add web --vpc prod --vm api-1 --port 8080",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := r.client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			v, lb, err := lbTarget(ctx, c, vpc, args[0])
			if err != nil {
				return err
			}
			listenerIDs, where := make([]string, len(ports)), lb.Name
			for i, port := range ports {
				l, err := findListener(lb, port)
				if err != nil {
					return err
				}
				listenerIDs[i] = l.ID
			}
			if len(ports) > 0 {
				where += " on port " + strings.Join(ports, ", ")
			}
			ids, names, err := machineIDs(ctx, c, vms)
			if err != nil {
				return err
			}
			op, err := c.AddLoadBalancerMachines(ctx, v.ID, lb.ID, ids, listenerIDs, r.idempotencyKey())
			if err != nil {
				return err
			}
			list := strings.Join(names, ", ")
			return r.waitOperation(ctx, c, op, "Adding "+list+" to "+where, "Added "+list+" to "+where)
		},
	}
	addVPCFlag(r, cmd, &vpc)
	cmd.Flags().StringSliceVar(&vms, "vm", nil, "machines to add, comma-separated (name or id)")
	cmd.Flags().StringSliceVar(&ports, "port", nil, "only on these public ports, comma-separated (default: every listener)")
	_ = cmd.MarkFlagRequired("vm")
	netCompleteFlag(r, cmd, "vm", "vm", listMachineNames)
	return cmd
}

func lbMachinesRemoveCmd(r *run) *cobra.Command {
	var vpc, vm string
	cmd := &cobra.Command{
		Use:     "remove <lb> --vpc <vpc> --vm <vm>",
		Aliases: []string{"rm"},
		Short:   "Take a machine out of a load balancer (the machine itself is not changed)",
		Long: "Take a machine out of a load balancer: off every port. The machine itself is not\n" +
			"changed. To take it off one port only, set that port's machines with\n" +
			"gowec lb listeners update <lb> <port> --vm.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := r.client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			v, lb, err := lbTarget(ctx, c, vpc, args[0])
			if err != nil {
				return err
			}
			ids, names, err := machineIDs(ctx, c, []string{vm})
			if err != nil {
				return err
			}
			question := fmt.Sprintf("Take %s out of %s? %s stops sending it connections; the machine stays as it is.", names[0], lb.Name, lb.Name)
			if err := r.confirm(question, "removing a machine from a load balancer"); err != nil {
				return err
			}
			op, err := c.RemoveLoadBalancerMachine(ctx, v.ID, lb.ID, ids[0])
			if err != nil {
				return err
			}
			return r.waitOperation(ctx, c, op, "Taking "+names[0]+" out of "+lb.Name, "Took "+names[0]+" out of "+lb.Name)
		},
	}
	addVPCFlag(r, cmd, &vpc)
	cmd.Flags().StringVar(&vm, "vm", "", "the machine to take out (name or id)")
	_ = cmd.MarkFlagRequired("vm")
	netCompleteFlag(r, cmd, "vm", "vm", listMachineNames)
	return cmd
}

func lbListenerAddCmd(r *run) *cobra.Command {
	var vpc string
	cmd := &cobra.Command{
		Use:     "add <lb> <spec> --vpc <vpc>",
		Short:   "Add a listener; the balancer's machines join it unless you name some",
		Long:    "Add a listener to a load balancer (up to 10). The balancer's machines join it,\nor only the ones in vm=.\n\n" + listenerHelp,
		Example: "  gowec lb listeners add web 443:8443,algorithm=leastconn --vpc prod",
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			spec, err := parseListener(args[1])
			if err != nil {
				return err
			}
			c, err := r.client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			if spec.CertificateID, err = resolveCert(ctx, c, spec.CertificateID); err != nil {
				return err
			}
			v, lb, err := lbTarget(ctx, c, vpc, args[0])
			if err != nil {
				return err
			}
			if err := resolveListenerVMs(ctx, c, &spec); err != nil {
				return err
			}
			op, err := c.AddListener(ctx, v.ID, lb.ID, spec, r.idempotencyKey())
			if err != nil {
				return err
			}
			port := strconv.Itoa(spec.PublicPort)
			return r.waitOperation(ctx, c, op, "Adding port "+port+" to "+lb.Name, lb.Name+" listens on port "+port)
		},
	}
	addVPCFlag(r, cmd, &vpc)
	return cmd
}

func lbListenerUpdateCmd(r *run) *cobra.Command {
	var vpc, cert, healthPath string
	var allow, vms []string
	var healthInterval int
	var noHealth bool
	var changes wec.ListenerChanges
	cmd := &cobra.Command{
		Use:   "update <lb> <port|id> --vpc <vpc> [--algorithm <a>] [--sticky <s>] [--allow <cidr>…] [--cert <cert>] [--vm <vm>…] [--health-path <path>]",
		Short: "Change a listener's algorithm, stickiness, sources, certificate, machines or health check (ports can't change)",
		Long: "Change how a listener spreads connections. Its ports can't change: remove it and\n" +
			"add another.\n\nalgorithm: roundrobin, leastconn or source\n" +
			"sticky:    none, source, or cookie (only on public port 80)\n" +
			"allow:     who can connect, repeated; --allow anyone opens it again. Where the\n" +
			"           region can't change it in place, remove the listener and add it again\n" +
			"cert:      swap an https listener's certificate (name or id)\n" +
			"vm:        replaces this port's machines (--vm none: no machines); other ports\n" +
			"           keep theirs\n" +
			"health:    --health-path /health (or tcp) and --health-interval; --no-health removes it",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("allow") {
				sources := []string{}
				if !(len(allow) == 1 && allow[0] == "anyone") {
					sources = allow
				}
				changes.AllowedSources = &sources
			}
			if healthPath != "" || healthInterval != 0 {
				changes.HealthCheck = &wec.HealthCheck{Interval: healthInterval}
				if healthPath != "tcp" {
					changes.HealthCheck.Path = healthPath
				}
			}
			changes.RemoveHealthCheck = noHealth
			if changes.Empty() && cert == "" && !cmd.Flags().Changed("vm") {
				return usagef("pass at least one of --algorithm, --sticky, --allow, --cert, --vm, --health-path or --no-health")
			}
			c, err := r.client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			if changes.CertificateID, err = resolveCert(ctx, c, cert); err != nil {
				return err
			}
			v, lb, err := lbTarget(ctx, c, vpc, args[0])
			if err != nil {
				return err
			}
			l, err := findListener(lb, args[1])
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("vm") {
				ids, _, err := machineIDs(ctx, c, vmRefs(vms))
				if err != nil {
					return err
				}
				changes.MachineIDs = &ids
			}
			op, err := c.UpdateListener(ctx, v.ID, lb.ID, l.ID, changes)
			if err != nil {
				return err
			}
			port := strconv.Itoa(l.PublicPort)
			return r.waitOperation(ctx, c, op, "Changing port "+port+" on "+lb.Name, "Changed port "+port+" on "+lb.Name)
		},
	}
	addVPCFlag(r, cmd, &vpc)
	cmd.Flags().StringVar(&changes.Algorithm, "algorithm", "", "roundrobin, leastconn or source")
	cmd.Flags().StringVar(&changes.Sticky, "sticky", "", "none, source or cookie")
	cmd.Flags().StringArrayVar(&allow, "allow", nil, "an IPv4 address or range that may connect; repeat; anyone to open it")
	cmd.Flags().StringVar(&cert, "cert", "", "the certificate for an https listener (name or id)")
	cmd.Flags().StringSliceVar(&vms, "vm", nil, "this port's machines, comma-separated (name or id), or none")
	cmd.Flags().StringVar(&healthPath, "health-path", "", "health check path, e.g. /health, or tcp")
	cmd.Flags().IntVar(&healthInterval, "health-interval", 0, "seconds between health checks")
	cmd.Flags().BoolVar(&noHealth, "no-health", false, "remove the health check")
	cmd.MarkFlagsMutuallyExclusive("health-path", "no-health")
	_ = cmd.RegisterFlagCompletionFunc("algorithm", fixed("roundrobin", "leastconn", "source"))
	_ = cmd.RegisterFlagCompletionFunc("sticky", fixed("none", "source", "cookie"))
	netCompleteFlag(r, cmd, "vm", "vm", listMachineNames)
	return cmd
}

func lbListenerRemoveCmd(r *run) *cobra.Command {
	var vpc string
	cmd := &cobra.Command{
		Use:     "remove <lb> <port|id> --vpc <vpc>",
		Aliases: []string{"rm", "delete"},
		Short:   "Remove a listener (not the last one: delete the balancer instead)",
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := r.client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			v, lb, err := lbTarget(ctx, c, vpc, args[0])
			if err != nil {
				return err
			}
			l, err := findListener(lb, args[1])
			if err != nil {
				return err
			}
			port := strconv.Itoa(l.PublicPort)
			question := fmt.Sprintf("Remove the listener on port %s? Visitors to %s on port %s stop reaching your machines.", port, lb.Address, port)
			if err := r.confirm(question, "removing a listener"); err != nil {
				return err
			}
			op, err := c.DeleteListener(ctx, v.ID, lb.ID, l.ID)
			if err != nil {
				return err
			}
			return r.waitOperation(ctx, c, op, "Removing port "+port+" from "+lb.Name, "Removed port "+port+" from "+lb.Name)
		},
	}
	addVPCFlag(r, cmd, &vpc)
	return cmd
}

func lbCertListCmd(r *run) *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List your certificates for https listeners",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := r.client()
			if err != nil {
				return err
			}
			certs, err := c.ListCertificates(cmd.Context())
			if err != nil {
				return err
			}
			ids := make([]string, len(certs))
			for i, cert := range certs {
				ids[i] = cert.ID
			}
			return r.show(certs, ids, func() string {
				if len(certs) == 0 {
					return ui.Dim.Render("No certificates yet: gowec lb certs upload <name> --cert cert.pem --key key.pem") + "\n"
				}
				rows := make([][]string, len(certs))
				for i, cert := range certs {
					used := make([]string, len(cert.UsedBy))
					for j, u := range cert.UsedBy {
						used[j] = fmt.Sprintf("%s :%d", dash(u.LoadBalancerName), u.PublicPort)
					}
					rows[i] = []string{ui.Bold.Render(dash(cert.Name)), dash(cert.Subject), dash(cert.Expires),
						dash(strings.Join(used, "\n")), ui.Dim.Render(cert.ID)}
				}
				return ui.RowTable([]string{"NAME", "SUBJECT", "EXPIRES", "USED BY", "ID"}, rows)
			})
		},
	}
}

func lbCertUploadCmd(r *run) *cobra.Command {
	var certFile, keyFile, chainFile string
	cmd := &cobra.Command{
		Use:     "upload <name> --cert <file> --key <file> [--chain <file>]",
		Short:   "Upload a certificate for https listeners (PEM; the key without a passphrase)",
		Example: "  gowec lb certs upload web-cert --cert fullchain.pem --key privkey.pem",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			body := wec.UploadCertificate{Name: args[0]}
			for _, f := range []struct {
				path string
				into *string
			}{{certFile, &body.Certificate}, {keyFile, &body.PrivateKey}, {chainFile, &body.Chain}} {
				if f.path == "" {
					continue
				}
				data, err := os.ReadFile(f.path)
				if err != nil {
					return usagef("%v", err)
				}
				*f.into = string(data)
			}
			c, err := r.client()
			if err != nil {
				return err
			}
			cert, err := c.UploadCertificate(cmd.Context(), body)
			if err != nil {
				return err
			}
			return r.show(cert, []string{cert.ID}, func() string {
				return ui.Success("Uploaded "+cert.Name+" ("+dash(cert.Subject)+", expires "+dash(cert.Expires)+")") + "\n"
			})
		},
	}
	cmd.Flags().StringVar(&certFile, "cert", "", "the certificate, a PEM file")
	cmd.Flags().StringVar(&keyFile, "key", "", "its private key, a PEM file without a passphrase")
	cmd.Flags().StringVar(&chainFile, "chain", "", "intermediate certificates, a PEM file")
	_ = cmd.MarkFlagRequired("cert")
	_ = cmd.MarkFlagRequired("key")
	return cmd
}

func lbCertDeleteCmd(r *run) *cobra.Command {
	return &cobra.Command{
		Use:     "delete <cert>",
		Aliases: []string{"rm", "remove"},
		Short:   "Delete a certificate no listener uses",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := r.client()
			if err != nil {
				return err
			}
			cert, err := c.FindCertificate(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if err := r.confirm("Delete certificate "+cert.Name+"?", "deleting a certificate"); err != nil {
				return err
			}
			if err := c.DeleteCertificate(cmd.Context(), cert.ID); err != nil {
				return err
			}
			return r.show(cert, []string{cert.ID}, func() string { return ui.Success("Deleted "+cert.Name) + "\n" })
		},
	}
}
