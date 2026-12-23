package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/spf13/cobra"

	"github.com/WiLine-Edge-Cloud/gowec/internal/ui"
	"github.com/WiLine-Edge-Cloud/gowec/pkg/wec"
)

func bucketCmd(r *run) *cobra.Command {
	list := listCmd(r, "List buckets",
		func(cmd *cobra.Command, c *wec.Client) ([]wec.Bucket, error) {
			return c.ListBuckets(cmd.Context(), wec.ListOptions{})
		},
		[]string{"NAME", "SIZE", "QUOTA", "STATE", "CREATED", "ID"},
		func(b wec.Bucket) []string {
			return []string{b.Name, bucketSize(&b), bucketQuota(&b), ui.State(b.State), day(b.Created), ui.Dim.Render(b.ID)}
		},
		func(b wec.Bucket) string { return b.ID })
	bucket := group("bucket", "Object storage", []string{"buckets"},
		list, bucketGetCmd(r), bucketCreateCmd(r), bucketDeleteCmd(r), bucketCpCmd(r), bucketLinkCmd(r))
	for _, cmd := range bucket.Commands() {
		runE := cmd.RunE
		cmd.RunE = func(cmd *cobra.Command, args []string) error { return noBucketRoutes(runE(cmd, args)) }
	}
	return bucket
}

// noBucketRoutes says so when the environment's API is older than its bucket
// routes: a path it doesn't have is a bare "Not Found", a bucket it doesn't
// have is not.
func noBucketRoutes(err error) error {
	var apiErr *wec.APIError
	if errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound && apiErr.Message == "Not Found" {
		return errors.New("this WEC environment has no object storage API yet")
	}
	return err
}

// bucketArg completes a bucket name as the first argument.
func bucketArg(r *run) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return r.completeNames("bucket", func(ctx context.Context, c *wec.Client) ([]string, error) {
		buckets, err := c.ListBuckets(ctx, wec.ListOptions{})
		names := make([]string, len(buckets))
		for i, b := range buckets {
			names[i] = b.Name
		}
		return names, err
	})
}

func bucketSize(b *wec.Bucket) string {
	if b.SizeBytes == nil {
		return dash("")
	}
	return fileSize(int(*b.SizeBytes))
}

func bucketQuota(b *wec.Bucket) string {
	if b.QuotaGB == nil {
		return dash("")
	}
	return fmt.Sprintf("%d GB", *b.QuotaGB)
}

func onOff(v *bool) string {
	switch {
	case v == nil:
		return dash("")
	case *v:
		return "on"
	}
	return "off"
}

func bucketGetCmd(r *run) *cobra.Command {
	return &cobra.Command{
		Use:               "get <bucket>",
		Aliases:           []string{"show", "describe"},
		Short:             "Show one bucket (by name or id)",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: bucketArg(r),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := r.client()
			if err != nil {
				return err
			}
			id, err := c.ResolveBucketID(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			b, err := c.GetBucket(cmd.Context(), id)
			if err != nil {
				return err
			}
			return r.show(b, []string{b.ID}, func() string {
				return ui.Pairs([][2]string{
					{"Name", ui.Bold.Render(b.Name)},
					{"State", ui.State(b.State)},
					{"ID", ui.Dim.Render(b.ID)},
					{"Size", bucketSize(b) + ui.Dim.Render("  refreshed hourly")},
					{"Quota", bucketQuota(b)},
					{"Encryption", onOff(b.Encryption)},
					{"Versioning", onOff(b.Versioning)},
					{"Created", oneLine(created(b.Created, time.Now()))},
				})
			})
		},
	}
}

