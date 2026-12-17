package cli

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/WiLine-Edge-Cloud/gowec/internal/ui"
	"github.com/WiLine-Edge-Cloud/gowec/pkg/wec"
)

func machineCmd(r *run) *cobra.Command {
	return group("vm", "Virtual machines", []string{"vms", "machine", "machines", "instance", "instances"},
		machineListCmd(r), machineGetCmd(r), machineCreateCmd(r),
		machineActionCmd(r, "start", "Start a stopped VM", "Starting", "is running",
			func(c *wec.Client, cmd *cobra.Command, m string) (*wec.JobAccepted, error) {
				return c.StartMachine(cmd.Context(), m)
			}),
		machineStopCmd(r),
		machineActionCmd(r, "reboot", "Reboot a running VM", "Rebooting", "rebooted",
			func(c *wec.Client, cmd *cobra.Command, m string) (*wec.JobAccepted, error) {
				return c.RebootMachine(cmd.Context(), m)
			}),
		machineResizeCmd(r), machineRenameCmd(r), machineDeleteCmd(r),
	)
}

// machineArg completes a machine name as the first argument.
func machineArg(r *run) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return r.completeNames("vm", listMachineNames)
}

func listMachineNames(ctx context.Context, c *wec.Client) ([]string, error) {
	machines, err := c.ListMachines(ctx, wec.ListOptions{})
	names := make([]string, len(machines))
	for i, m := range machines {
		names[i] = m.Name
	}
	return names, err
}

func machineListCmd(r *run) *cobra.Command {
	var status, name string
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List VMs",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := r.client()
			if err != nil {
				return err
			}
			machines, err := c.ListMachines(cmd.Context(), wec.ListOptions{Name: name, Status: status})
			if err != nil {
				return err
			}
			ids := make([]string, len(machines))
			for i, m := range machines {
				ids[i] = m.ID
			}
			if r.output != "table" || r.quiet {
				return r.show(machines, ids, nil)
			}
			spin := ui.StartSpinner(r.app.Err, r.tty(), "Loading VMs…")
			views := machineViews(cmd.Context(), c, machines)
			spin.Stop()
			return r.show(machines, ids, func() string { return machineTable(views) })
		},
	}
	cmd.Flags().StringVar(&status, "status", "", "only VMs in this state (running, stopped, …)")
	cmd.Flags().StringVar(&name, "name", "", "only the VM with this name")
	_ = cmd.RegisterFlagCompletionFunc("status", fixed("running", "stopped", "starting", "stopping", "error"))
	return cmd
}

func memory(mb int) string {
	if mb%1024 == 0 {
		return fmt.Sprintf("%dg", mb/1024)
	}
	if mb > 1024 {
		return fmt.Sprintf("%.1fg", float64(mb)/1024)
	}
	return fmt.Sprintf("%dm", mb)
}

func machineGetCmd(r *run) *cobra.Command {
	return &cobra.Command{
		Use:               "get <vm>",
		Aliases:           []string{"show", "describe"},
		Short:             "Show one VM (by name or id)",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: machineArg(r),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := r.client()
			if err != nil {
				return err
			}
			m, err := c.GetMachine(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if r.output != "table" || r.quiet {
				return r.show(m, []string{m.ID}, nil)
			}
			v := machineViews(cmd.Context(), c, []wec.Machine{*m})[0]
			return r.show(m, []string{m.ID}, func() string { return machineDetail(v) })
		},
	}
}

// machineDetail is one machine with everything the instances table shows.
func machineDetail(v machineView) string {
	pairs := [][2]string{
		{"Name", ui.Bold.Render(v.Name) + " " + machineBadges(v.Machine)},
		{"Status", ui.State(v.State)},
		{"ID", ui.Dim.Render(v.ID)},
		{"System", machineSystem(v.Machine)},
		{"Resources", oneLine(machineResources(v)) + ui.Dim.Render("  "+v.ServiceOfferingName)},
		{"Usage 24h", oneLine(machineUsage(v))},
		{"Zone", zoneName(v.ZoneName)},
		{"Public IP", dash(v.PublicIP)},
	}
	for _, a := range v.Addresses {
		label := a.IPAddress + "  " + ui.Dim.Render(a.NetworkName)
		if a.IsDefault {
			label += ui.Dim.Render(" (default)")
		}
		pairs = append(pairs, [2]string{"Network", label})
	}
	backups := ui.Dim.Render("No backups")
	if v.BackupOfferingID != "" {
		backups = ui.Green.Render("✓") + " Daily" + ui.Dim.Render("  "+v.BackupOfferingName)
	}
	pairs = append(pairs, [2]string{"Backups", backups})
	pairs = append(pairs, [2]string{"Created", oneLine(created(v.Created, time.Now()))})
	if v.DeleteProtection {
		pairs = append(pairs, [2]string{"Protected", "delete protection is on"})
	}
	return ui.Pairs(pairs)
}

