package cli

import (
	"context"
	"errors"

	"github.com/spf13/cobra"

	"github.com/WiLine-Edge-Cloud/gowec/pkg/wec"
)

// Execute runs one command line. Errors cobra raises before a command's body
// runs (unknown commands or flags, wrong arguments, missing required flags)
// come back as usage errors.
func Execute(ctx context.Context, app *App, args []string) error {
	root, r := newRoot(app)
	ran := false
	var wrap func(*cobra.Command)
	wrap = func(cmd *cobra.Command) {
		if body := cmd.RunE; body != nil {
			cmd.RunE = func(c *cobra.Command, a []string) error {
				ran = true
				err := body(c, a)
				var dry *wec.DryRunError
				if errors.As(err, &dry) { // --dry-run: the write it kept back is the answer
					return r.showDryRun(dry)
				}
				return err
			}
		}
		for _, child := range cmd.Commands() {
			wrap(child)
		}
	}
	wrap(root)
	root.SetArgs(args)
	err := root.ExecuteContext(ctx)
	if err != nil && !ran {
		return &UsageError{err.Error()}
	}
	return err
}

// NewRoot builds the whole command tree for one command line.
func NewRoot(app *App) *cobra.Command {
	root, _ := newRoot(app)
	return root
}

func newRoot(app *App) (*cobra.Command, *run) {
	r := &run{app: app}
	root := &cobra.Command{
		Use:   "gowec",
		Short: "The WEC cloud from your terminal",
		Long: "Manage your WEC cloud with an API key. Run gowec alone for the\n" +
			"interactive console, or give it a command.",
		Example: "  gowec auth login\n" +
			"  gowec vm list\n" +
			"  gowec vm start web-1\n" +
			"  gowec vm list -o json",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		// Before any body: a command that acts and only then prints must not
		// act when it can't print.
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			// A dry run holds back API calls only; setup commands change this computer.
			for c := cmd; r.dryRun && c.HasParent(); c = c.Parent() {
				if c.GroupID == "setup" {
					return usagef("--dry-run is for commands that change your cloud, not for gowec %s", c.Name())
				}
			}
			switch r.output {
			case "table", "json", "yaml":
				return nil
			}
			return usagef("unknown output %q: use table, json or yaml", r.output)
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	root.SetOut(app.Out)
	root.SetErr(app.Err)
	installHelp(app, root)
	root.CompletionOptions.HiddenDefaultCmd = app.InShell

	flags := root.PersistentFlags()
	flags.StringVar(&r.context, "context", "", "the context to use (see gowec context list)")
	flags.StringVarP(&r.output, "output", "o", "table", "output format: table, json or yaml")
	flags.BoolVarP(&r.detach, "detach", "d", false, "don't wait for background work; print its id")
	flags.BoolVarP(&r.yes, "yes", "y", false, "answer yes to confirmations")
	flags.BoolVarP(&r.quiet, "quiet", "q", false, "print ids only")
	flags.BoolVar(&r.dryRun, "dry-run", false, "look the names up and print the change, without making it")
	_ = root.RegisterFlagCompletionFunc("output", fixed("table", "json", "yaml"))
	_ = root.RegisterFlagCompletionFunc("context", func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return app.Cfg.Names(), cobra.ShellCompDirectiveNoFileComp
	})

	root.AddGroup(
		&cobra.Group{ID: "resources", Title: "Resources:"},
		&cobra.Group{ID: "follow", Title: "Following work:"},
		&cobra.Group{ID: "setup", Title: "Setup:"},
	)
	for _, cmd := range []*cobra.Command{
		machineCmd(r), volumeCmd(r), bucketCmd(r), snapshotCmd(r), backupCmd(r),
		networkCmd(r), vpcCmd(r), vpnCmd(r), addressCmd(r), firewallCmd(r), sshKeyCmd(r),
		ticketCmd(r),
		zoneCmd(r), sizeCmd(r), templateCmd(r), diskCmd(r), priceCmd(r),
	} {
		cmd.GroupID = "resources"
		root.AddCommand(cmd)
	}
	for _, cmd := range []*cobra.Command{jobCmd(r)} {
		cmd.GroupID = "follow"
		root.AddCommand(cmd)
	}
	for _, cmd := range []*cobra.Command{authCmd(r), contextCmd(r), skillCmd(r), versionCmd(r)} {
		cmd.GroupID = "setup"
		root.AddCommand(cmd)
	}
	root.SetCompletionCommandGroupID("setup")

	app.commands = map[string]bool{"help": true}
	for _, cmd := range root.Commands() {
		app.commands[cmd.Name()] = true
		for _, alias := range cmd.Aliases {
			app.commands[alias] = true
		}
	}
	return root, r
}

func fixed(values ...string) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return values, cobra.ShellCompDirectiveNoFileComp
	}
}

// groupAnnotation marks a command built by group, for its usage line.
const groupAnnotation = "gowec/group"

// group builds a resource command whose actions are its subcommands. It has a
// body because cobra checks Args only on a command that can run: without one
// an unknown action prints the help and exits 0.
func group(use, short string, aliases []string, children ...*cobra.Command) *cobra.Command {
	cmd := &cobra.Command{
		Use: use, Short: short, Aliases: aliases, Args: cobra.NoArgs,
		Annotations: map[string]string{groupAnnotation: "true"},
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(children...)
	return cmd
}

func versionCmd(r *run) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print gowec's version",
		Args:  cobra.NoArgs,
		Run: func(*cobra.Command, []string) {
			r.println("gowec " + r.app.Version)
		},
	}
}
