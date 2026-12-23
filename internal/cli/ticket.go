package cli

import (
	"context"
	"errors"
	"fmt"
	"html"
	"mime"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/WiLine-Edge-Cloud/gowec/internal/ui"
	"github.com/WiLine-Edge-Cloud/gowec/pkg/wec"
)

func ticketCmd(r *run) *cobra.Command {
	var since, until string
	list := listCmd(r, "List the account's tickets (the last 30 days unless --since)",
		func(cmd *cobra.Command, c *wec.Client) ([]wec.Ticket, error) {
			if err := ticketDay("--since", since); err != nil {
				return nil, err
			}
			if err := ticketDay("--until", until); err != nil {
				return nil, err
			}
			if until != "" && since == "" {
				since = allTickets // alone, --until means everything up to that day
			}
			return c.ListTicketsBetween(cmd.Context(), since, until)
		},
		[]string{"NUMBER", "TITLE", "STATE", "REPLIES", "UPDATED", "ID"},
		func(t wec.Ticket) []string {
			replies := ""
			if t.ReplyCount != nil {
				replies = strconv.Itoa(*t.ReplyCount)
			}
			return []string{t.Number, clip(t.Title, 48), ui.State(t.StateName()), dash(replies), day(t.UpdatedAt),
				ui.Dim.Render(strconv.Itoa(t.ID))}
		},
		func(t wec.Ticket) string { return strconv.Itoa(t.ID) })
	list.Flags().StringVar(&since, "since", "", "tickets created on or after this day (YYYY-MM-DD)")
	list.Flags().StringVar(&until, "until", "", "tickets created on or before this day (YYYY-MM-DD)")
	return group("ticket", "Support tickets", []string{"tickets"},
		list, ticketGetCmd(r), ticketCreateCmd(r), ticketCommentCmd(r))
}

// allTickets is a day before any ticket, to list them all.
const allTickets = "2000-01-01"

// ticketDay checks a --since or --until day.
func ticketDay(flag, day string) error {
	if day == "" {
		return nil
	}
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		return usagef("%s %s isn't a day: use YYYY-MM-DD", flag, day)
	}
	return nil
}

// ticketID reads a ticket argument: its number (as the list and emails show
// it), or else its id, with or without "#". Both are looked up among all the
// account's tickets: an unknown number must not be taken for the id of another.
func ticketID(cmd *cobra.Command, c *wec.Client, arg string) (int, error) {
	arg = strings.TrimPrefix(arg, "#")
	tickets, err := c.ListTickets(cmd.Context(), allTickets)
	if err != nil {
		return 0, err
	}
	for _, t := range tickets {
		if t.Number == arg {
			return t.ID, nil
		}
	}
	id, err := strconv.Atoi(arg)
	if err != nil {
		return 0, usagef("%s isn't a ticket number or id", arg)
	}
	for _, t := range tickets {
		if t.ID == id {
			return t.ID, nil
		}
	}
	return 0, fmt.Errorf("no ticket has the number or id %s: see gowec ticket list --since <day>", arg)
}

func ticketArg(r *run) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return r.completeNames("ticket", func(ctx context.Context, c *wec.Client) ([]string, error) {
		tickets, err := c.ListTickets(ctx, "")
		numbers := make([]string, len(tickets))
		for i, t := range tickets {
			numbers[i] = t.Number
		}
		return numbers, err
	})
}

func ticketGetCmd(r *run) *cobra.Command {
	return &cobra.Command{
		Use:               "get <ticket>",
		Aliases:           []string{"show"},
		Short:             "Show a ticket with its messages (by number or id)",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: ticketArg(r),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := r.client()
			if err != nil {
				return err
			}
			id, err := ticketID(cmd, c, args[0])
			if err != nil {
				return err
			}
			t, err := c.GetTicket(cmd.Context(), id)
			if err != nil {
				return err
			}
			return r.show(t, []string{strconv.Itoa(t.ID)}, func() string { return ticketDetail(t) })
		},
	}
}

