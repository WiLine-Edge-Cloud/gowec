package cli

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/WiLine-Edge-Cloud/gowec/internal/ui"
	"github.com/WiLine-Edge-Cloud/gowec/pkg/wec"
)

func volumeCmd(r *run) *cobra.Command {
	return group("volume", "Disks", []string{"volumes", "vol"},
		volumeListCmd(r), volumeGetCmd(r), volumeCreateCmd(r), volumeAttachCmd(r), volumeDetachCmd(r),
		volumeResizeCmd(r), volumeDeleteCmd(r))
}

// volumeArg completes a volume name as the first argument.
func volumeArg(r *run) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return r.completeNames("volume", func(ctx context.Context, c *wec.Client) ([]string, error) {
		vols, err := c.ListVolumes(ctx, wec.ListOptions{})
		names := make([]string, len(vols))
		for i, v := range vols {
			names[i] = v.Name
		}
		return names, err
	})
}

// storageMachineFlag completes --machine with machine names.
func storageMachineFlag(r *run, cmd *cobra.Command) {
	_ = cmd.RegisterFlagCompletionFunc("vm", func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return r.app.cachedNames(r, "vm", listMachineNames), cobra.ShellCompDirectiveNoFileComp
	})
}

// storageJob follows a storage action's job. Some (deleting a volume,
// changing a policy) are done when they answer, with no job to follow.
func (r *run) storageJob(ctx context.Context, c *wec.Client, accepted *wec.JobAccepted, doing, done string) error {
	if accepted.JobID == "" {
		return r.show(accepted, []string{accepted.ResourceID}, func() string { return ui.Success(done) + "\n" })
	}
	return r.waitJob(ctx, c, accepted, doing, done)
}

func volumeKind(t string) string {
	switch strings.ToLower(t) {
	case "root":
		return "root disk"
	case "datadisk":
		return "data volume"
	}
	return strings.ToLower(t)
}

func volumeListCmd(r *run) *cobra.Command {
	var status string
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List volumes",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := r.client()
			if err != nil {
				return err
			}
			vols, err := c.ListVolumes(cmd.Context(), wec.ListOptions{Status: status})
			if err != nil {
				return err
			}
			ids := make([]string, len(vols))
			for i, v := range vols {
				ids[i] = v.ID
			}
			return r.show(vols, ids, func() string {
				if len(vols) == 0 {
					return ui.Dim.Render("No volumes.") + "\n"
				}
				now := time.Now()
				rows := make([][]string, len(vols))
				for i, v := range vols {
					machine := ui.Dim.Render("Detached")
					if v.MachineName != "" {
						machine = v.MachineName
					}
					rows[i] = []string{
						ui.Bold.Render(v.Name) + "\n" + ui.Dim.Render(volumeKind(v.Type)),
						fmt.Sprintf("%g GB", v.SizeGB) + "\n" + ui.Dim.Render(v.DiskOfferingName),
						ui.State(v.State), machine, created(v.Created, now), ui.Dim.Render(v.ID),
					}
				}
				return ui.RowTable([]string{"NAME", "SIZE", "STATE", "VM", "CREATED", "ID"}, rows)
			})
		},
	}
	cmd.Flags().StringVar(&status, "status", "", "only volumes in this state (ready, allocated, …)")
	return cmd
}

func volumeGetCmd(r *run) *cobra.Command {
	return &cobra.Command{
		Use:               "get <volume>",
		Aliases:           []string{"show", "describe"},
		Short:             "Show one volume (by name or id)",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: volumeArg(r),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := r.client()
			if err != nil {
				return err
			}
			id, err := c.ResolveVolumeID(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			v, err := c.GetVolume(cmd.Context(), id)
			if err != nil {
				return err
			}
			return r.show(v, []string{v.ID}, func() string {
				machine := ui.Dim.Render("Detached")
				if v.MachineName != "" {
					machine = v.MachineName
				}
				return ui.Pairs([][2]string{
					{"Name", ui.Bold.Render(v.Name)},
					{"State", ui.State(v.State)},
					{"ID", ui.Dim.Render(v.ID)},
					{"Kind", volumeKind(v.Type)},
					{"Size", fmt.Sprintf("%g GB", v.SizeGB) + ui.Dim.Render("  "+v.DiskOfferingName)},
					{"VM", machine},
					{"Zone", zoneName(v.ZoneName)},
					{"Created", oneLine(created(v.Created, time.Now()))},
				})
			})
		},
	}
}

