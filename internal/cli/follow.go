package cli

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/WiLine-Edge-Cloud/gowec/internal/ui"
	"github.com/WiLine-Edge-Cloud/gowec/pkg/wec"
)

func jobCmd(r *run) *cobra.Command {
	get := &cobra.Command{
		Use:   "get <job-id>",
		Short: "Show a job's state",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := r.client()
			if err != nil {
				return err
			}
			job, err := c.GetJob(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return r.show(job, []string{job.JobID}, func() string { return jobPairs(job) })
		},
	}
	wait := &cobra.Command{
		Use:   "wait <job-id>",
		Short: "Wait for a job to finish",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := r.client()
			if err != nil {
				return err
			}
			if args[0] == "" {
				return usagef("job wait needs a job id")
			}
			r.detach = false
			return r.waitJob(cmd.Context(), c, &wec.JobAccepted{JobID: args[0]}, "Waiting for job "+args[0],
				"job "+args[0]+" succeeded")
		},
	}
	return group("job", "Background actions WEC carries out", []string{"jobs"}, get, wait)
}

func jobPairs(job *wec.Job) string {
	pairs := [][2]string{
		{"Job", job.JobID},
		{"Status", ui.State(job.Status)},
		{"Command", dash(job.Command)},
		{"Resource", dash(strings.TrimSpace(job.ResourceType + " " + job.ResourceID))},
		{"Created", dash(job.Created)},
	}
	if job.Status == "failed" {
		pairs = append(pairs, [2]string{"Error", jobError(job)})
	}
	return ui.Pairs(pairs)
}