func ticketDetail(t *wec.Ticket) string {
	var b strings.Builder
	b.WriteString(ui.Pairs([][2]string{
		{"Title", ui.Bold.Render(t.Title)},
		{"Number", t.Number + ui.Dim.Render("  id "+strconv.Itoa(t.ID))},
		{"State", ui.State(t.StateName()) + ui.Dim.Render("  "+t.Priority)},
		{"Opened by", dash(t.OpenedBy)},
		{"Created", ticketTime(t.CreatedAt)},
		{"Updated", ticketTime(t.UpdatedAt)},
	}))
	for _, a := range t.Articles {
		who := a.From
		if who == "" {
			who = a.CreatedBy
		}
		b.WriteString("\n" + ui.Accent.Render(dash(who)) + ui.Dim.Render("  "+a.Sender+" · "+ticketTime(a.CreatedAt)) + "\n")
		for _, line := range strings.Split(articleText(a), "\n") {
			b.WriteString("  " + line + "\n")
		}
	}
	return b.String()
}

// ticketTime is a timestamp to the minute.
func ticketTime(ts string) string {
	if at, ok := parseTime(ts); ok {
		return at.Local().Format("Jan 2, 2006 15:04")
	}
	return dash(ts)
}

var (
	htmlBreak = regexp.MustCompile(`(?i)<br\s*/?>|</(p|div|li|tr|h[1-6])>`)
	htmlTag   = regexp.MustCompile(`<[^>]*>`)
	blankRuns = regexp.MustCompile(`\n{3,}`)
)

// articleText is a message's body as plain text; the ticketing system sends
// agents' replies as HTML.
func articleText(a wec.TicketArticle) string {
	body := a.Body
	if strings.Contains(a.ContentType, "html") {
		body = htmlBreak.ReplaceAllString(body, "\n")
		body = html.UnescapeString(htmlTag.ReplaceAllString(body, ""))
	}
	body = strings.ReplaceAll(body, "\r\n", "\n")
	return strings.TrimSpace(blankRuns.ReplaceAllString(body, "\n\n"))
}

func ticketCreateCmd(r *run) *cobra.Command {
	var title, message, regarding string
	var attach []string
	cmd := &cobra.Command{
		Use:     "create --title <title> --message <text>",
		Aliases: []string{"open", "new"},
		Short:   "Open a ticket with the support team",
		Example: "  gowec ticket create --title \"Need more backups\" --message \"…\"\n" +
			"  gowec ticket create --title \"Disk is slow\" --message \"…\" --regarding vm:web-1 --attach iostat.txt",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			files, err := attachments(attach)
			if err != nil {
				return err
			}
			c, err := r.client()
			if err != nil {
				return err
			}
			body := wec.NewTicket{Title: title, Article: wec.TicketMessage{Subject: title, Body: message},
				Attachments: files}
			about := ""
			if regarding != "" {
				if body.Regarding, err = ticketRegarding(cmd.Context(), c, regarding); err != nil {
					return err
				}
				kind, _, _ := strings.Cut(regarding, ":")
				about = kind + " " + body.Regarding.ResourceName
			}
			t, err := c.CreateTicket(cmd.Context(), body, r.idempotencyKey())
			if err != nil {
				return err
			}
			return r.show(t, []string{strconv.Itoa(t.ID)}, func() string {
				// By number: another ticket's number can equal this one's id.
				return ui.Success(fmt.Sprintf("Opened ticket %s · id %d", t.Number, t.ID)) + "\n" +
					sentWith(about, files) +
					ui.Dim.Render(r.app.Refs("  follow it with: gowec ticket get "+t.Number)) + "\n"
			})
		},
	}
	cmd.Flags().StringVar(&title, "title", "", "what the ticket is about, in a line")
	cmd.Flags().StringVar(&message, "message", "", "the message to the support team")
	cmd.Flags().StringVar(&regarding, "regarding", "",
		"the resource it is about: vm:<vm>, volume:<volume>, vpc:<vpc>, network:<network> or address:<ip> (name or id)")
	attachFlag(cmd, &attach, "the ticket")
	_ = cmd.MarkFlagRequired("title")
	_ = cmd.MarkFlagRequired("message")
	return cmd
}

func ticketCommentCmd(r *run) *cobra.Command {
	var message string
	var attach []string
	cmd := &cobra.Command{
		Use:               "comment <ticket> --message <text>",
		Aliases:           []string{"reply"},
		Short:             "Add a message to a ticket (by number or id)",
		Example:           "  gowec ticket comment 781450 --message \"The error is in the screenshot\" --attach error.png",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: ticketArg(r),
		RunE: func(cmd *cobra.Command, args []string) error {
			files, err := attachments(attach)
			if err != nil {
				return err
			}
			c, err := r.client()
			if err != nil {
				return err
			}
			id, err := ticketID(cmd, c, args[0])
			if err != nil {
				return err
			}
			msg := wec.TicketMessage{Body: message, Attachments: files}
			out, err := c.CommentTicket(cmd.Context(), id, msg, r.idempotencyKey())
			if err != nil {
				return err
			}
			return r.show(out, []string{strconv.Itoa(id)}, func() string {
				return ui.Success(fmt.Sprintf("Added a message to ticket %d", id)) + "\n" + sentWith("", files)
			})
		},
	}
	cmd.Flags().StringVar(&message, "message", "", "the message to add")
	attachFlag(cmd, &attach, "the message")
	_ = cmd.MarkFlagRequired("message")
	return cmd
}