func volumeCreateCmd(r *run) *cobra.Command {
	var name, zone, offering, machine string
	var size int
	cmd := &cobra.Command{
		Use:     "create --name <name> --zone <zone> --offering <disk> [--vm <vm>]",
		Aliases: []string{"new"},
		Short:   "Make a data volume (it is billed while it exists)",
		Long: "Make a data volume. It is billed while it exists, so gowec asks first; in scripts,\n" +
			"pass --yes.",
		Example: "  gowec volume create --name data-1 --zone princeton --offering s-nvme-1-50gb\n" +
			"  gowec volume create --name scratch --zone princeton --offering Custom --size 200 --vm web-1",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			c, err := r.client()
			if err != nil {
				return err
			}
			zoneID, err := c.ResolveZoneID(ctx, zone)
			if err != nil {
				return err
			}
			disk, err := c.FindDiskOffering(ctx, offering, zoneID)
			if err != nil {
				return err
			}
			switch {
			case disk.CustomSize && size <= 0:
				return usagef("%s is a custom size: pass --size in GB", disk.Name)
			case !disk.CustomSize && size > 0:
				return usagef("--size is only for a custom-size offering; %s is %g GB", disk.Name, disk.SizeGB)
			}
			gbs := disk.SizeGB
			if disk.CustomSize {
				gbs = float64(size)
			}
			var m *wec.Machine
			if machine != "" {
				if m, err = c.GetMachine(ctx, machine); err != nil {
					return err
				}
			}

			if r.output == "table" && !r.quiet {
				fmt.Fprint(r.app.Err, volumeSummary(name, zone, gbs, m))
			}
			if err := r.confirm(fmt.Sprintf("Create %s? It is billed while it exists.", name),
				"creating a volume can spend"); err != nil {
				return err
			}
			body := wec.CreateVolume{Name: name, ZoneID: zoneID, DiskOfferingID: disk.ID}
			if disk.CustomSize {
				body.SizeGB = size
			}
			accepted, err := c.CreateVolume(ctx, body, r.idempotencyKey())
			if err != nil {
				return err
			}
			r.app.ForgetNames()
			if m == nil {
				return r.waitJob(ctx, c, accepted, "Creating "+name, name+" is ready")
			}
			attach := func(id string) string { // by id: a name can be taken twice
				if id == "" {
					id = shellArg(name)
				}
				return r.app.Refs("gowec volume attach " + id + " --vm " + m.ID)
			}
			if r.detach {
				fmt.Fprintln(r.app.Err, ui.Warn("With --detach it isn't attached to "+m.Name+". Once it is ready: "+attach(accepted.ResourceID)))
				return r.waitJob(ctx, c, accepted, "Creating "+name, name+" is ready")
			}
			volume, err := r.followJob(ctx, c, accepted, "Creating "+name)
			if err != nil {
				return err
			}
			if err := r.attachNew(ctx, c, volume.ResourceID, name, m); err != nil {
				fmt.Fprintln(r.app.Err, ui.Warn(name+" was made, but it isn't attached to "+m.Name+". Attach it with: "+attach(volume.ResourceID)))
				return err
			}
			return r.show(volume, []string{volume.ResourceID}, func() string {
				return ui.Success(name+" is ready and attached to "+m.Name) + "\n"
			})
		},
	}
	f := cmd.Flags()
	f.StringVar(&name, "name", "", "the volume's name")
	f.StringVar(&zone, "zone", "", "zone name or id (gowec zone list)")
	f.StringVar(&offering, "offering", "", "disk offering, name or id (gowec disk list)")
	f.IntVar(&size, "size", 0, "size in GB, for a custom-size offering")
	f.StringVar(&machine, "vm", "", "attach it to this VM (name or id), in the same zone")
	for _, flag := range []string{"name", "zone", "offering"} {
		_ = cmd.MarkFlagRequired(flag)
	}
	storageMachineFlag(r, cmd)
	return cmd
}