func bucketCreateCmd(r *run) *cobra.Command {
	var quota int
	cmd := &cobra.Command{
		Use:     "create <name> [--quota <gb>]",
		Aliases: []string{"new"},
		Short:   "Make a bucket (what it stores is billed)",
		Long: "Make a bucket. What it stores is billed by the GB, so gowec names the rate and asks\n" +
			"first; in scripts, pass --yes. Bucket names are shared by everyone on the object store:\n" +
			"3 to 63 lowercase letters, digits, dots and hyphens.",
		Example: "  gowec bucket create logs\n" +
			"  gowec bucket create media-archive --quota 500",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			if quota <= 0 {
				return usagef("--quota must be a size in GB, more than 0")
			}
			c, err := r.client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			if err := r.confirm(fmt.Sprintf("Create bucket %s? %s", name, bucketRate(ctx, c, quota)),
				"creating a bucket can spend"); err != nil {
				return err
			}
			accepted, err := c.CreateBucket(ctx, wec.CreateBucket{Name: name, QuotaGB: quota}, r.idempotencyKey())
			if err != nil {
				return err
			}
			r.app.ForgetNames()
			return r.waitJob(ctx, c, accepted, "Creating "+name, name+" is ready")
		},
	}
	cmd.Flags().IntVar(&quota, "quota", 100, "the most it may store, in GB")
	return cmd
}

// bucketRate says how a bucket's storage is billed, with the rate and what a
// full quota costs when the API has a price.
func bucketRate(ctx context.Context, c *wec.Client, quotaGB int) string {
	p, err := c.GetBucketPrice(ctx)
	if err != nil || p == nil || p.PerGBMonth == nil || *p.PerGBMonth <= 0 {
		return "Storage is billed on what you store."
	}
	rate := *p.PerGBMonth
	return fmt.Sprintf("Storage is billed at %s/GB-month on what you store; at its %d GB quota that's up to %s/month.",
		unitPrice(rate), quotaGB, money(rate*float64(quotaGB), ""))
}

// unitPrice is a price per unit with up to four decimals: $0.16, $0.0125.
func unitPrice(v float64) string {
	return "$" + strings.TrimSuffix(strings.TrimSuffix(fmt.Sprintf("%.4f", v), "0"), "0")
}

func bucketDeleteCmd(r *run) *cobra.Command {
	return &cobra.Command{
		Use:               "delete <bucket>",
		Aliases:           []string{"rm"},
		Short:             "Delete an empty bucket",
		Long:              "Delete a bucket. It must be empty: delete its objects first.",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: bucketArg(r),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := r.client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			id, err := c.ResolveBucketID(ctx, args[0])
			if err != nil {
				return err
			}
			b, err := c.GetBucket(ctx, id)
			if err != nil {
				return err
			}
			if err := r.confirm(fmt.Sprintf("Delete bucket %s?", b.Name), "deleting can't be undone"); err != nil {
				return err
			}
			accepted, err := c.DeleteBucket(ctx, id)
			if err != nil {
				return err
			}
			r.app.ForgetNames()
			return r.storageJob(ctx, c, accepted, "Deleting "+b.Name, b.Name+" is deleted")
		},
	}
}

func bucketCpCmd(r *run) *cobra.Command {
	return &cobra.Command{
		Use:     "cp <file> <bucket>:<key> | <bucket>:<key> <file>",
		Aliases: []string{"copy"},
		Short:   "Upload a file to a bucket, or download one from it",
		Long: "Copy one file between this computer and a bucket; the side written <bucket>:<key> is\n" +
			"the bucket. An upload to <bucket>: or <bucket>:<folder>/ keeps the file's name, and a\n" +
			"download into a folder keeps the object's name. One upload takes up to 5 GB. What a\n" +
			"bucket stores is billed.",
		Example: "  gowec bucket cp report.pdf logs:\n" +
			"  gowec bucket cp report.pdf logs:reports/2026/\n" +
			"  gowec bucket cp logs:reports/2026/report.pdf .",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			srcBucket, srcKey, fromBucket := objectRef(args[0])
			dstBucket, dstKey, toBucket := objectRef(args[1])
			switch {
			case fromBucket == toBucket:
				return usagef("copy between a local file and a bucket: one side is <bucket>:<key>, the other a file")
			case toBucket:
				return r.upload(cmd.Context(), args[0], dstBucket, dstKey)
			}
			return r.download(cmd.Context(), srcBucket, srcKey, args[1])
		},
	}
}