func machineSystem(m wec.Machine) string {
	if m.OSName == "" || m.OSName == m.TemplateName {
		return dash(m.TemplateName)
	}
	return m.OSName + ui.Dim.Render("  "+m.TemplateName)
}

// oneLine joins a two-line table cell for a key/value view.
func oneLine(cell string) string {
	parts := strings.Split(cell, "\n")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return strings.Join(parts, "  ")
}

// machineLabel names a machine in a question, with what tells it apart from
// another: its state and its address.
func machineLabel(m *wec.Machine) string {
	detail := m.State
	if m.PublicIP != "" {
		detail += ", " + m.PublicIP
	} else if len(m.Addresses) > 0 {
		detail += ", " + m.Addresses[0].IPAddress
	}
	return fmt.Sprintf("%s (%s)", m.Name, detail)
}

type machineAction func(c *wec.Client, cmd *cobra.Command, machine string) (*wec.JobAccepted, error)

func machineActionCmd(r *run, use, short, doing, done string, act machineAction) *cobra.Command {
	return &cobra.Command{
		Use:               use + " <vm>",
		Short:             short,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: machineArg(r),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := r.client()
			if err != nil {
				return err
			}
			accepted, err := act(c, cmd, args[0])
			if err != nil {
				return err
			}
			return r.waitJob(cmd.Context(), c, accepted, doing+" "+args[0], args[0]+" "+done)
		},
	}
}

func machineStopCmd(r *run) *cobra.Command {
	var force bool
	cmd := machineActionCmd(r, "stop", "Stop a running VM", "Stopping", "is stopped",
		func(c *wec.Client, cmd *cobra.Command, m string) (*wec.JobAccepted, error) {
			if force {
				vm, err := c.GetMachine(cmd.Context(), m)
				if err != nil {
					return nil, err
				}
				if err := r.confirm("Pull the plug on "+machineLabel(vm)+"? What it hasn't written to disk is lost.",
					"a forced stop can lose data"); err != nil {
					return nil, err
				}
				m = vm.ID
			}
			return c.StopMachine(cmd.Context(), m, force)
		})
	cmd.Flags().BoolVar(&force, "force", false, "pull the plug instead of shutting down cleanly")
	return cmd
}

func machineResizeCmd(r *run) *cobra.Command {
	var size string
	cmd := &cobra.Command{
		Use:               "resize <vm> --size <size>",
		Short:             "Change a VM's size (it may cost more)",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: machineArg(r),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := r.client()
			if err != nil {
				return err
			}
			m, err := c.GetMachine(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if err := r.confirm(fmt.Sprintf("Resize %s from %s to %s? The new size may cost more.", machineLabel(m),
				m.ServiceOfferingName, size), "resizing can spend"); err != nil {
				return err
			}
			accepted, err := c.ResizeMachine(cmd.Context(), m.ID, size, r.idempotencyKey())
			if err != nil {
				return err
			}
			return r.waitJob(cmd.Context(), c, accepted, "Resizing "+m.Name, m.Name+" is now "+size)
		},
	}
	cmd.Flags().StringVar(&size, "size", "", "the new size, by name or id (gowec size list)")
	_ = cmd.MarkFlagRequired("size")
	return cmd
}

func machineRenameCmd(r *run) *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Use:               "rename <vm> --name <new-name>",
		Short:             "Rename a VM",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: machineArg(r),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := r.client()
			if err != nil {
				return err
			}
			accepted, err := c.RenameMachine(cmd.Context(), args[0], name)
			if err != nil {
				return err
			}
			r.app.ForgetNames()
			return r.waitJob(cmd.Context(), c, accepted, "Renaming "+args[0], args[0]+" is now "+name)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "the new name")
	_ = cmd.MarkFlagRequired("name")
	return cmd
}

