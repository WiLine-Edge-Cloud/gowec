package cli

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

//go:embed skill.md
var skillText string

const skillMarker = "gowec skill install"

func (r *run) skillDoc() string {
	return strings.Replace(skillText, "{{VERSION}}", r.app.Version, 1) +
		"\n<!-- Written by " + skillMarker + "; it is replaced on the next install. -->\n"
}

func skillCmd(r *run) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "skill",
		Short: "Print the instructions an AI agent needs to use gowec",
		Long: "Prints gowec's agent skill: a SKILL.md with what gowec does, how to read,\n" +
			"price, spend and delete safely, and its exit codes. Load it into any agent\n" +
			"harness, or install it where Claude Code finds skills.",
		Example: "  gowec skill > SKILL.md\n" +
			"  gowec skill install\n" +
			"  gowec skill install --dir ~/.codex/skills",
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			_, err := fmt.Fprint(r.app.Out, r.skillDoc())
			return err
		},
	}
	cmd.AddCommand(skillInstallCmd(r))
	return cmd
}

func skillInstallCmd(r *run) *cobra.Command {
	var dir string
	var force bool
	cmd := &cobra.Command{
		Use:   "install",
		Short: "Write the skill to <dir>/gowec/SKILL.md",
		Long: "Writes the skill to <dir>/gowec/SKILL.md, by default ~/.claude/skills,\n" +
			"where Claude Code finds it. Run it again after updating gowec. It replaces a\n" +
			"skill it wrote before, and leaves any other file alone unless --force is given.",
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if dir == "" {
				home, err := os.UserHomeDir()
				if err != nil {
					return err
				}
				dir = filepath.Join(home, ".claude", "skills")
			}
			path := filepath.Join(dir, "gowec", "SKILL.md")
			old, err := os.ReadFile(path)
			switch {
			case err == nil && !force && !strings.Contains(string(old), skillMarker):
				return fmt.Errorf("%s exists and gowec didn't write it; pass --force to replace it", path)
			case err != nil && !errors.Is(err, os.ErrNotExist):
				return err
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(path, []byte(r.skillDoc()), 0o644); err != nil {
				return err
			}
			r.println("Wrote " + path)
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "the skills folder (default ~/.claude/skills)")
	cmd.Flags().BoolVar(&force, "force", false, "replace a SKILL.md that gowec didn't write")
	return cmd
}