// attachNew attaches a volume that was just made, and waits for it.
func (r *run) attachNew(ctx context.Context, c *wec.Client, volumeID, name string, m *wec.Machine) error {
	accepted, err := c.AttachVolume(ctx, volumeID, m.ID, false)
	if err != nil {
		return err
	}
	_, err = r.followJob(ctx, c, accepted, "Attaching "+name+" to "+m.Name)
	return err
}

func volumeSummary(name, zone string, gbs float64, m *wec.Machine) string {
	pairs := [][2]string{
		{"Volume", ui.Bold.Render(name)},
		{"Size", fmt.Sprintf("%g GB", gbs)},
		{"Zone", zoneName(zone)},
	}
	if m != nil {
		pairs = append(pairs, [2]string{"VM", m.Name})
	}
	return "\n" + ui.Pairs(pairs) + "\n"
}

func volumeAttachCmd(r *run) *cobra.Command {
	var machine string
	var boot bool
	cmd := &cobra.Command{
		Use:   "attach <volume> --vm <vm> [--boot]",
		Short: "Attach a volume to a VM",
		Long: "Attach a volume to a VM as a data disk. With --boot it becomes the VM's boot disk:\n" +
			"the VM must be stopped and have none, as after its own was detached.",
		Example: "  gowec volume attach data-1 --vm web-1\n" +
			"  gowec volume attach web-1-root --vm web-1 --boot",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: volumeArg(r),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := r.client()
			if err != nil {
				return err
			}
			id, err := c.ResolveVolumeID(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			v, err := c.GetVolume(cmd.Context(), id)
			if err != nil {
				return err
			}
			m, err := c.GetMachine(cmd.Context(), machine)
			if err != nil {
				return err
			}
			accepted, err := c.AttachVolume(cmd.Context(), id, m.ID, boot)
			if err != nil {
				return err
			}
			name := v.Name
			doing := "Attaching " + name + " to " + m.Name
			if !boot || r.detach {
				return r.waitJob(cmd.Context(), c, accepted, doing, name+" is attached to "+m.Name)
			}
			job, err := r.followJob(cmd.Context(), c, accepted, doing)
			if err != nil {
				return err
			}
			v, err = c.GetVolume(cmd.Context(), id)
			if err != nil {
				fmt.Fprintln(r.app.Err, ui.Warn(name+" is attached to "+m.Name+", but gowec couldn't check that it is the boot disk. "+
					"Its kind should be root disk in: "+r.app.Refs("gowec volume get "+id)))
				return err
			}
			if !v.IsBoot() {
				return fmt.Errorf("%s was attached to %s as a data disk: this WEC environment can't attach a boot disk yet, "+
					"so detach it and use the dashboard", name, m.Name)
			}
			return r.show(job, []string{job.ResourceID}, func() string {
				return ui.Success(name+" is the boot disk of "+m.Name) + "\n"
			})
		},
	}
	cmd.Flags().BoolVar(&boot, "boot", false, "as the boot disk of a stopped VM that has none")
	cmd.Flags().StringVar(&machine, "vm", "", "the VM, by name or id")
	_ = cmd.MarkFlagRequired("vm")
	storageMachineFlag(r, cmd)
	return cmd
}