func machineDeleteCmd(r *run) *cobra.Command {
	return &cobra.Command{
		Use:               "delete <vm>",
		Aliases:           []string{"rm", "destroy"},
		Short:             "Delete a VM and its root disk",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: machineArg(r),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := r.client()
			if err != nil {
				return err
			}
			m, err := c.GetMachine(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if err := r.confirm(fmt.Sprintf("Delete %s? Its root disk is destroyed.", machineLabel(m)),
				"deleting can't be undone"); err != nil {
				return err
			}
			accepted, err := c.DeleteMachine(cmd.Context(), m.ID)
			if err != nil {
				return err
			}
			r.app.ForgetNames()
			return r.waitJob(cmd.Context(), c, accepted, "Deleting "+m.Name, m.Name+" is deleted")
		},
	}
}

func machineCreateCmd(r *run) *cobra.Command {
	var name, zone, template, sizeRef, networkRef, sshKey string
	var diskGB int
	cmd := &cobra.Command{
		Use:     "create --name <name> --zone <zone> --template <os> --size <size> --disk <gb> --network <network>",
		Aliases: []string{"launch", "new"},
		Short:   "Create a VM and start it (it is billed while it exists)",
		Long: "Create a VM and start it. gowec shows the size's price and asks first; in scripts,\n" +
			"pass --yes.",
		Example: "  gowec vm create --name web-1 --zone princeton --template \"Ubuntu 24.04 LTS\" \\\n" +
			"    --size wa-gnp-1.1c-0.5gb --disk 20 --network Default-Subnet",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if diskGB <= 0 {
				return usagef("--disk must be a size in GB, more than 0")
			}
			c, err := r.client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			zoneID, err := c.ResolveZoneID(ctx, zone)
			if err != nil {
				return err
			}
			templateID, err := c.ResolveTemplateID(ctx, template, zoneID)
			if err != nil {
				return err
			}
			size, err := c.FindSize(ctx, sizeRef, zoneID)
			if err != nil {
				return err
			}
			disk, err := c.FindRootDisk(ctx, diskGB, zoneID)
			if err != nil {
				return err
			}
			network, err := c.FindNetwork(ctx, networkRef)
			if err != nil {
				return err
			}
			body := wec.DeployMachine{Name: name, ZoneID: zoneID, TemplateID: templateID, SizeID: size.ID,
				NetworkID: network.ID, DiskOfferingID: disk.ID}
			if disk.CustomSize {
				body.DiskGB = diskGB
			}
			if sshKey != "" {
				key, err := c.FindSSHKey(ctx, sshKey)
				if err != nil {
					return err
				}
				body.SSHKeys = []string{key.Name}
			}

			if !r.yes || (r.output == "table" && !r.quiet) { // whoever is asked sees the price
				fmt.Fprint(r.app.Err, "\n"+ui.Pairs([][2]string{
					{"VM", ui.Bold.Render(name)},
					{"Size", size.Name},
					{"Zone", zone},
					{"System", template},
					{"Disk", fmt.Sprintf("%d GB", diskGB)},
					{"Network", network.Name},
					{"Price", sizePrice(ctx, c, size.ID)},
				})+"\n")
			}
			if err := r.confirm(fmt.Sprintf("Create %s? It is billed while it exists.", name), "creating a VM spends"); err != nil {
				return err
			}
			accepted, err := c.CreateMachine(ctx, body, r.idempotencyKey())
			if err != nil {
				return err
			}
			r.app.ForgetNames()
			return r.waitJob(ctx, c, accepted, "Creating "+name, name+" is running")
		},
	}
	f := cmd.Flags()
	f.StringVar(&name, "name", "", "the VM's name (letters, digits, - and _)")
	f.StringVar(&zone, "zone", "", "zone name or id (gowec zone list)")
	f.StringVar(&template, "template", "", "operating system, name or id (gowec template list)")
	f.StringVar(&sizeRef, "size", "", "size name or id (gowec size list)")
	f.IntVar(&diskGB, "disk", 0, "root disk in GB (gowec disk list)")
	f.StringVar(&networkRef, "network", "", "network name or id")
	f.StringVar(&sshKey, "ssh-key", "", "a registered SSH key's name (gowec ssh-key list)")
	for _, name := range []string{"name", "zone", "template", "size", "disk", "network"} {
		_ = cmd.MarkFlagRequired(name)
	}
	return cmd
}

// sizePrice is what a size (id) costs a month, or that it can't be read.
func sizePrice(ctx context.Context, c *wec.Client, sizeID string) string {
	prices, err := c.ListPrices(ctx)
	if err == nil {
		for _, p := range prices {
			if p.Offering.ID == sizeID && p.PricePerMonth != nil {
				return money(*p.PricePerMonth, "") + " a month for the size; the disk is billed too"
			}
		}
	}
	return "not available"
}