// objectRef reads a <bucket>:<key> argument, the way scp reads host:path.
// It is a local path instead when a separator comes before the first colon,
// or when it starts with a Windows drive (C:\ or C:/).
func objectRef(arg string) (bucket, key string, ok bool) {
	bucket, key, found := strings.Cut(arg, ":")
	if !found || bucket == "" || strings.ContainsAny(bucket, `/\`) ||
		len(bucket) == 1 && (strings.HasPrefix(key, `\`) || strings.HasPrefix(key, "/")) {
		return "", "", false
	}
	return bucket, strings.TrimLeft(key, "/"), true
}

// counted counts the bytes read through it, for the progress line.
type counted struct {
	io.Reader
	n atomic.Int64
}

func (c *counted) Read(p []byte) (int, error) {
	n, err := c.Reader.Read(p)
	c.n.Add(int64(n))
	return n, err
}

// upload puts a local file into a bucket. The file is checked before any
// API call, and streamed, never read into memory.
func (r *run) upload(ctx context.Context, file, bucket, key string) error {
	info, err := os.Stat(file)
	if err != nil {
		return usagef("can't upload %s: %v", file, errors.Unwrap(err))
	}
	if info.IsDir() {
		return usagef("%s is a folder: gowec copies one file at a time", file)
	}
	if info.Size() > wec.MaxUpload {
		return usagef("%s is %s: one upload takes up to 5 GB", file, fileSize(int(info.Size())))
	}
	if key == "" || strings.HasSuffix(key, "/") {
		key += filepath.Base(file)
	}
	f, err := os.Open(file)
	if err != nil {
		return usagef("can't upload %s: %v", file, errors.Unwrap(err))
	}
	defer f.Close()

	c, err := r.client()
	if err != nil {
		return err
	}
	id, err := c.ResolveBucketID(ctx, bucket)
	if err != nil {
		return err
	}
	link, err := c.UploadLink(ctx, id, key, 0, r.idempotencyKey())
	if err != nil {
		return err
	}
	size := fileSize(int(info.Size()))
	sent := &counted{Reader: f}
	spin := ui.StartProgress(r.app.Err, r.tty(), func() string {
		return fmt.Sprintf("Uploading %s (%s of %s)…", filepath.Base(file), fileSize(int(sent.n.Load())), size)
	})
	err = wec.PutObject(ctx, link.URL, sent, info.Size())
	spin.Stop()
	if err != nil {
		return objectError(ctx, c, id, bucket, key, err)
	}
	done := map[string]any{"bucket": bucket, "key": key, "size_bytes": info.Size()}
	return r.show(done, []string{key}, func() string {
		return ui.Success(fmt.Sprintf("Uploaded %s to %s:%s (%s)", file, bucket, key, size)) + "\n"
	})
}

// download gets an object into a local file. It writes a temporary file
// beside it and renames it once complete, so a failure leaves no half file.
func (r *run) download(ctx context.Context, bucket, key, dest string) error {
	if key == "" || strings.HasSuffix(key, "/") {
		return usagef("name the object to download: %s:<key>", bucket)
	}
	if r.dryRun { // it would write the file: only API calls are held back
		return usagef("--dry-run is for commands that change your cloud, not for a download")
	}
	if info, err := os.Stat(dest); err == nil && info.IsDir() {
		dest = filepath.Join(dest, filepath.Base(key))
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), "."+filepath.Base(dest)+".*.part")
	if err != nil {
		return usagef("can't write %s: %v", dest, errors.Unwrap(err))
	}
	defer os.Remove(tmp.Name()) // nothing left to remove once it is renamed
	defer tmp.Close()

	c, err := r.client()
	if err != nil {
		return err
	}
	id, err := c.ResolveBucketID(ctx, bucket)
	if err != nil {
		return err
	}
	link, err := c.DownloadLink(ctx, id, key, 0)
	if err != nil {
		return err
	}
	body, size, err := wec.GetObject(ctx, link.URL)
	if err != nil {
		return objectError(ctx, c, id, bucket, key, err)
	}
	defer body.Close()
	of := ""
	if size >= 0 {
		of = " of " + fileSize(int(size))
	}
	got := &counted{Reader: body}
	spin := ui.StartProgress(r.app.Err, r.tty(), func() string {
		return fmt.Sprintf("Downloading %s (%s%s)…", filepath.Base(key), fileSize(int(got.n.Load())), of)
	})
	n, err := io.Copy(tmp, got)
	spin.Stop()
	if err == nil {
		err = tmp.Close()
	}
	if err == nil {
		err = os.Rename(tmp.Name(), dest)
	}
	if err != nil {
		return fmt.Errorf("downloading %s:%s failed, nothing was written: %w", bucket, key, err)
	}
	done := map[string]any{"bucket": bucket, "key": key, "file": dest, "size_bytes": n}
	return r.show(done, []string{dest}, func() string {
		return ui.Success(fmt.Sprintf("Downloaded %s:%s to %s (%s)", bucket, key, dest, fileSize(int(n)))) + "\n"
	})
}

// objectError says in plain words why the object store refused a transfer.
func objectError(ctx context.Context, c *wec.Client, bucketID, bucket, key string, err error) error {
	var refused *wec.ObjectError
	if !errors.As(err, &refused) {
		return err
	}
	switch refused.Code {
	case "QuotaExceeded":
		if b, err := c.GetBucket(ctx, bucketID); err == nil && b.QuotaGB != nil {
			return fmt.Errorf("%s is full (its quota is %d GB)", bucket, *b.QuotaGB)
		}
		return fmt.Errorf("%s is full: its quota is used up", bucket)
	case "NoSuchKey":
		return fmt.Errorf("%s has no object %s", bucket, key)
	case "AccessDenied":
		return fmt.Errorf("the object store refused the link to %s:%s; it may have expired, so run the command again", bucket, key)
	}
	return fmt.Errorf("the object store refused %s:%s: %w", bucket, key, err)
}

func bucketLinkCmd(r *run) *cobra.Command {
	var expires time.Duration
	cmd := &cobra.Command{
		Use:   "link <bucket>:<key> [--expires 1h]",
		Short: "Make a link that downloads an object",
		Long: "Print a signed link that downloads one object, and when it expires. Anyone with the\n" +
			"link can download the object until then, with no key or account: share it like a\n" +
			"password. -q prints only the link.",
		Example: "  gowec bucket link logs:reports/2026/report.pdf\n" +
			"  gowec bucket link logs:reports/2026/report.pdf --expires 24h -q",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			bucket, key, ok := objectRef(args[0])
			if !ok || key == "" || strings.HasSuffix(key, "/") {
				return usagef("name the object as <bucket>:<key>, like logs:reports/report.pdf")
			}
			if expires < time.Minute || expires > 168*time.Hour {
				return usagef("--expires must be from 1m to 168h (7 days)")
			}
			c, err := r.client()
			if err != nil {
				return err
			}
			id, err := c.ResolveBucketID(cmd.Context(), bucket)
			if err != nil {
				return err
			}
			link, err := c.DownloadLink(cmd.Context(), id, key, expires)
			if err != nil {
				return err
			}
			return r.show(link, []string{link.URL}, func() string {
				return link.URL + "\n" +
					ui.Dim.Render("Anyone with this link can download "+key+" until "+ticketTime(link.ExpiresAt)+".") + "\n"
			})
		},
	}
	cmd.Flags().DurationVar(&expires, "expires", time.Hour, "how long the link works, from 1m to 168h")
	return cmd
}