// maxAttachment is the largest file the API takes with a ticket or a message.
const maxAttachment = 10 << 20

func attachFlag(cmd *cobra.Command, paths *[]string, with string) {
	cmd.Flags().StringArrayVar(paths, "attach", nil,
		fmt.Sprintf("a file to send with %s, up to %d MB; repeat for more", with, maxAttachment>>20))
}

// attachments reads the --attach files. An empty file or one over the limit
// is refused here, before anything is sent.
func attachments(paths []string) ([]wec.AttachmentUpload, error) {
	var files []wec.AttachmentUpload
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			return nil, usagef("can't attach %s: %v", path, errors.Unwrap(err))
		}
		if info.Size() == 0 {
			return nil, usagef("can't attach %s: it is empty", path)
		}
		if info.Size() > maxAttachment {
			return nil, usagef("can't attach %s: it is over the %d MB limit", path, maxAttachment>>20)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, usagef("can't attach %s: %v", path, errors.Unwrap(err))
		}
		// The API takes the bare type: text/plain, not text/plain; charset=utf-8.
		mimeType, _, _ := strings.Cut(mime.TypeByExtension(filepath.Ext(path)), ";")
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		files = append(files, wec.AttachmentUpload{Filename: filepath.Base(path), MimeType: mimeType, Data: data})
	}
	return files, nil
}

// fileSize is a size for people, in bytes, KB, MB or GB (of 1024).
func fileSize(n int) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	case n < 1<<30:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
}

// sentWith lists what went with a message: the resource it is about and the
// files.
func sentWith(about string, files []wec.AttachmentUpload) string {
	var b strings.Builder
	if about != "" {
		b.WriteString(ui.Dim.Render("  regarding "+about) + "\n")
	}
	for _, f := range files {
		b.WriteString(ui.Dim.Render(fmt.Sprintf("  attached %s (%s)", f.Filename, fileSize(len(f.Data)))) + "\n")
	}
	return b.String()
}

// regardingTypes are the kinds --regarding takes, with the resource type the
// dashboard files a ticket under for each.
var regardingTypes = map[string]string{
	"vm": "compute", "volume": "storage", "vpc": "network", "network": "network", "address": "network",
}

// ticketRegarding resolves --regarding <kind>:<name or id> to the resource a
// ticket is about.
func ticketRegarding(ctx context.Context, c *wec.Client, value string) (*wec.TicketRegarding, error) {
	kind, ref, _ := strings.Cut(value, ":")
	ref = strings.TrimSpace(ref)
	if regardingTypes[kind] == "" || ref == "" {
		return nil, usagef("--regarding %q: use <kind>:<name or id>, where kind is vm, volume, vpc, network or address", value)
	}
	reg := &wec.TicketRegarding{ResourceType: regardingTypes[kind]}
	switch kind {
	case "vm":
		m, err := c.GetMachine(ctx, ref)
		if err != nil {
			return nil, err
		}
		reg.MachineID, reg.ResourceName = m.ID, m.Name
	case "volume":
		id, err := c.ResolveVolumeID(ctx, ref)
		if err != nil {
			return nil, err
		}
		v, err := c.GetVolume(ctx, id)
		if err != nil {
			return nil, err
		}
		reg.VolumeID, reg.ResourceName = v.ID, v.Name
	case "vpc":
		v, err := c.FindVPC(ctx, ref)
		if err != nil {
			return nil, err
		}
		reg.VPCID, reg.ResourceName = v.ID, v.Name
	case "network":
		n, err := c.FindNetwork(ctx, ref)
		if err != nil {
			return nil, err
		}
		reg.NetworkID, reg.ResourceName = n.ID, n.Name
	case "address":
		a, err := c.FindAddress(ctx, ref)
		if err != nil {
			return nil, err
		}
		reg.PublicIPID, reg.ResourceName = a.ID, a.IPAddress
	}
	return reg, nil
}