func volumeDetachCmd(r *run) *cobra.Command {
	return &cobra.Command{
		Use:               "detach <volume>",
		Short:             "Detach a volume from its VM (it asks before taking a boot disk)",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: volumeArg(r),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := r.client()
			if err != nil {
				return err
			}
			id, err := c.ResolveVolumeID(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			v, err := c.GetVolume(cmd.Context(), id)
			if err != nil {
				return err
			}
			done := v.Name + " is detached"
			if v.IsBoot() {
				if err := r.confirm(fmt.Sprintf("Detach %s? It is the boot disk of %s, which won't start without it.",
					v.Name, v.MachineName), v.MachineName+" won't start without its boot disk"); err != nil {
					return err
				}
				done += r.app.Refs("; put it back with gowec volume attach " + v.ID + " --vm " + v.MachineID + " --boot")
			}
			accepted, err := c.DetachVolume(cmd.Context(), id)
			if err != nil {
				return err
			}
			return r.waitJob(cmd.Context(), c, accepted, "Detaching "+v.Name, done)
		},
	}
}

func volumeResizeCmd(r *run) *cobra.Command {
	var size int
	var offering string
	cmd := &cobra.Command{
		Use:               "resize <volume> --size <gb> | --offering <disk>",
		Short:             "Grow a volume (it may cost more)",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: volumeArg(r),
		RunE: func(cmd *cobra.Command, args []string) error {
			if size <= 0 && offering == "" {
				return usagef("pass --size or --offering")
			}
			c, err := r.client()
			if err != nil {
				return err
			}
			id, err := c.ResolveVolumeID(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			v, err := c.GetVolume(cmd.Context(), id)
			if err != nil {
				return err
			}
			// The offering it ends up on: the new one, or with --size alone its own.
			target := offering
			if target == "" {
				target = cmp.Or(v.DiskOfferingID, v.DiskOfferingName)
			}
			var offeringID, to string
			// Its own offering may not be listed (a boot disk's): then the API decides.
			disk, err := c.FindDiskOffering(cmd.Context(), target, v.ZoneID)
			switch {
			case offering != "" && err != nil:
				return err
			case err == nil && size > 0 && !disk.CustomSize:
				if offering != "" {
					return usagef("--size is only for a custom-size offering; %s is %g GB", disk.Name, disk.SizeGB)
				}
				return usagef("%s is always %g GB, so --size can't grow it; pass --offering with a bigger one (gowec disk list)",
					disk.Name, disk.SizeGB)
			case offering != "":
				offeringID, to = disk.ID, disk.Name
			}
			if size > 0 {
				to = fmt.Sprintf("%d GB", size)
			}
			if err := r.confirm(fmt.Sprintf("Grow %s (%g GB) to %s? It may cost more.", v.Name, v.SizeGB, to),
				"resizing can spend"); err != nil {
				return err
			}
			accepted, err := c.ResizeVolume(cmd.Context(), id, size, offeringID, r.idempotencyKey())
			if err != nil {
				return err
			}
			return r.waitJob(cmd.Context(), c, accepted, "Resizing "+v.Name, v.Name+" is now "+to)
		},
	}
	cmd.Flags().IntVar(&size, "size", 0, "the new size in GB (a custom-size offering)")
	cmd.Flags().StringVar(&offering, "offering", "", "a bigger disk offering, name or id (gowec disk list)")
	return cmd
}

func volumeDeleteCmd(r *run) *cobra.Command {
	return &cobra.Command{
		Use:               "delete <volume>",
		Aliases:           []string{"rm"},
		Short:             "Delete a detached volume (its data can't be recovered)",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: volumeArg(r),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := r.client()
			if err != nil {
				return err
			}
			id, err := c.ResolveVolumeID(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			v, err := c.GetVolume(cmd.Context(), id) // an id that doesn't exist stops here
			if err != nil {
				return err
			}
			if v.MachineID != "" {
				return fmt.Errorf("%s is attached to %s: detach it first with %s",
					v.Name, v.MachineName, r.app.Refs("gowec volume detach "+v.ID))
			}
			if err := r.confirm(fmt.Sprintf("Delete %s (%g GB)? Its data can't be recovered.", v.Name, v.SizeGB),
				"deleting can't be undone"); err != nil {
				return err
			}
			accepted, err := c.DeleteVolume(cmd.Context(), id)
			if err != nil {
				return err
			}
			r.app.ForgetNames()
			return r.storageJob(cmd.Context(), c, accepted, "Deleting "+v.Name, v.Name+" is deleted")
		},
	}
}
