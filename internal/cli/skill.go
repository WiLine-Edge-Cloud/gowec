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

// skillMarker ends every skill gowec writes. Only a file holding the whole line counts as gowec's, so a person's
// own skill that merely mentions the install command is never replaced.
const skillMarker = "<!-- Written by gowec skill install; it is replaced on the next install. -->"

func (r *run) skillDoc() string {
	return strings.Replace(skillText, "{{VERSION}}", r.app.Version, 1) + "\n" + skillMarker + "\n"
}

func skillCmd(r *run) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "skill",
		Short: "Print the instructions an AI agent needs to use gowec",
		Long: "Prints gowec's agent skill: a SKILL.md with what gowec does, how to read,\n" +
			"price, spend and delete safely, and its exit codes. Load it into any agent\n" +
			"harness, or install it in the skills folders harnesses read.",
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
		Short: "Install the skill where agent harnesses find it",
		Long: "Writes the skill to ~/.agents/skills/gowec/SKILL.md, the folder Codex, Gemini\n" +
			"CLI, GitHub Copilot, Cursor and OpenCode read, and links ~/.claude/skills/gowec\n" +
			"to it for Claude Code. --dir writes <dir>/gowec/SKILL.md instead, and links\n" +
			"nothing. Run it again after updating gowec. It replaces a skill it wrote\n" +
			"before, and leaves any other skill named gowec alone unless --force is given.",
		Example: "  gowec skill install\n" +
			"  gowec skill install --dir ~/.codex/skills",
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if dir != "" {
				return r.writeSkill(filepath.Join(dir, "gowec"), force)
			}
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			shared := filepath.Join(home, ".agents", "skills", "gowec")
			if err := r.writeSkill(shared, force); err != nil {
				return err
			}
			return r.linkSkill(filepath.Join(home, ".claude", "skills", "gowec"), shared, force)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "write <dir>/gowec/SKILL.md only (default ~/.agents/skills, linked from ~/.claude/skills)")
	cmd.Flags().BoolVar(&force, "force", false, "replace a skill named gowec that gowec didn't write")
	return cmd
}

func ownSkill(dir string) (exists, ours bool, err error) {
	b, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if errors.Is(err, os.ErrNotExist) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	return true, strings.Contains(string(b), skillMarker), nil
}

func (r *run) writeSkill(dir string, force bool) error {
	path := filepath.Join(dir, "SKILL.md")
	exists, ours, err := ownSkill(dir)
	if err != nil {
		return err
	}
	if exists && !ours && !force {
		return fmt.Errorf("%s exists and gowec didn't write it; pass --force to replace it", path)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(r.skillDoc()), 0o644); err != nil {
		return err
	}
	r.println("Wrote " + path)
	return nil
}

// linkSkill points link at target. It never deletes a folder holding anything but a SKILL.md: something else
// already at link is replaced only when it is a link, or a folder holding nothing but SKILL.md, and that skill is
// gowec's or force is given. Where links can't be made (Windows without Developer Mode) it copies the skill instead.
func (r *run) linkSkill(link, target string, force bool) error {
	if dest, err := os.Readlink(link); err == nil && dest == target {
		r.println("Linked " + link)
		return nil
	}
	fi, err := os.Lstat(link)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return err
	case fi.Mode()&os.ModeSymlink != 0 || fi.IsDir():
		if fi.IsDir() {
			entries, err := os.ReadDir(link)
			if err != nil {
				return err
			}
			if len(entries) != 1 || entries[0].Name() != "SKILL.md" {
				r.println("Left " + link + " alone: it holds other files; move it away and run gowec skill install again")
				return nil
			}
		}
		_, ours, err := ownSkill(link)
		if err != nil {
			return err
		}
		if !ours && !force {
			r.println("Left " + link + " alone: gowec didn't write it (pass --force to replace it)")
			return nil
		}
		if fi.IsDir() {
			if err := os.Remove(filepath.Join(link, "SKILL.md")); err != nil {
				return err
			}
		}
		if err := os.Remove(link); err != nil {
			return err
		}
	default:
		r.println("Left " + link + " alone: it isn't a folder or a link")
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		return err
	}
	if err := os.Symlink(target, link); err != nil {
		return r.writeSkill(link, false)
	}
	r.println("Linked " + link)
	return nil
}
